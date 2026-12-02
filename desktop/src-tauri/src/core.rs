use std::io::{self, Error, ErrorKind, Read, Seek, SeekFrom};
use std::path::{Path, PathBuf};
use std::process::{ExitStatus, Stdio};
use std::sync::{
    atomic::{AtomicUsize, Ordering},
    Arc, Mutex,
};
use std::time::Duration;

use tokio::io::{AsyncRead, AsyncReadExt};
use tokio::process::{Child, Command};
use tokio::sync::mpsc;
use tokio::time::timeout;

use crate::native_api::DashboardDownload;
use crate::platform::windows::{
    owns_tcp_listener, process_image_matches, request_graceful_exit, validate_core_executable,
};

pub const CORE_STOP_TIMEOUT: Duration = Duration::from_secs(2);

const CREATE_NEW_PROCESS_GROUP: u32 = 0x0000_0200;
const CREATE_NO_WINDOW: u32 = 0x0800_0000;
const LOG_QUEUE_LINES: usize = 256;
const MAX_LOG_LINE_BYTES: usize = 8 * 1024;

pub struct CoreOutput {
    receiver: mpsc::Receiver<String>,
    dropped: Arc<AtomicUsize>,
}

impl CoreOutput {
    fn dropped_notice(&self) -> Option<String> {
        let count = self.dropped.swap(0, Ordering::Relaxed);
        (count > 0).then(|| {
            format!("[Sing Man] Dropped {count} kernel log lines because the log queue was full.")
        })
    }

    pub async fn recv(&mut self) -> Option<String> {
        if let Some(notice) = self.dropped_notice() {
            return Some(notice);
        }
        self.receiver.recv().await.or_else(|| self.dropped_notice())
    }

    pub fn try_recv(&mut self) -> Result<String, mpsc::error::TryRecvError> {
        if let Some(notice) = self.dropped_notice() {
            return Ok(notice);
        }
        self.receiver.try_recv()
    }
}

pub struct CoreProcess {
    child: Child,
    executable: PathBuf,
    output: Option<CoreOutput>,
    dashboard_download: Arc<Mutex<DashboardDownload>>,
    pub dashboard_log_offset: Option<u64>,
    pub dashboard: crate::native_api::Dashboard,
    pub inbound_override: bool,
}

impl CoreProcess {
    pub async fn start(core_dir: &Path) -> io::Result<Self> {
        let core_dir = std::fs::canonicalize(core_dir)?;
        let executable = validate_core_executable(&core_dir.join("sing-box.exe"), &core_dir)?;
        let config = core_dir.join("config.json");
        if !config.is_file() {
            return Err(Error::new(
                ErrorKind::NotFound,
                "sing-box config.json is missing",
            ));
        }

        let mut command = Command::new(&executable);
        command
            .current_dir(&core_dir)
            .args(["run", "-c", "config.json"])
            .stdin(Stdio::null())
            .stdout(Stdio::piped())
            .stderr(Stdio::piped())
            .kill_on_drop(true)
            // ponytail: CREATE_NO_WINDOW keeps the backend invisible. If a
            // later sing-box version requires console delivery for graceful
            // stop, replace this with a hidden STARTUPINFOW spawn.
            .creation_flags(CREATE_NEW_PROCESS_GROUP | CREATE_NO_WINDOW);

        let mut child = command.spawn()?;
        let (output_sender, receiver) = mpsc::channel(LOG_QUEUE_LINES);
        let dropped = Arc::new(AtomicUsize::new(0));
        let dashboard_download = Arc::new(Mutex::new(DashboardDownload::default()));
        if let Some(stdout) = child.stdout.take() {
            let sender = output_sender.clone();
            std::mem::drop(tokio::spawn(drain_output(
                stdout,
                sender,
                dropped.clone(),
                dashboard_download.clone(),
            )));
        }
        if let Some(stderr) = child.stderr.take() {
            let sender = output_sender.clone();
            std::mem::drop(tokio::spawn(drain_output(
                stderr,
                sender,
                dropped.clone(),
                dashboard_download.clone(),
            )));
        }
        drop(output_sender);

        Ok(Self {
            child,
            executable,
            output: Some(CoreOutput { receiver, dropped }),
            dashboard_download,
            dashboard_log_offset: None,
            dashboard: crate::native_api::Dashboard::default(),
            inbound_override: true,
        })
    }

    pub fn id(&self) -> Option<u32> {
        self.child.id()
    }

    pub fn executable(&self) -> &Path {
        &self.executable
    }

    pub async fn wait(&mut self) -> io::Result<ExitStatus> {
        self.child.wait().await
    }

    pub fn try_wait(&mut self) -> io::Result<Option<ExitStatus>> {
        self.child.try_wait()
    }

    pub fn take_output(&mut self) -> Option<CoreOutput> {
        self.output.take()
    }

    pub fn dashboard_download(&self, path: &Path) -> DashboardDownload {
        if let Some(state) = self
            .dashboard_log_offset
            .and_then(|offset| dashboard_file_status(path, offset).ok().flatten())
        {
            return state;
        }
        *self.dashboard_download.lock().unwrap()
    }

    pub async fn wait_ready(
        &mut self,
        address: std::net::SocketAddr,
        secret: Option<&str>,
        deadline: Duration,
    ) -> io::Result<()> {
        let api =
            crate::native_api::Api::new(format!("http://{address}"), secret.map(str::to_owned))
                .map_err(Error::other)?;
        let ready = async {
            loop {
                if let Some(status) = self.try_wait()? {
                    return Err(Error::other(format!(
                        "sing-box exited before readiness: {status}"
                    )));
                }
                let pid = self
                    .id()
                    .ok_or_else(|| Error::other("sing-box has no process ID"))?;
                if owns_tcp_listener(pid, address)?
                    && matches!(
                        timeout(Duration::from_millis(500), api.version()).await,
                        Ok(Ok(_))
                    )
                    && self.try_wait()?.is_none()
                    && owns_tcp_listener(pid, address)?
                {
                    return Ok(());
                }
                tokio::time::sleep(Duration::from_millis(100)).await;
            }
        };
        timeout(deadline, ready).await.map_err(|_| {
            Error::new(
                ErrorKind::TimedOut,
                "Timed out waiting for sing-box native API readiness (requires sing-box 1.14 or newer; check API authentication)",
            )
        })?
    }

    pub async fn stop(&mut self) -> io::Result<ExitStatus> {
        if let Some(status) = self.child.try_wait()? {
            return Ok(status);
        }

        let process_id = self
            .child
            .id()
            .ok_or_else(|| Error::new(ErrorKind::NotFound, "sing-box process is not running"))?;
        let process = self
            .child
            .raw_handle()
            .ok_or_else(|| Error::new(ErrorKind::NotFound, "sing-box process handle is closed"))?;

        if !process_image_matches(process, &self.executable)? {
            return Err(Error::new(
                ErrorKind::PermissionDenied,
                "refusing to stop a process whose executable path changed",
            ));
        }

        match request_graceful_exit(process_id) {
            Ok(()) => match timeout(CORE_STOP_TIMEOUT, self.child.wait()).await {
                Ok(status) => status,
                Err(_) => self.force_stop().await,
            },
            Err(_) => self.force_stop().await,
        }
    }

    async fn force_stop(&mut self) -> io::Result<ExitStatus> {
        self.child.start_kill()?;
        self.child.wait().await
    }
}

fn dashboard_file_status(path: &Path, offset: u64) -> io::Result<Option<DashboardDownload>> {
    const LIMIT: u64 = 32 * 1024;
    let mut file = std::fs::File::open(path)?;
    let len = file.metadata()?.len();
    let offset = if len < offset { 0 } else { offset };
    let start = offset.max(len.saturating_sub(LIMIT));
    file.seek(SeekFrom::Start(start))?;
    let mut bytes = Vec::new();
    file.take(LIMIT).read_to_end(&mut bytes)?;
    let text = String::from_utf8_lossy(&bytes);
    Ok(text.lines().rev().find_map(DashboardDownload::from_log))
}

async fn drain_output<R>(
    mut reader: R,
    sender: mpsc::Sender<String>,
    dropped: Arc<AtomicUsize>,
    dashboard_download: Arc<Mutex<DashboardDownload>>,
) -> io::Result<()>
where
    R: AsyncRead + Unpin,
{
    let mut chunk = [0u8; 4096];
    let mut line = Vec::with_capacity(MAX_LOG_LINE_BYTES);
    let mut truncated = false;
    let send = |line: &[u8], truncated: bool| {
        let line = String::from_utf8_lossy(line);
        let line = line.trim_end_matches('\r');
        if let Some(status) = DashboardDownload::from_log(line) {
            *dashboard_download.lock().unwrap() = status;
        }
        if sender.is_closed() {
            return;
        }
        let mut text = line.to_owned();
        if truncated {
            text.push_str(" [Sing Man: line truncated]");
        }
        if let Err(mpsc::error::TrySendError::Full(_)) = sender.try_send(text) {
            dropped.fetch_add(1, Ordering::Relaxed);
        }
    };
    loop {
        let length = reader.read(&mut chunk).await?;
        if length == 0 {
            if !line.is_empty() || truncated {
                send(&line, truncated);
            }
            return Ok(());
        }
        for byte in &chunk[..length] {
            if *byte == b'\n' {
                send(&line, truncated);
                line.clear();
                truncated = false;
            } else if line.len() < MAX_LOG_LINE_BYTES {
                line.push(*byte);
            } else {
                truncated = true;
            }
        }
    }
}

#[cfg(test)]
mod tests {
    #[test]
    fn dashboard_log_status_excludes_previous_core_session() {
        use super::*;
        let path =
            std::env::temp_dir().join(format!("sing-man-panel-log-{}", uuid::Uuid::new_v4()));
        let earlier = "ERROR service/api[0]: update dashboard: status 503\n";
        std::fs::write(&path, earlier).unwrap();
        let offset = earlier.len() as u64;
        assert_eq!(dashboard_file_status(&path, offset).unwrap(), None);
        let latest = "INFO service/api[0]: updating dashboard from URL: https://example.test\n";
        std::fs::write(&path, format!("{earlier}{latest}")).unwrap();
        assert_eq!(
            dashboard_file_status(&path, offset).unwrap(),
            Some(DashboardDownload::Downloading)
        );
        std::fs::remove_file(path).unwrap();
    }

    #[tokio::test]
    async fn dashboard_download_survives_the_startup_log_reader() {
        use super::*;
        let (sender, receiver) = mpsc::channel(1);
        drop(receiver);
        let dashboard = Arc::new(Mutex::new(DashboardDownload::default()));
        let logs = b"INFO service/api[0]: updating dashboard from URL: https://example.test\nERROR service/api[0]: update dashboard: status 503\n";
        drain_output(
            logs.as_slice(),
            sender,
            Arc::new(AtomicUsize::new(0)),
            dashboard.clone(),
        )
        .await
        .unwrap();
        assert_eq!(*dashboard.lock().unwrap(), DashboardDownload::Failed);
        assert_eq!(
            DashboardDownload::from_log("INFO service/api[0]: dashboard: updated"),
            Some(DashboardDownload::Complete)
        );
        assert_eq!(
            DashboardDownload::from_log("other: update dashboard: status 503"),
            None
        );
    }

    #[tokio::test]
    async fn log_bursts_and_unterminated_lines_are_bounded_without_blocking_reader() {
        use super::*;
        let (sender, receiver) = mpsc::channel(LOG_QUEUE_LINES);
        let dropped = Arc::new(AtomicUsize::new(0));
        let dashboard = Arc::new(Mutex::new(DashboardDownload::default()));
        let burst = "line\n".repeat(LOG_QUEUE_LINES * 4);
        timeout(
            Duration::from_secs(2),
            drain_output(burst.as_bytes(), sender, dropped.clone(), dashboard.clone()),
        )
        .await
        .unwrap()
        .unwrap();
        let mut output = CoreOutput { receiver, dropped };
        assert!(output.recv().await.unwrap().contains("Dropped 768"));
        let mut count = 0;
        while let Some(line) = output.recv().await {
            assert_eq!(line, "line");
            count += 1;
        }
        assert_eq!(count, LOG_QUEUE_LINES);

        let (sender, mut receiver) = mpsc::channel(4);
        let mut long = vec![b'x'; MAX_LOG_LINE_BYTES * 100];
        long.extend_from_slice(b"\nnext\nlast");
        drain_output(
            long.as_slice(),
            sender,
            Arc::new(AtomicUsize::new(0)),
            dashboard.clone(),
        )
        .await
        .unwrap();
        let truncated = receiver.recv().await.unwrap();
        assert!(truncated.ends_with("[Sing Man: line truncated]"));
        assert!(truncated.len() < MAX_LOG_LINE_BYTES + 64);
        assert_eq!(receiver.recv().await.unwrap(), "next");
        assert_eq!(receiver.recv().await.unwrap(), "last");
        assert!(receiver.recv().await.is_none());

        let (sender, receiver) = mpsc::channel(1);
        drop(receiver);
        let mut remaining = long.as_slice();
        drain_output(
            &mut remaining,
            sender,
            Arc::new(AtomicUsize::new(0)),
            dashboard.clone(),
        )
        .await
        .unwrap();
        assert!(remaining.is_empty());
    }
    use super::*;
    use std::io::{Read, Write};
    use std::net::{SocketAddr, TcpListener};

    // The test executable is also a controlled child process. No sing-box, system
    // proxy or administrator access is needed for these failure injections.
    #[test]
    fn readiness_child() {
        let Ok(address) = std::env::var("WINBOX_READY_TEST_ADDRESS") else {
            return;
        };
        let mode = std::env::var("WINBOX_READY_TEST_MODE").unwrap();
        if mode == "exit" {
            return;
        }
        if mode == "idle" {
            std::thread::sleep(Duration::from_secs(20));
            return;
        }
        std::thread::sleep(Duration::from_millis(350));
        let listener = TcpListener::bind(address).unwrap();
        for stream in listener.incoming() {
            let mut stream = stream.unwrap();
            let mut request = [0; 4096];
            let length = stream.read(&mut request).unwrap();
            let authenticated = String::from_utf8_lossy(&request[..length])
                .to_ascii_lowercase()
                .contains("authorization: bearer fixture-secret");
            use prost::Message;
            let version = crate::native_api::Version {
                version: "fixture".into(),
            }
            .encode_to_vec();
            let mut body = vec![0];
            body.extend_from_slice(&(version.len() as u32).to_be_bytes());
            body.extend(version);
            let trailer = b"grpc-status: 0\r\n";
            body.push(128);
            body.extend_from_slice(&(trailer.len() as u32).to_be_bytes());
            body.extend(trailer);
            if authenticated {
                let _ = write!(stream, "HTTP/1.1 200 OK\r\nContent-Type: application/grpc-web+proto\r\nContent-Length: {}\r\nConnection: close\r\n\r\n", body.len());
                let _ = stream.write_all(&body);
            } else {
                let _ = write!(
                    stream,
                    "HTTP/1.1 401 Unauthorized\r\nContent-Length: 0\r\nConnection: close\r\n\r\n"
                );
            }
        }
    }

    #[tokio::test]
    #[ignore = "requires WINBOX_TEST_CORE pointing to a real Windows x64 sing-box executable"]
    async fn real_core_start_stop_restart_without_system_proxy() {
        let executable = std::env::var_os("WINBOX_TEST_CORE").expect("WINBOX_TEST_CORE");
        let directory =
            std::env::temp_dir().join(format!("winbox-readiness-{}", uuid::Uuid::new_v4()));
        std::fs::create_dir_all(&directory).unwrap();
        std::fs::copy(executable, directory.join("sing-box.exe")).unwrap();
        for log in [
            serde_json::json!({"disabled":true}),
            serde_json::json!({"level":"warn"}),
            serde_json::json!({"output":"box.log"}),
        ] {
            let socket = TcpListener::bind("127.0.0.1:0").unwrap();
            let address = socket.local_addr().unwrap();
            drop(socket);
            let controller = if log.get("level").is_some() {
                format!("0.0.0.0:{}", address.port())
            } else if log.get("output").is_some() {
                format!("[::]:{}", address.port())
            } else {
                address.to_string()
            };
            let address = if log.get("output").is_some() {
                SocketAddr::new(std::net::Ipv6Addr::LOCALHOST.into(), address.port())
            } else {
                address
            };
            let listener: SocketAddr = controller.parse().unwrap();
            let config = serde_json::json!({"log":log, "services":[{"type":"api","listen":listener.ip().to_string(),"listen_port":listener.port(),"secret":"fixture-secret"}]});
            std::fs::write(directory.join("config.json"), config.to_string()).unwrap();
            let start = std::time::Instant::now();
            let mut core = CoreProcess::start(&directory).await.unwrap();
            core.wait_ready(address, Some("fixture-secret"), Duration::from_secs(10))
                .await
                .unwrap();
            println!("Real core ready in {:?}; logging={log}", start.elapsed());
            let pid = core.id().unwrap();
            assert!(owns_tcp_listener(pid, address).unwrap());
            core.stop().await.unwrap();
            assert!(core.try_wait().unwrap().is_some());
            assert!(!owns_tcp_listener(pid, address).unwrap());
        }
        std::fs::remove_dir_all(directory).unwrap();
    }

    #[tokio::test]
    #[ignore = "requires WINBOX_TEST_CORE; only local proxy traffic, never system proxy/TUN"]
    async fn real_native_api_panels() {
        use crate::native_api::{self, Api, Dashboard, PreparedApi, MANAGED_DASHBOARD_PATH};
        use serde_json::json;
        let directory =
            std::env::temp_dir().join(format!("winbox-native-{}", uuid::Uuid::new_v4()));
        std::fs::create_dir_all(directory.join("panel")).unwrap();
        std::fs::copy(
            std::env::var_os("WINBOX_TEST_CORE").unwrap(),
            directory.join("sing-box.exe"),
        )
        .unwrap();
        std::fs::write(directory.join("panel/index.html"), "x".repeat(128 * 1024)).unwrap();
        for kind in [
            "clash",
            "native",
            "both",
            "downloading",
            "managed",
            "disabled",
        ] {
            let native_listener = TcpListener::bind("127.0.0.1:0").unwrap();
            let clash_listener = TcpListener::bind("127.0.0.1:0").unwrap();
            let mixed_listener = TcpListener::bind("127.0.0.1:0").unwrap();
            let native_address = native_listener.local_addr().unwrap();
            let clash_address = clash_listener.local_addr().unwrap();
            let mixed_address = mixed_listener.local_addr().unwrap();
            let mut config = json!({"log":{"disabled":true},"inbounds":[{"type":"mixed","listen":"127.0.0.1","listen_port":mixed_address.port(),"set_system_proxy":false}],"outbounds":[{"type":"direct","tag":"direct"}],"route":{"final":"direct"}});
            if matches!(kind, "native" | "both") {
                config["services"] = json!([{"type":"api","listen":"127.0.0.1","listen_port":native_address.port(),"secret":"native-secret","dashboard":"panel"}]);
            } else if kind == "disabled" {
                config["services"] = json!([{"type":"api","listen":"127.0.0.1","listen_port":native_address.port(),"secret":"native-secret","dashboard":false}]);
            }
            if matches!(kind, "clash" | "both") {
                config["experimental"] = json!({"clash_api":{"external_controller":clash_address.to_string(),"secret":"clash-secret","external_ui":"panel"}});
            }
            let saved = config.clone();
            let PreparedApi {
                address,
                secret,
                dashboard,
            } = native_api::prepare(&mut config).unwrap();
            assert_eq!(config["experimental"], saved["experimental"]);
            let panel = match dashboard {
                Dashboard::Configured {
                    url,
                    managed_secret,
                    ..
                } => {
                    let expected = match kind {
                        "clash" => format!("http://{clash_address}/ui/"),
                        "managed" | "downloading" => format!("http://{address}/dashboard/"),
                        _ => format!("http://{native_address}/dashboard/"),
                    };
                    assert_eq!(url, expected);
                    assert_eq!(
                        managed_secret.is_some(),
                        matches!(kind, "managed" | "downloading")
                    );
                    Some(url)
                }
                Dashboard::Disabled if kind == "disabled" => None,
                _ => panic!("Unexpected dashboard for {kind}"),
            };
            if kind == "managed" {
                std::fs::create_dir_all(directory.join(MANAGED_DASHBOARD_PATH)).unwrap();
                std::fs::copy(
                    directory.join("panel/index.html"),
                    directory.join(MANAGED_DASHBOARD_PATH).join("index.html"),
                )
                .unwrap();
            } else if kind == "downloading" {
                config["services"][0]["dashboard"]["download_url"] =
                    json!(format!("http://{clash_address}/missing.zip"));
            }
            std::fs::write(directory.join("config.json"), config.to_string()).unwrap();
            drop((native_listener, clash_listener, mixed_listener));
            let mut core = CoreProcess::start(&directory).await.unwrap();
            core.wait_ready(address, secret.as_deref(), Duration::from_secs(10))
                .await
                .unwrap();
            let api = Api::new(format!("http://{address}"), secret).unwrap();
            assert!(api.version().await.unwrap().version.starts_with("1."));
            let wrong = Api::new(format!("http://{address}"), Some("wrong-secret".into())).unwrap();
            assert!(timeout(Duration::from_secs(2), wrong.version())
                .await
                .unwrap()
                .is_err());
            let Some(panel) = panel else {
                core.stop().await.unwrap();
                continue;
            };
            let direct = reqwest::Client::builder()
                .no_proxy()
                .timeout(Duration::from_secs(3))
                .build()
                .unwrap();
            let response = direct.get(&panel).send().await.unwrap();
            if kind == "downloading" {
                assert_eq!(response.status(), 404);
                core.stop().await.unwrap();
                continue;
            }
            assert!(response.status().is_success());
            assert_eq!(response.bytes().await.unwrap().len(), 128 * 1024);
            if matches!(kind, "clash" | "both") {
                assert_eq!(
                    direct
                        .get(format!("http://{clash_address}/"))
                        .send()
                        .await
                        .unwrap()
                        .status(),
                    401
                );
            }
            let proxy = reqwest::Client::builder()
                .no_proxy()
                .proxy(reqwest::Proxy::http(format!("http://{mixed_address}")).unwrap())
                .timeout(Duration::from_secs(3))
                .build()
                .unwrap();
            assert_eq!(
                proxy
                    .get(&panel)
                    .send()
                    .await
                    .unwrap()
                    .bytes()
                    .await
                    .unwrap()
                    .len(),
                128 * 1024
            );
            core.stop().await.unwrap();
            assert!(core.try_wait().unwrap().is_some());
            println!("Native authentication, panel and local proxy passed: {kind}");
        }
        std::fs::remove_dir_all(directory).unwrap();
    }
    fn child(address: SocketAddr, mode: &str) -> CoreProcess {
        let executable = std::env::current_exe().unwrap();
        let child = Command::new(&executable)
            .args(["--exact", "core::tests::readiness_child", "--nocapture"])
            .env("WINBOX_READY_TEST_ADDRESS", address.to_string())
            .env("WINBOX_READY_TEST_MODE", mode)
            .stdout(Stdio::null())
            .stderr(Stdio::null())
            .kill_on_drop(true)
            .creation_flags(CREATE_NO_WINDOW)
            .spawn()
            .unwrap();
        CoreProcess {
            child,
            executable,
            output: None,
            dashboard_download: Arc::default(),
            dashboard_log_offset: None,
            dashboard: crate::native_api::Dashboard::default(),
            inbound_override: true,
        }
    }

    #[tokio::test]
    async fn readiness_waits_for_owned_authenticated_api_and_rejects_failures() {
        let reservation = TcpListener::bind("127.0.0.1:0").unwrap();
        let address = reservation.local_addr().unwrap();
        drop(reservation);
        let mut process = child(address, "serve");
        let started = std::time::Instant::now();
        process
            .wait_ready(address, Some("fixture-secret"), Duration::from_secs(5))
            .await
            .unwrap();
        assert!(started.elapsed() >= Duration::from_millis(350));
        assert!(process.try_wait().unwrap().is_none());
        let error = process
            .wait_ready(address, Some("wrong-secret"), Duration::from_millis(300))
            .await
            .unwrap_err();
        assert_eq!(error.kind(), ErrorKind::TimedOut);
        process.stop().await.unwrap();
        assert!(process.try_wait().unwrap().is_some());
        assert!(!owns_tcp_listener(process.id().unwrap_or(0), address).unwrap());

        let mut exited = child(address, "exit");
        let error = exited
            .wait_ready(address, None, Duration::from_secs(5))
            .await
            .unwrap_err();
        assert!(error.to_string().contains("exited before readiness"));

        // A listener owned by this test, not the child, must never satisfy readiness.
        let unrelated = TcpListener::bind(address).unwrap();
        let mut idle = child(address, "idle");
        assert!(owns_tcp_listener(std::process::id(), address).unwrap());
        let error = idle
            .wait_ready(address, None, Duration::from_millis(300))
            .await
            .unwrap_err();
        assert_eq!(error.kind(), ErrorKind::TimedOut);
        idle.stop().await.unwrap();
        drop(unrelated);
    }
}
