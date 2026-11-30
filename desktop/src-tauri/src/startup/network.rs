use reqwest::{redirect::Policy, Client, StatusCode};
use std::fmt;
use std::time::Duration;
use tokio::time::{sleep, timeout};

const REQUEST_LIMIT: Duration = Duration::from_millis(1_500);
const RETRY_DELAY: Duration = Duration::from_millis(800);
const DETECTION_LIMIT: Duration = Duration::from_secs(4);
const MAX_PROBE_BODY: usize = 4_096;

#[derive(Clone, Copy, Debug, Eq, PartialEq)]
pub(crate) enum Decision {
    Standby,
    Start,
    TimedOut,
    Unverified,
}

pub(crate) struct Report {
    pub decision: Decision,
    pub detail: String,
}

#[derive(Clone, Copy)]
enum Expected {
    NoContent,
    MicrosoftText,
    AppleSuccess,
}

#[derive(Clone, Copy, Debug, Eq, PartialEq)]
enum Outcome {
    Verified,
    TimedOut,
    ConnectFailed,
    RequestFailed,
    UnexpectedStatus(StatusCode),
    UnexpectedBody,
}

impl fmt::Display for Outcome {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        match self {
            Self::Verified => f.write_str("verified"),
            Self::TimedOut => f.write_str("timed out"),
            Self::ConnectFailed => f.write_str("connection failed"),
            Self::RequestFailed => f.write_str("request failed"),
            Self::UnexpectedStatus(status) => write!(f, "HTTP {}", status.as_u16()),
            Self::UnexpectedBody => f.write_str("unexpected content"),
        }
    }
}

fn request_error(error: reqwest::Error) -> Outcome {
    if error.is_timeout() {
        Outcome::TimedOut
    } else if error.is_connect() {
        Outcome::ConnectFailed
    } else {
        Outcome::RequestFailed
    }
}

async fn probe(client: &Client, url: &str, expected: Expected) -> Outcome {
    let mut response = match client.get(url).send().await {
        Ok(response) => response,
        Err(error) => return request_error(error),
    };
    match expected {
        Expected::NoContent if response.status() == StatusCode::NO_CONTENT => {
            return Outcome::Verified
        }
        Expected::NoContent => return Outcome::UnexpectedStatus(response.status()),
        _ if response.status() != StatusCode::OK => {
            return Outcome::UnexpectedStatus(response.status())
        }
        _ => {}
    }
    let mut body = Vec::new();
    loop {
        match response.chunk().await {
            Ok(Some(chunk)) if chunk.len() <= MAX_PROBE_BODY - body.len() => {
                body.extend_from_slice(&chunk)
            }
            Ok(Some(_)) => return Outcome::UnexpectedBody,
            Ok(None) => break,
            Err(error) => return request_error(error),
        }
    }
    let body = String::from_utf8_lossy(&body);
    let valid = match expected {
        Expected::MicrosoftText => body.trim() == "Microsoft Connect Test",
        Expected::AppleSuccess => body.to_ascii_lowercase().contains("<body>success</body>"),
        Expected::NoContent => false,
    };
    if valid {
        Outcome::Verified
    } else {
        Outcome::UnexpectedBody
    }
}

async fn round(client: &Client, urls: [&str; 3]) -> Report {
    let direct = probe(client, urls[0], Expected::NoContent);
    let baseline = async {
        tokio::join!(
            probe(client, urls[1], Expected::MicrosoftText),
            probe(client, urls[2], Expected::AppleSuccess),
        )
    };
    tokio::pin!(direct, baseline);
    let standby = || Report {
        decision: Decision::Standby,
        detail: "Google: verified".to_owned(),
    };
    let (google, (microsoft, apple)) = tokio::select! {
        google = &mut direct => {
            if google == Outcome::Verified { return standby(); }
            (google, baseline.await)
        }
        baseline = &mut baseline => {
            let google = direct.await;
            if google == Outcome::Verified { return standby(); }
            (google, baseline)
        }
    };
    let outcomes = [google, microsoft, apple];
    let decision = if [microsoft, apple].contains(&Outcome::Verified) {
        Decision::Start
    } else if outcomes.contains(&Outcome::TimedOut)
        && !outcomes.iter().any(|outcome| {
            matches!(
                outcome,
                Outcome::UnexpectedStatus(_) | Outcome::UnexpectedBody
            )
        })
    {
        Decision::TimedOut
    } else {
        Decision::Unverified
    };
    Report {
        decision,
        detail: format!("Google: {google}; Microsoft: {microsoft}; Apple: {apple}"),
    }
}

async fn detect(
    client: &Client,
    urls: [&str; 3],
    retry_delay: Duration,
    budget: Duration,
) -> Report {
    let started = tokio::time::Instant::now();
    let mut attempts = String::new();
    let decision = timeout(budget, async {
        let initial = round(client, urls).await;
        attempts = format!("attempt 1 [{}]", initial.detail);
        if matches!(initial.decision, Decision::Standby | Decision::Start) {
            return initial.decision;
        }
        sleep(retry_delay).await;
        let retry = round(client, urls).await;
        attempts.push_str(&format!(", attempt 2 [{}]", retry.detail));
        retry.decision
    })
    .await
    .unwrap_or_else(|_| {
        if !attempts.is_empty() {
            attempts.push_str(", ");
        }
        attempts.push_str("detection deadline elapsed");
        Decision::TimedOut
    });
    Report {
        decision,
        detail: format!("{attempts}, {} ms", started.elapsed().as_millis()),
    }
}

fn client(request_limit: Duration) -> Result<Client, reqwest::Error> {
    Client::builder()
        .no_proxy()
        .redirect(Policy::none())
        .timeout(request_limit)
        .build()
}

pub(crate) async fn smart_connect() -> Report {
    let client = match client(REQUEST_LIMIT) {
        Ok(client) => client,
        Err(_) => {
            return Report {
                decision: Decision::Unverified,
                detail: "could not create the probe client".to_owned(),
            }
        }
    };
    detect(
        &client,
        [
            "https://clients3.google.com/generate_204",
            "http://www.msftconnecttest.com/connecttest.txt",
            "https://www.apple.com/library/test/success.html",
        ],
        RETRY_DELAY,
        DETECTION_LIMIT,
    )
    .await
}

#[cfg(test)]
mod tests {
    use super::{client, detect, Decision};
    use std::sync::atomic::{AtomicUsize, Ordering};
    use std::sync::Arc;
    use std::time::Duration;
    use tokio::io::{AsyncBufReadExt, AsyncWriteExt, BufReader};
    use tokio::net::TcpListener;
    use tokio::task::JoinHandle;

    async fn server() -> (String, JoinHandle<()>) {
        let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
        let address = format!("http://{}", listener.local_addr().unwrap());
        let requests = Arc::new(AtomicUsize::new(0));
        let task = tokio::spawn(async move {
            while let Ok((mut stream, _)) = listener.accept().await {
                let requests = requests.clone();
                tokio::spawn(async move {
                    let mut request = String::new();
                    if BufReader::new(&mut stream)
                        .read_line(&mut request)
                        .await
                        .is_err()
                    {
                        return;
                    }
                    let path = request.split_whitespace().nth(1).unwrap_or_default();
                    let (status, headers, body) = match path {
                        "/direct" => ("204 No Content", "", ""),
                        "/microsoft" => ("200 OK", "", "Microsoft Connect Test"),
                        "/apple" => ("200 OK", "", "<HTML><BODY>Success</BODY></HTML>"),
                        "/reconnected" if requests.fetch_add(1, Ordering::Relaxed) > 0 => {
                            ("200 OK", "", "Microsoft Connect Test")
                        }
                        "/redirect" => ("302 Found", "Location: /microsoft\r\n", ""),
                        "/portal" => ("200 OK", "", "Please sign in to this network"),
                        "/stalled" => return tokio::time::sleep(Duration::from_secs(5)).await,
                        _ => ("403 Forbidden", "", ""),
                    };
                    let response = format!("HTTP/1.1 {status}\r\n{headers}Content-Length: {}\r\nConnection: close\r\n\r\n{body}", body.len());
                    let _ = stream.write_all(response.as_bytes()).await;
                });
            }
        });
        (address, task)
    }

    #[tokio::test]
    async fn smart_connect_uses_direct_or_either_verified_baseline() {
        let (server, task) = server().await;
        let client = client(Duration::from_secs(2)).unwrap();
        for (paths, decision) in [
            (["/direct", "/stalled", "/stalled"], Decision::Standby),
            (["/blocked", "/microsoft", "/portal"], Decision::Start),
            (["/blocked", "/portal", "/apple"], Decision::Start),
            (["/blocked", "/redirect", "/portal"], Decision::Unverified),
        ] {
            let urls = paths.map(|path| format!("{server}{path}"));
            let report = detect(
                &client,
                urls.each_ref().map(String::as_str),
                Duration::ZERO,
                Duration::from_secs(1),
            )
            .await;
            assert_eq!(report.decision, decision, "{}", report.detail);
        }
        task.abort();
    }

    #[tokio::test]
    async fn smart_connect_retries_once_and_bounds_total_wait() {
        let (server, task) = server().await;
        let client = client(Duration::from_secs(2)).unwrap();
        let urls = ["/blocked", "/reconnected", "/portal"].map(|path| format!("{server}{path}"));
        let report = detect(
            &client,
            urls.each_ref().map(String::as_str),
            Duration::ZERO,
            Duration::from_secs(1),
        )
        .await;
        assert_eq!(report.decision, Decision::Start);
        assert!(report.detail.contains("attempt 2 ["));

        let stalled = format!("{server}/stalled");
        let report = detect(
            &client,
            [&stalled; 3],
            Duration::ZERO,
            Duration::from_millis(75),
        )
        .await;
        assert_eq!(report.decision, Decision::TimedOut);
        assert!(report.detail.contains("deadline elapsed"));
        task.abort();
    }
}
