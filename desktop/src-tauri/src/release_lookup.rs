use super::{http_client, AppError, PRODUCT_RELEASE_PREFIX};
use reqwest::Client;
use serde::Deserialize;
use std::time::Duration;

#[derive(Debug, Deserialize)]
pub(super) struct ReleaseInfo {
    pub(super) tag_name: String,
    #[serde(default)]
    pub(super) body: Option<String>,
    #[serde(default)]
    pub(super) prerelease: bool,
    #[serde(default)]
    pub(super) draft: bool,
    #[serde(default)]
    pub(super) assets: Vec<ReleaseAsset>,
}

#[derive(Debug, Deserialize)]
pub(super) struct ReleaseAsset {
    pub(super) name: String,
    pub(super) browser_download_url: String,
    #[serde(default)]
    pub(super) digest: Option<String>,
}

async fn release_json<T: serde::de::DeserializeOwned>(
    client: &Client,
    url: &str,
) -> Result<Option<T>, AppError> {
    let request = || async {
        let response = client
            .get(url)
            .timeout(Duration::from_secs(5))
            .send()
            .await?;
        if response.status() == reqwest::StatusCode::NOT_FOUND {
            return Ok(None);
        }
        response.error_for_status()?.json().await.map(Some)
    };
    let response = match request().await {
        Err(error)
            if error.is_connect()
                || error.is_timeout()
                || error.is_body()
                || error
                    .status()
                    .is_some_and(|status| status.is_server_error()) =>
        {
            tokio::time::sleep(Duration::from_millis(250)).await;
            request().await
        }
        result => result,
    };
    response.map_err(|error| {
        AppError::detailed("network_error", format!("Release request failed: {error}"))
    })
}

pub(super) async fn release_by_version(repo: &str, version: &str) -> Result<ReleaseInfo, AppError> {
    let version = semver::Version::parse(version.trim_start_matches('v'))
        .map_err(|_| AppError::new("update_check_failed", "Release version is invalid"))?;
    let tag = format!("v{version}");
    release_json::<ReleaseInfo>(&http_client()?, &format!("{repo}/releases/tags/{tag}"))
        .await?
        .filter(|release| !release.draft && release.tag_name == tag)
        .ok_or_else(|| AppError::new("update_check_failed", "The release is not published"))
}

pub(super) async fn latest_release(
    repo: &str,
    preview: bool,
    eligible: impl Fn(&ReleaseInfo) -> bool,
) -> Result<Option<ReleaseInfo>, AppError> {
    #[derive(Deserialize)]
    struct TagRef {
        #[serde(rename = "ref")]
        reference: String,
    }

    let client = http_client()?;
    tokio::time::timeout(Duration::from_secs(12), async {
        if !preview {
            let release =
                release_json::<ReleaseInfo>(&client, &format!("{repo}/releases/latest")).await?;
            return Ok(release.filter(|release| {
                !release.draft
                    && !release.prerelease
                    && release_tag_version(&release.tag_name)
                        .is_some_and(|version| version.pre.is_empty())
                    && eligible(release)
            }));
        }

        let refs =
            release_json::<Vec<TagRef>>(&client, &format!("{repo}/git/matching-refs/tags/v"))
                .await?
                .ok_or_else(|| {
                    AppError::new("network_error", "Release tags endpoint was not found")
                })?;
        let mut tags: Vec<_> = refs
            .iter()
            .filter_map(|entry| {
                let tag = entry.reference.strip_prefix("refs/tags/")?;
                Some((release_tag_version(tag)?, tag))
            })
            .collect();
        tags.sort_unstable_by(|(left, _), (right, _)| right.cmp_precedence(left));
        let incomplete = tags.len() > 8;
        for (_, tag) in tags.into_iter().take(8) {
            let release =
                release_json::<ReleaseInfo>(&client, &format!("{repo}/releases/tags/{tag}"))
                    .await?;
            if let Some(release) = release
                .filter(|release| !release.draft && release.tag_name == tag && eligible(release))
            {
                return Ok(Some(release));
            }
        }
        if incomplete {
            return Err(AppError::new(
                "update_check_failed",
                "No eligible release among the newest tags",
            ));
        }
        Ok(None)
    })
    .await
    .map_err(|_| AppError::new("network_error", "Release lookup timed out"))?
}

pub(super) fn release_tag_version(tag: &str) -> Option<semver::Version> {
    semver::Version::parse(tag.strip_prefix(PRODUCT_RELEASE_PREFIX)?).ok()
}

#[cfg(test)]
mod tests {
    #[tokio::test]
    async fn release_lookup_skips_unpublished_and_ineligible_tags() {
        use tokio::io::{AsyncReadExt, AsyncWriteExt};
        let listener = tokio::net::TcpListener::bind("127.0.0.1:0").await.unwrap();
        let base = format!("http://{}", listener.local_addr().unwrap());
        let server = tokio::spawn(async move {
            for (path, status, body) in [
                ("/git/matching-refs/tags/v", "503 Unavailable", "{}"),
                (
                    "/git/matching-refs/tags/v",
                    "200 OK",
                    r#"[{"ref":"refs/tags/v1.1.0-alpha.9"},{"ref":"refs/tags/v1.1.0-alpha.10"},{"ref":"refs/tags/v1.1.1"},{"ref":"refs/tags/versions-v99"}]"#,
                ),
                ("/releases/tags/v1.1.1", "404 Not Found", "{}"),
                (
                    "/releases/tags/v1.1.0-alpha.10",
                    "200 OK",
                    r#"{"tag_name":"v1.1.0-alpha.10"}"#,
                ),
                (
                    "/releases/tags/v1.1.0-alpha.9",
                    "200 OK",
                    r#"{"tag_name":"v1.1.0-alpha.9","prerelease":true}"#,
                ),
                (
                    "/releases/latest",
                    "200 OK",
                    r#"{"tag_name":"v1.1.0","prerelease":false}"#,
                ),
                (
                    "/releases/tags/v1.1.0-alpha.1",
                    "200 OK",
                    r#"{"tag_name":"v1.1.0-alpha.1","prerelease":true}"#,
                ),
                ("/releases/latest", "429 Too Many Requests", "{}"),
            ] {
                let (mut socket, _) = listener.accept().await.unwrap();
                let mut request = vec![0; 8192];
                let count = socket.read(&mut request).await.unwrap();
                assert!(String::from_utf8_lossy(&request[..count])
                    .starts_with(&format!("GET {path} HTTP/1.1")));
                socket
                    .write_all(
                        format!(
                            "HTTP/1.1 {status}\r\nContent-Length: {}\r\nConnection: close\r\n\r\n{}",
                            body.len(),
                            body
                        )
                        .as_bytes(),
                    )
                    .await
                    .unwrap();
            }
        });
        let release = super::latest_release(&base, true, |release| release.prerelease)
            .await
            .unwrap()
            .unwrap();
        assert_eq!(release.tag_name, "v1.1.0-alpha.9");
        assert_eq!(
            super::latest_release(&base, false, |_| true)
                .await
                .unwrap()
                .unwrap()
                .tag_name,
            "v1.1.0"
        );
        assert_eq!(
            super::release_by_version(&base, "1.1.0-alpha.1")
                .await
                .unwrap()
                .tag_name,
            "v1.1.0-alpha.1"
        );
        let limited = super::latest_release(&base, false, |_| true)
            .await
            .unwrap_err();
        assert_eq!(limited.code, "network_error");
        assert!(limited.message.contains("429"));
        server.await.unwrap();
    }
}
