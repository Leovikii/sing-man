use crate::core::CoreProcess;
use crate::paths::AppPaths;
use crate::platform::windows::{read_system_proxy, restore_system_proxy, SystemProxySettings};
use chrono::Local;
use serde::Deserialize;
use serde::Serialize;
use std::fs;
use std::io;
use std::path::{Path, PathBuf};
use std::sync::atomic::{AtomicBool, Ordering};
use std::sync::Arc;
use tauri::{AppHandle, Emitter};
use tokio::sync::Mutex;
use tokio::time::{sleep, Duration};
const MAX_APP_LOG_BYTES: u64 = 10 * 1024 * 1024;
const MAX_APP_LOG_ARCHIVES: usize = 5;

#[derive(Clone, Copy, Debug, PartialEq, Eq, Serialize)]
pub enum StartupStatus {
    Detecting,
    Standby,
    #[serde(rename = "Net Timeout")]
    NetTimeout,
    #[serde(rename = "Network Unverified")]
    NetworkUnverified,
}

#[derive(Clone, Copy, Debug, PartialEq, Eq, Serialize)]
#[serde(rename_all = "camelCase")]
pub enum ServiceFailure {
    StartupFailed,
    StartFailed,
    CoreExited,
}

struct RuntimeInner {
    paths: AppPaths,
    core: Mutex<Option<Arc<Mutex<CoreProcess>>>>,
    operation: Mutex<()>,
    exit_requested: tokio::sync::watch::Sender<bool>,
    exit_complete: AtomicBool,
    stopping: AtomicBool,
    permission_pending: AtomicBool,
    permission_notified: AtomicBool,
    busy: AtomicBool,
    kernel_version: std::sync::Mutex<Option<CachedKernelVersion>>,
    app_log_lock: Mutex<()>,
    proxy_error: Mutex<Option<String>>,
    startup_status: Mutex<Option<StartupStatus>>,
    service_failure: Mutex<Option<ServiceFailure>>,
}

#[derive(PartialEq, Eq)]
struct KernelBinaryStamp {
    modified: std::time::SystemTime,
    created: std::time::SystemTime,
    size: u64,
}

impl KernelBinaryStamp {
    fn read(path: &Path) -> io::Result<Self> {
        let metadata = fs::metadata(path)?;
        Ok(Self {
            modified: metadata.modified()?,
            created: metadata.created()?,
            size: metadata.len(),
        })
    }
}

struct CachedKernelVersion {
    stamp: KernelBinaryStamp,
    version: String,
}

#[derive(Clone)]
pub struct RuntimeState {
    inner: Arc<RuntimeInner>,
}

#[derive(Clone, Debug, Deserialize, PartialEq, Eq, Serialize)]
struct PersistedProxyState {
    restore: SystemProxySettings,
    owned: SystemProxySettings,
}

pub struct CoreOperation<'a> {
    _lock: tokio::sync::MutexGuard<'a, ()>,
    busy: &'a AtomicBool,
    app: AppHandle,
}

impl Drop for CoreOperation<'_> {
    fn drop(&mut self) {
        self.busy.store(false, Ordering::Release);
        let _ = self.app.emit("core-busy", false);
    }
}

impl RuntimeState {
    pub fn new(paths: AppPaths) -> Self {
        Self {
            inner: Arc::new(RuntimeInner {
                paths,
                core: Mutex::new(None),
                operation: Mutex::new(()),
                exit_requested: tokio::sync::watch::channel(false).0,
                exit_complete: AtomicBool::new(false),
                stopping: AtomicBool::new(false),
                permission_pending: AtomicBool::new(false),
                permission_notified: AtomicBool::new(false),
                busy: AtomicBool::new(false),
                kernel_version: std::sync::Mutex::new(None),
                app_log_lock: Mutex::new(()),
                proxy_error: Mutex::new(None),
                startup_status: Mutex::new(None),
                service_failure: Mutex::new(None),
            }),
        }
    }

    pub fn paths(&self) -> &AppPaths {
        &self.inner.paths
    }

    pub async fn displayed_kernel_version(&self, probe: fn(&Path) -> String) -> String {
        let runtime = self.clone();
        tokio::task::spawn_blocking(move || {
            let directory = &runtime.paths().core_dir;
            let executable = directory.join("sing-box.exe");
            let Ok(mut cached) = runtime.inner.kernel_version.lock() else {
                return probe(directory);
            };
            let stamp = KernelBinaryStamp::read(&executable).ok();
            if let Some(previous) = cached.as_ref() {
                if stamp.as_ref() == Some(&previous.stamp) {
                    return previous.version.clone();
                }
            }
            let version = probe(directory);
            *cached = stamp
                .filter(|stamp| KernelBinaryStamp::read(&executable).ok().as_ref() == Some(stamp))
                .filter(|_| semver::Version::parse(version.trim_start_matches('v')).is_ok())
                .map(|stamp| CachedKernelVersion {
                    stamp,
                    version: version.clone(),
                });
            version
        })
        .await
        .unwrap_or_else(|_| "Unknown".to_owned())
    }

    pub fn request_exit(&self) -> bool {
        !self.inner.exit_requested.send_replace(true)
    }

    pub fn is_exiting(&self) -> bool {
        *self.inner.exit_requested.borrow()
    }

    pub async fn cancelled(&self) {
        let mut receiver = self.inner.exit_requested.subscribe();
        let _ = receiver.wait_for(|requested| *requested).await;
    }

    pub fn exit_complete(&self) -> bool {
        self.inner.exit_complete.load(Ordering::Acquire)
    }

    pub fn finish_exit(&self) {
        self.inner.exit_complete.store(true, Ordering::Release);
    }

    pub async fn startup_status(&self) -> Option<StartupStatus> {
        *self.inner.startup_status.lock().await
    }

    pub async fn set_startup_status(&self, app: &AppHandle, status: Option<StartupStatus>) {
        let mut current = self.inner.startup_status.lock().await;
        *current = status;
        let _ = app.emit("startup-status", status);
    }

    pub async fn service_failure(&self) -> Option<ServiceFailure> {
        *self.inner.service_failure.lock().await
    }

    pub async fn set_service_failure(&self, app: &AppHandle, failure: Option<ServiceFailure>) {
        let mut current = self.inner.service_failure.lock().await;
        if *current != failure {
            *current = failure;
            let _ = app.emit("service-failure", failure);
        }
    }

    pub async fn operation(&self) -> tokio::sync::MutexGuard<'_, ()> {
        self.inner.operation.lock().await
    }

    pub async fn core_operation(&self, app: &AppHandle) -> CoreOperation<'_> {
        let lock = self.operation().await;
        self.begin_core_operation(app, lock).await
    }

    pub(crate) async fn begin_core_operation<'a>(
        &'a self,
        app: &AppHandle,
        lock: tokio::sync::MutexGuard<'a, ()>,
    ) -> CoreOperation<'a> {
        self.inner.busy.store(true, Ordering::Release);
        let _ = app.emit("core-busy", true);
        self.set_startup_status(app, None).await;
        CoreOperation {
            _lock: lock,
            busy: &self.inner.busy,
            app: app.clone(),
        }
    }

    pub fn permission_pending(&self) -> bool {
        self.inner.permission_pending.load(Ordering::Acquire)
    }

    pub fn set_permission_pending(&self, app: &AppHandle, pending: bool) {
        if self
            .inner
            .permission_pending
            .swap(pending, Ordering::AcqRel)
            == pending
        {
            return;
        }
        let _ = app.emit(
            "permission-required",
            serde_json::json!({
                "pending": pending,
                "prompt": pending && !crate::startup::StartupOptions::from_environment().autostart
            }),
        );
        if let Some(tray) = app.tray_by_id("main") {
            let _ = tray.set_tooltip(Some(if pending {
                "Sing Man - Needs approval"
            } else {
                "Sing Man"
            }));
        }
        if pending
            && crate::startup::StartupOptions::from_environment().autostart
            && !self.inner.permission_notified.swap(true, Ordering::AcqRel)
        {
            crate::platform::notifications::notify_permission(app);
        }
    }

    pub fn core_busy(&self) -> bool {
        self.inner.busy.load(Ordering::Acquire)
    }

    pub async fn core(&self) -> Option<Arc<Mutex<CoreProcess>>> {
        self.inner.core.lock().await.clone()
    }

    pub fn with_current_core<T>(&self, read: impl FnOnce(&CoreProcess) -> T) -> Option<T> {
        let current = self.inner.core.try_lock().ok()?;
        let core = current.as_ref()?.try_lock().ok()?;
        Some(read(&core))
    }

    pub async fn set_core(&self, core: Arc<Mutex<CoreProcess>>) {
        *self.inner.core.lock().await = Some(core);
    }

    pub async fn clear_core_if(&self, expected: &Arc<Mutex<CoreProcess>>) -> bool {
        let mut current = self.inner.core.lock().await;
        if current
            .as_ref()
            .is_some_and(|candidate| Arc::ptr_eq(candidate, expected))
        {
            current.take();
            true
        } else {
            false
        }
    }

    pub async fn remember_proxy_state(
        &self,
        restore: SystemProxySettings,
        owned: SystemProxySettings,
    ) -> io::Result<()> {
        let persisted = PersistedProxyState {
            restore: restore.clone(),
            owned: owned.clone(),
        };
        persist_proxy_state(&self.inner.paths, &persisted)
    }

    pub async fn proxy_error(&self) -> Option<String> {
        self.inner.proxy_error.lock().await.clone()
    }

    pub async fn owns_proxy_before_stop(&self) -> bool {
        let paths = self.inner.paths.clone();
        tokio::task::spawn_blocking(move || {
            let Ok(Some(state)) = load_proxy_state(&paths) else {
                return false;
            };
            read_system_proxy().is_ok_and(|current| current == state.owned)
        })
        .await
        .unwrap_or(false)
    }

    pub async fn restore_proxy_if_owned(
        &self,
        app: &AppHandle,
        stopped_while_owned: bool,
    ) -> io::Result<()> {
        let paths = self.inner.paths.clone();
        let result = tokio::task::spawn_blocking(move || {
            recover_proxy(
                &paths,
                stopped_while_owned,
                read_system_proxy,
                restore_system_proxy,
            )
        })
        .await
        .map_err(io::Error::other)
        .and_then(|result| result);
        let error = result.as_ref().err().map(|error| {
            format!("System proxy recovery failed. Auto-connect paused. Retry Start or check Windows proxy settings. {error}")
        });
        let mut current = self.inner.proxy_error.lock().await;
        if *current != error {
            *current = error;
            let _ = app.emit("proxy-recovery-error", current.as_deref());
        }
        result
    }

    pub fn request_stop(&self, requested: bool) {
        self.inner.stopping.store(requested, Ordering::Release);
    }

    pub fn stop_requested(&self) -> bool {
        self.inner.stopping.load(Ordering::Acquire)
    }

    pub async fn append_app_log(
        &self,
        app: &AppHandle,
        level: &str,
        message: &str,
    ) -> io::Result<()> {
        let _guard = self.inner.app_log_lock.lock().await;
        if let Some(parent) = self.inner.paths.app_log.parent() {
            fs::create_dir_all(parent)?;
        }
        rotate_app_log(&self.inner.paths.app_log)?;
        let entry = format!("[{}] [{level}] {message}\n", local_time_string(true));
        use std::io::Write;
        let mut file = fs::OpenOptions::new()
            .create(true)
            .append(true)
            .open(&self.inner.paths.app_log)?;
        file.write_all(entry.as_bytes())?;
        let _ = app.emit("onAppLog", entry);
        Ok(())
    }

    pub async fn clear_app_log(&self) -> io::Result<()> {
        let _guard = self.inner.app_log_lock.lock().await;
        if let Some(parent) = self.inner.paths.app_log.parent() {
            fs::create_dir_all(parent)?;
        }
        fs::write(&self.inner.paths.app_log, [])
    }

    pub fn clear_kernel_log(&self) -> io::Result<()> {
        fs::create_dir_all(&self.inner.paths.core_dir)?;
        fs::write(&self.inner.paths.kernel_log, [])
    }

    pub fn spawn_core_monitor(&self, app: &AppHandle, core: Arc<Mutex<CoreProcess>>) {
        let state = self.clone();
        let app = app.clone();
        tokio::spawn(async move {
            let exit_status = loop {
                sleep(Duration::from_millis(200)).await;
                let exited = {
                    let mut process = core.lock().await;
                    process.try_wait().unwrap_or(None)
                };
                if let Some(status) = exited {
                    break status;
                }
            };

            let _operation = state.operation().await;
            if state.clear_core_if(&core).await {
                if let Err(error) = state.restore_proxy_if_owned(&app, false).await {
                    let _ = state
                        .append_app_log(
                            &app,
                            "ERROR",
                            &format!("System proxy recovery failed: {error}"),
                        )
                        .await;
                }
                if !state.stop_requested() {
                    let _ = state
                        .append_app_log(
                            &app,
                            "WARN",
                            &format!("Core process stopped unexpectedly: {exit_status}"),
                        )
                        .await;
                    state
                        .set_service_failure(&app, Some(ServiceFailure::CoreExited))
                        .await;
                }
                let _ = app.emit("status", false);
            }
        });
    }
}

fn load_proxy_state(paths: &AppPaths) -> io::Result<Option<PersistedProxyState>> {
    match fs::read(paths.system_proxy_file()) {
        Ok(bytes) => serde_json::from_slice(&bytes)
            .map(Some)
            .map_err(io::Error::other),
        Err(error) if error.kind() == io::ErrorKind::NotFound => Ok(None),
        Err(error) => Err(error),
    }
}

fn recover_proxy(
    paths: &AppPaths,
    stopped_while_owned: bool,
    read: impl FnOnce() -> io::Result<SystemProxySettings>,
    restore: impl FnOnce(&SystemProxySettings) -> io::Result<()>,
) -> io::Result<()> {
    let Some(mut state) = load_proxy_state(paths)? else {
        return Ok(());
    };
    let current = read()?;
    // sing-box disables its proxy on graceful exit while leaving the address and bypass list.
    if stopped_while_owned
        && state.owned.enabled == Some(true)
        && current.enabled == Some(false)
        && current.server == state.owned.server
        && current.override_list == state.owned.override_list
    {
        state.owned = current.clone();
        persist_proxy_state(paths, &state)?;
    }
    if current == state.owned {
        restore(&state.restore)?;
    }
    // Keep the recovery record on failure so a retry cannot lose the original settings.
    fs::remove_file(paths.system_proxy_file())
}

fn persist_proxy_state(paths: &AppPaths, state: &PersistedProxyState) -> io::Result<()> {
    let bytes = serde_json::to_vec_pretty(state)
        .map_err(|_| io::Error::other("system proxy state could not be serialized"))?;
    crate::storage::atomic_write(&paths.system_proxy_file(), &bytes)
        .map_err(|_| io::Error::other("system proxy state could not be written"))
}

fn rotate_app_log(path: &Path) -> io::Result<()> {
    let metadata = match fs::metadata(path) {
        Ok(metadata) => metadata,
        Err(error) if error.kind() == io::ErrorKind::NotFound => return Ok(()),
        Err(error) => return Err(error),
    };
    if metadata.len() < MAX_APP_LOG_BYTES {
        return Ok(());
    }

    for index in (1..MAX_APP_LOG_ARCHIVES).rev() {
        let source = app_log_archive_path(path, index);
        let destination = app_log_archive_path(path, index + 1);
        if destination.exists() {
            fs::remove_file(&destination)?;
        }
        match fs::rename(source, destination) {
            Ok(()) => {}
            Err(error) if error.kind() == io::ErrorKind::NotFound => {}
            Err(error) => return Err(error),
        }
    }

    let first_archive = app_log_archive_path(path, 1);
    if first_archive.exists() {
        fs::remove_file(&first_archive)?;
    }
    fs::rename(path, first_archive)
}

fn app_log_archive_path(path: &Path, index: usize) -> PathBuf {
    let mut archive = path.as_os_str().to_os_string();
    archive.push(format!(".{index}"));
    archive.into()
}

pub(crate) fn local_time_string(with_seconds: bool) -> String {
    if with_seconds {
        Local::now().format("%Y-%m-%d %H:%M:%S").to_string()
    } else {
        Local::now().format("%Y-%m-%d %H:%M").to_string()
    }
}

#[cfg(test)]
mod tests {
    use super::{
        app_log_archive_path, load_proxy_state, local_time_string, persist_proxy_state,
        rotate_app_log, AppPaths, PersistedProxyState, RuntimeState, MAX_APP_LOG_BYTES,
    };
    use crate::platform::windows::SystemProxySettings;
    use std::fs;
    use std::time::{SystemTime, UNIX_EPOCH};

    #[tokio::test]
    async fn displayed_kernel_version_reuses_probe_until_binary_changes() {
        use std::sync::atomic::{AtomicUsize, Ordering};

        static PROBES: AtomicUsize = AtomicUsize::new(0);
        let root = std::env::temp_dir().join(format!(
            "sing-man-version-cache-{}-{}",
            std::process::id(),
            SystemTime::now()
                .duration_since(UNIX_EPOCH)
                .unwrap()
                .as_nanos()
        ));
        let runtime = RuntimeState::new(AppPaths::from_data_dir(&root));
        let core_dir = &runtime.paths().core_dir;
        fs::create_dir_all(core_dir).unwrap();
        let binary = core_dir.join("sing-box.exe");
        let probe = |directory: &std::path::Path| {
            PROBES.fetch_add(1, Ordering::Relaxed);
            fs::read_to_string(directory.join("sing-box.exe")).unwrap_or_default()
        };
        fs::write(&binary, "1.14.7").unwrap();
        assert_eq!(runtime.displayed_kernel_version(probe).await, "1.14.7");
        assert_eq!(runtime.displayed_kernel_version(probe).await, "1.14.7");
        assert_eq!(PROBES.load(Ordering::Relaxed), 1);
        fs::write(&binary, "1.15.0-alpha.16").unwrap();
        assert_eq!(
            runtime.displayed_kernel_version(probe).await,
            "1.15.0-alpha.16"
        );
        assert_eq!(PROBES.load(Ordering::Relaxed), 2);
        fs::remove_file(binary).unwrap();
        assert!(runtime.displayed_kernel_version(probe).await.is_empty());
        fs::remove_dir(core_dir).unwrap();
        fs::remove_dir(root).unwrap();
    }

    #[tokio::test]
    async fn quit_cancels_pending_download_and_releases_operation_lock() {
        let runtime = RuntimeState::new(AppPaths::from_data_dir(std::env::temp_dir()));
        let download = async {
            let _lock = runtime.operation().await;
            assert!(runtime.request_exit());
            std::future::pending::<()>().await;
        };
        tokio::time::timeout(std::time::Duration::from_secs(1), async {
            tokio::select! {
                biased;
                _ = runtime.cancelled() => {},
                _ = download => panic!("download must be cancelled"),
            }
            let _cleanup_lock = runtime.operation().await;
            // Late subscribers see Quit as well; repeated Quit does not spawn cleanup twice.
            runtime.cancelled().await;
            assert!(!runtime.request_exit());
            assert!(!runtime.exit_complete());
            runtime.finish_exit();
            assert!(runtime.exit_complete());
        })
        .await
        .unwrap();
    }

    #[test]
    fn persisted_proxy_marker_round_trips_atomically() {
        let nonce = SystemTime::now()
            .duration_since(UNIX_EPOCH)
            .expect("clock")
            .as_nanos();
        let root = std::env::temp_dir().join(format!("winbox-proxy-marker-{nonce}"));
        let paths = AppPaths::from_data_dir(&root);
        let state = PersistedProxyState {
            restore: SystemProxySettings {
                enabled: Some(false),
                server: Some("proxy.example:8080".to_owned()),
                override_list: None,
            },
            owned: SystemProxySettings {
                enabled: Some(true),
                server: Some("127.0.0.1:7893".to_owned()),
                override_list: Some("<local>".to_owned()),
            },
        };

        persist_proxy_state(&paths, &state).expect("persist marker");
        assert_eq!(load_proxy_state(&paths).unwrap(), Some(state.clone()));

        assert!(super::recover_proxy(
            &paths,
            false,
            || Err(std::io::Error::other("registry read failed")),
            |_| panic!("must not restore without reading current settings")
        )
        .is_err());
        assert_eq!(load_proxy_state(&paths).unwrap(), Some(state.clone()));

        // Failed recovery must preserve the marker across a process restart.
        assert!(super::recover_proxy(
            &paths,
            false,
            || Ok(state.owned.clone()),
            |_| { Err(std::io::Error::other("registry write failed")) }
        )
        .is_err());
        assert_eq!(load_proxy_state(&paths).unwrap(), Some(state.clone()));
        let mut restored = false;
        super::recover_proxy(
            &paths,
            false,
            || Ok(state.owned.clone()),
            |previous| {
                assert_eq!(previous, &state.restore);
                restored = true;
                Ok(())
            },
        )
        .unwrap();
        assert!(restored);
        assert!(!paths.system_proxy_file().exists());

        let mut disabled = state.owned.clone();
        disabled.enabled = Some(false);
        persist_proxy_state(&paths, &state).unwrap();
        super::recover_proxy(
            &paths,
            false,
            || Ok(disabled.clone()),
            |_| panic!("must preserve a proxy disabled outside an orderly stop"),
        )
        .unwrap();
        persist_proxy_state(&paths, &state).unwrap();
        assert!(super::recover_proxy(
            &paths,
            true,
            || Ok(disabled.clone()),
            |_| Err(std::io::Error::other("registry write failed")),
        )
        .is_err());
        assert_eq!(load_proxy_state(&paths).unwrap().unwrap().owned, disabled);
        super::recover_proxy(
            &paths,
            false,
            || Ok(disabled),
            |previous| {
                assert_eq!(previous, &state.restore);
                Ok(())
            },
        )
        .unwrap();
        assert!(!paths.system_proxy_file().exists());

        // A newer setting owned by another app must remain untouched.
        persist_proxy_state(&paths, &state).unwrap();
        super::recover_proxy(
            &paths,
            true,
            || Ok(state.restore.clone()),
            |_| panic!("must not overwrite another proxy"),
        )
        .unwrap();
        assert!(!paths.system_proxy_file().exists());

        // An unreadable/corrupt record is a visible error, not 'nothing to recover'.
        fs::write(paths.system_proxy_file(), b"invalid json").unwrap();
        assert!(super::recover_proxy(
            &paths,
            false,
            || panic!("invalid marker"),
            |_| panic!("invalid marker")
        )
        .is_err());
        assert!(paths.system_proxy_file().exists());

        fs::remove_dir_all(root).expect("test cleanup");
    }

    #[test]
    fn session_log_reset_preserves_application_history() {
        let nonce = SystemTime::now()
            .duration_since(UNIX_EPOCH)
            .expect("clock")
            .as_nanos();
        let root = std::env::temp_dir().join(format!("winbox-session-logs-{nonce}"));
        let paths = AppPaths::from_data_dir(&root);
        fs::create_dir_all(&paths.core_dir).expect("core directory");
        fs::write(&paths.app_log, b"old app log").expect("app log");
        fs::write(&paths.kernel_log, b"old kernel log").expect("kernel log");

        RuntimeState::new(paths.clone())
            .clear_kernel_log()
            .expect("clear kernel log");

        assert_eq!(fs::read(&paths.app_log).expect("app log"), b"old app log");
        assert_eq!(fs::read(&paths.kernel_log).expect("kernel log"), b"");
        fs::remove_dir_all(root).expect("test cleanup");
    }

    #[test]
    fn app_log_rotation_keeps_five_archives() {
        let nonce = SystemTime::now()
            .duration_since(UNIX_EPOCH)
            .expect("clock")
            .as_nanos();
        let root = std::env::temp_dir().join(format!("winbox-log-rotation-{nonce}"));
        let paths = AppPaths::from_data_dir(&root);
        fs::create_dir_all(&root).expect("data directory");
        fs::write(&paths.app_log, vec![b'x'; MAX_APP_LOG_BYTES as usize]).expect("current app log");
        for index in 1..=5 {
            fs::write(
                app_log_archive_path(&paths.app_log, index),
                format!("archive-{index}"),
            )
            .expect("archive");
        }

        rotate_app_log(&paths.app_log).expect("rotate app log");

        assert!(!paths.app_log.exists());
        assert_eq!(
            fs::read_to_string(app_log_archive_path(&paths.app_log, 1))
                .expect("archive 1")
                .len(),
            MAX_APP_LOG_BYTES as usize
        );
        assert_eq!(
            fs::read_to_string(app_log_archive_path(&paths.app_log, 2)).expect("archive 2"),
            "archive-1"
        );
        assert_eq!(
            fs::read_to_string(app_log_archive_path(&paths.app_log, 5)).expect("archive 5"),
            "archive-4"
        );
        assert!(!app_log_archive_path(&paths.app_log, 6).exists());
        fs::remove_dir_all(root).expect("test cleanup");
    }

    #[test]
    fn local_time_uses_legacy_log_shape() {
        let value = local_time_string(true);
        assert_eq!(value.len(), 19);
        for (index, byte) in value.bytes().enumerate() {
            match index {
                4 | 7 => assert_eq!(byte, b'-'),
                10 => assert_eq!(byte, b' '),
                13 | 16 => assert_eq!(byte, b':'),
                _ => assert!(byte.is_ascii_digit()),
            }
        }
    }
}
