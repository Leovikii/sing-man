use crate::core::CoreProcess;
use crate::models::{
    AppearancePreferences, DataSnapshot, Profile, DEFAULT_MIXED_CONFIG, DEFAULT_TUN_CONFIG,
};
use crate::native_api::{Dashboard, DashboardDownload, PreparedApi, MANAGED_DASHBOARD_PATH};
use crate::paths::AppPaths;
use crate::platform::windows::{
    configure_hidden_command, get_uwp_apps as platform_get_uwp_apps, owns_tcp_listener,
    query_autostart, read_system_proxy, replace_file_with_backup, restore_system_proxy,
    set_autostart, set_loopback_exemptions,
};
use crate::runtime::{RuntimeState, StartupStatus};
use crate::startup::network::{smart_connect, Decision};
use crate::storage::{Storage, StorageError};
use crate::updates::{expected_sing_box_asset_name, stage_sing_box_archive, TargetArchitecture};
use reqwest::{Client, Url};
use serde::{Deserialize, Serialize};
use serde_json::{json, Value};
use std::collections::BTreeSet;
use std::fs;
use std::io::{self, Read};
use std::path::{Path, PathBuf};
use std::process::Command;
use std::sync::Arc;
use std::time::Duration;
use tauri::image::Image;
use tauri::menu::CheckMenuItem;
use tauri::Theme;
use tauri::{AppHandle, Emitter, Manager, State};
use tauri_plugin_updater::{Updater, UpdaterExt};
use tokio::io::AsyncWriteExt;
use tokio::sync::Mutex;
use uuid::Uuid;

const MAX_PROFILE_BYTES: usize = 32 * 1024 * 1024;
const MAX_UPDATE_BYTES: u64 = 512 * 1024 * 1024;
const HTTP_USER_AGENT: &str = "sing-box";
const PROGRAM_REPOSITORY: &str = "https://github.com/Leovikii/sing-man";
const PROGRAM_REPOSITORY_API: &str = "https://api.github.com/repos/Leovikii/sing-man";
const PRODUCT_RELEASE_PREFIX: &str = "v";

#[derive(Debug, Serialize)]
pub struct AppError {
    pub code: String,
    pub message: String,
}

impl AppError {
    fn new(code: &str, message: &str) -> Self {
        Self {
            code: code.to_owned(),
            message: message.to_owned(),
        }
    }
    fn detailed(code: &str, message: impl Into<String>) -> Self {
        Self {
            code: code.to_owned(),
            message: message.into(),
        }
    }
    fn invalid_input(message: &str) -> Self {
        Self::new("invalid_input", message)
    }
    fn operation_failed() -> Self {
        Self::new("operation_failed", "The requested operation failed")
    }
    fn storage_load() -> Self {
        Self::new(
            "storage_load_failed",
            "Failed to load local application data",
        )
    }
    fn storage_write() -> Self {
        Self::new(
            "storage_write_failed",
            "Failed to save local application data",
        )
    }
    fn invalid_override_type() -> Self {
        Self::new(
            "invalid_override_type",
            "Override type must be tun or mixed",
        )
    }
    fn invalid_override_json() -> Self {
        Self::new(
            "invalid_override_json",
            "Inbound must be a JSON object with the matching tun or mixed type",
        )
    }
    fn update_failed() -> Self {
        Self::new("update_failed", "The update could not be completed")
    }
}

fn io_error_detail(error: &io::Error) -> String {
    match error.raw_os_error() {
        Some(code) => format!("{} (OS error {code})", error),
        None => error.to_string(),
    }
}

fn update_phase_error(code: &str, phase: &str, error: impl std::fmt::Display) -> AppError {
    AppError::detailed(code, format!("Kernel update {phase} failed: {error}"))
}

async fn log_update_phase(
    runtime: &RuntimeState,
    app: &AppHandle,
    level: &str,
    message: impl Into<String>,
) {
    let message = message.into();
    let _ = runtime.append_app_log(app, level, &message).await;
}

fn safe_error_message(error: &AppError) -> &str {
    if error.code == "config_invalid" {
        "configuration rejected"
    } else {
        error.message.as_str()
    }
}

async fn log_command_failure(
    runtime: &RuntimeState,
    app: &AppHandle,
    operation: &str,
    error: &AppError,
) {
    if error.code == "permission_required" {
        return;
    }
    let message = format!(
        "{operation} failed [{}]: {}",
        error.code,
        safe_error_message(error)
    );
    let _ = runtime.append_app_log(app, "ERROR", &message).await;
}

async fn log_failed_result<T>(
    runtime: &RuntimeState,
    app: &AppHandle,
    operation: &str,
    result: Result<T, AppError>,
) -> Result<T, AppError> {
    if let Err(error) = &result {
        log_command_failure(runtime, app, operation, error).await;
    }
    result
}

impl From<StorageError> for AppError {
    fn from(error: StorageError) -> Self {
        map_storage_write_error(error)
    }
}

#[derive(Debug, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct InitDataDto {
    pub running: bool,
    pub core_busy: bool,
    pub startup_status: Option<crate::runtime::StartupStatus>,
    pub service_failure: Option<crate::runtime::ServiceFailure>,
    pub elevated: bool,
    pub permission_pending: bool,
    pub proxy_error: Option<String>,
    pub autostart: bool,
    pub program_updates_enabled: bool,
    pub handoff_action: Option<crate::handoff::Action>,
    pub core_exists: bool,
    pub local_version: String,
    pub tun_mode: bool,
    pub sys_proxy: bool,
    pub inbound_override: InboundOverrideState,
    pub profiles: Vec<Profile>,
    pub active_profile: Option<Profile>,
    pub profile_ready: bool,
    pub mirror: String,
    pub mirror_enabled: bool,
    pub auto_connect_state: String,
    pub ipv6_enabled: bool,
    pub pre_release: bool,
    pub log_level: String,
    pub log_to_file: bool,
    pub close_behavior: String,
}

#[derive(Debug, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct InboundOverrideState {
    enabled: bool,
    editable: bool,
    restart_required: bool,
}

async fn inbound_override_state(runtime: &RuntimeState, enabled: bool) -> InboundOverrideState {
    let restart_required = match runtime.core().await {
        Some(core) => core.lock().await.inbound_override != enabled,
        None => false,
    };
    InboundOverrideState {
        enabled,
        editable: true,
        restart_required,
    }
}

#[tauri::command]
pub async fn set_inbound_override(
    app: AppHandle,
    enabled: bool,
    storage: State<'_, Storage>,
    runtime: State<'_, RuntimeState>,
) -> Result<InboundOverrideState, AppError> {
    let _operation = runtime.operation().await;
    let handoff = app.state::<crate::handoff::HandoffState>();
    if handoff.busy.load(std::sync::atomic::Ordering::Acquire) {
        return Err(AppError::new(
            "handoff_in_progress",
            "Privilege change is in progress",
        ));
    }
    let (tun_mode, sys_proxy) = {
        let mut pending = handoff
            .pending_mode
            .lock()
            .map_err(|_| AppError::operation_failed())?;
        let modes = storage.update(|snapshot| {
            snapshot.settings.inbound_override = enabled;
            Ok::<_, AppError>((snapshot.state.tun_mode, snapshot.state.sys_proxy))
        })?;
        *pending = None;
        modes
    };
    runtime.set_permission_pending(&app, false);
    let state = inbound_override_state(&runtime, enabled).await;
    refresh_tray(&app, runtime.core().await.is_some(), tun_mode, sys_proxy);
    Ok(state)
}

#[derive(Debug, Deserialize)]
struct ReleaseInfo {
    tag_name: String,
    #[serde(default)]
    body: Option<String>,
    #[serde(default)]
    prerelease: bool,
    #[serde(default)]
    draft: bool,
    #[serde(default)]
    assets: Vec<ReleaseAsset>,
}

#[derive(Debug, Deserialize)]
struct ReleaseAsset {
    name: String,
    browser_download_url: String,
    #[serde(default)]
    digest: Option<String>,
}

#[derive(Debug, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct ReleaseUpdateDto {
    pub version: String,
    pub changelog: String,
}

#[derive(Debug, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct UwpAppDto {
    pub sid: String,
    pub display_name: String,
    pub package_name: String,
    pub is_exempt: bool,
}

#[derive(Clone)]
pub struct TrayMenuState {
    pub mode_mixed: CheckMenuItem<tauri::Wry>,
    pub mode_tun: CheckMenuItem<tauri::Wry>,
    pub mode_proxy: CheckMenuItem<tauri::Wry>,
    pub stop: CheckMenuItem<tauri::Wry>,
}

async fn init_data_from_snapshot(
    storage: &Storage,
    runtime: &RuntimeState,
    snapshot: DataSnapshot,
    program_updates_enabled: bool,
) -> InitDataDto {
    let core_exists = storage.paths().core_dir.join("sing-box.exe").is_file();
    let active_profile = snapshot
        .profiles
        .iter()
        .find(|profile| profile.id == snapshot.state.active_id)
        .cloned();
    let profile_ready = active_profile_path(&snapshot, storage.paths()).is_ok();
    InitDataDto {
        running: runtime.core().await.is_some(),
        core_busy: runtime.core_busy(),
        startup_status: runtime.startup_status().await,
        service_failure: runtime.service_failure().await,
        elevated: crate::platform::privileges::is_elevated().unwrap_or(false),
        permission_pending: runtime.permission_pending(),
        proxy_error: runtime.proxy_error().await,
        autostart: crate::startup::StartupOptions::from_environment().autostart,
        program_updates_enabled,
        handoff_action: None,
        core_exists,
        local_version: local_version(&storage.paths().core_dir),
        tun_mode: snapshot.state.tun_mode,
        sys_proxy: snapshot.state.sys_proxy,
        inbound_override: inbound_override_state(runtime, snapshot.settings.inbound_override).await,
        profiles: snapshot.profiles,
        active_profile,
        profile_ready,
        mirror: snapshot.settings.mirror,
        mirror_enabled: snapshot.settings.mirror_enabled,
        auto_connect_state: snapshot.settings.auto_connect_state,
        ipv6_enabled: snapshot.settings.ipv6_enabled,
        pre_release: snapshot.settings.pre_release,
        log_level: snapshot.settings.log_level,
        log_to_file: snapshot.settings.log_to_file,
        close_behavior: snapshot.settings.close_behavior,
    }
}

#[tauri::command]
pub async fn get_init_data(
    app: AppHandle,
    storage: State<'_, Storage>,
    runtime: State<'_, RuntimeState>,
) -> Result<InitDataDto, AppError> {
    let snapshot = log_failed_result(
        &runtime,
        &app,
        "Load application state",
        storage.load().map_err(|_| AppError::storage_load()),
    )
    .await?;
    let mut data =
        init_data_from_snapshot(&storage, &runtime, snapshot, program_updates_enabled(&app)).await;
    data.handoff_action = app
        .state::<crate::handoff::HandoffState>()
        .initial
        .lock()
        .map_err(|_| AppError::operation_failed())?
        .clone();
    Ok(data)
}

#[tauri::command]
pub fn get_product_version(app: AppHandle) -> String {
    app.package_info().version.to_string()
}

#[tauri::command]
pub fn get_system_ui_language() -> &'static str {
    use windows::Win32::Globalization::GetUserDefaultUILanguage;
    if unsafe { GetUserDefaultUILanguage() } & 0x03ff == 0x04 {
        "zh-Hans"
    } else {
        "en"
    }
}

fn program_updates_enabled(app: &AppHandle) -> bool {
    app.config().bundle.active
}

fn ensure_program_updates_enabled(app: &AppHandle) -> Result<(), AppError> {
    if program_updates_enabled(app) {
        Ok(())
    } else {
        Err(AppError::new(
            "program_updates_disabled",
            "Application updates are unavailable in the standalone review build",
        ))
    }
}

#[tauri::command]
pub async fn recover_system_proxy(
    app: AppHandle,
    runtime: State<'_, RuntimeState>,
) -> Result<(), AppError> {
    let _operation = runtime.operation().await;
    if runtime.core().await.is_some() {
        return Err(AppError::invalid_input(
            "Stop sing-box before recovering the system proxy",
        ));
    }
    let result = runtime
        .restore_proxy_if_owned(&app)
        .await
        .map_err(|error| AppError::detailed("proxy_recovery_failed", error.to_string()));
    log_failed_result(&runtime, &app, "System proxy recovery", result).await
}

#[derive(Serialize)]
pub struct ConfigurationPreview {
    filename: String,
    content: String,
}

#[tauri::command]
pub async fn read_profile_configuration(
    id: String,
    storage: State<'_, Storage>,
) -> Result<Option<ConfigurationPreview>, AppError> {
    let storage = storage.inner().clone();
    tauri::async_runtime::spawn_blocking(move || read_profile_preview(&storage, &id))
        .await
        .map_err(|_| AppError::operation_failed())?
}

fn read_profile_preview(
    storage: &Storage,
    id: &str,
) -> Result<Option<ConfigurationPreview>, AppError> {
    let snapshot = storage.load().map_err(|_| AppError::storage_load())?;
    if !snapshot.profiles.iter().any(|profile| profile.id == id) {
        return Ok(None);
    }
    let path = storage
        .paths()
        .profile_file(id)
        .map_err(|_| AppError::invalid_input("Profile id is invalid"))?;
    let file = match fs::File::open(&path) {
        Ok(file) => file,
        Err(error) if error.kind() == io::ErrorKind::NotFound => return Ok(None),
        Err(_) => return Err(AppError::operation_failed()),
    };
    let mut content = String::new();
    file.take(MAX_PROFILE_BYTES as u64 + 1)
        .read_to_string(&mut content)
        .map_err(|_| AppError::operation_failed())?;
    if content.len() > MAX_PROFILE_BYTES {
        return Err(AppError::invalid_input(
            "Configuration exceeds the size limit",
        ));
    }
    Ok(Some(ConfigurationPreview {
        filename: format!("{id}.json"),
        content,
    }))
}

const UNRESTRICTED_PORTS: &str = "unrestricted_ports";

fn unrestricted_ports(profile: &Profile) -> bool {
    profile
        .extra
        .get(UNRESTRICTED_PORTS)
        .and_then(Value::as_bool)
        == Some(true)
}

#[tauri::command]
pub async fn get_unrestricted_ports(
    id: String,
    storage: State<'_, Storage>,
) -> Result<Option<bool>, AppError> {
    let storage = storage.inner().clone();
    tauri::async_runtime::spawn_blocking(move || {
        let snapshot = storage.load().map_err(|_| AppError::storage_load())?;
        let Some(profile) = snapshot.profiles.iter().find(|profile| profile.id == id) else {
            return Ok(None);
        };
        if unrestricted_ports(profile) {
            return Ok(Some(true));
        }
        let Some(preview) = read_profile_preview(&storage, &id)? else {
            return Ok(None);
        };
        Ok(serde_json::from_str(&preview.content)
            .ok()
            .filter(crate::port_scope::supported)
            .map(|_| false))
    })
    .await
    .map_err(|_| AppError::operation_failed())?
}

#[tauri::command]
pub async fn set_unrestricted_ports(
    app: AppHandle,
    id: String,
    enabled: bool,
    storage: State<'_, Storage>,
    runtime: State<'_, RuntimeState>,
) -> Result<(), AppError> {
    let _operation = runtime.core_operation(&app).await;
    let previous = storage.load().map_err(|_| AppError::storage_load())?;
    if previous.state.active_id != id {
        return Err(AppError::invalid_input(
            "The active profile changed. Try again.",
        ));
    }
    let mut next = previous.clone();
    let profile = next
        .profiles
        .iter_mut()
        .find(|profile| profile.id == id)
        .ok_or_else(|| AppError::invalid_input("Profile is missing"))?;
    if unrestricted_ports(profile) == enabled {
        return Ok(());
    }
    if enabled {
        profile
            .extra
            .insert(UNRESTRICTED_PORTS.to_owned(), Value::Bool(true));
    } else {
        profile.extra.remove(UNRESTRICTED_PORTS);
    }
    let source = active_profile_path(&next, storage.paths())?;
    let core_dir = &storage.paths().core_dir;
    let candidate = build_runtime_config(&source, &next)?;
    check_runtime_candidate(core_dir, &candidate)?;

    let running_config = if runtime.core().await.is_some() {
        let bytes =
            fs::read(core_dir.join("config.json")).map_err(|_| AppError::operation_failed())?;
        let original: Value =
            serde_json::from_slice(&bytes).map_err(|_| AppError::operation_failed())?;
        let _ = app.emit("core-restarting", ());
        let stopped = stop_core_impl(&app, &runtime).await;
        if stopped.starts_with("Error") {
            let _ = app.emit("status", runtime.core().await.is_some());
            return Err(AppError::detailed("core_stop_failed", stopped));
        }
        Some(original)
    } else {
        None
    };
    let result = async {
        if running_config.is_some() {
            start_core_with_config(&app, &storage, &runtime, &next, candidate).await?;
        }
        storage.update(|current| {
            let profile = current
                .profiles
                .iter_mut()
                .find(|profile| profile.id == id)
                .ok_or_else(|| AppError::invalid_input("Profile is missing"))?;
            if enabled {
                profile
                    .extra
                    .insert(UNRESTRICTED_PORTS.to_owned(), Value::Bool(true));
            } else {
                profile.extra.remove(UNRESTRICTED_PORTS);
            }
            Ok::<_, AppError>(())
        })
    }
    .await;
    if let Some(original) = running_config {
        let running = if result.is_ok() {
            true
        } else {
            let stopped = stop_core_impl(&app, &runtime).await;
            let restored = if stopped.starts_with("Error") {
                Err(stopped)
            } else {
                start_core_with_config(&app, &storage, &runtime, &previous, original)
                    .await
                    .map_err(|error| error.message)
            };
            if let Err(error) = restored {
                let running = runtime.core().await.is_some();
                let _ = app.emit("status", running);
                refresh_tray(
                    &app,
                    running,
                    previous.state.tun_mode,
                    previous.state.sys_proxy,
                );
                return Err(AppError::detailed(
                    "rollback_failed",
                    format!("Could not restore the previous profile: {error}"),
                ));
            }
            true
        };
        let _ = app.emit("status", running);
        refresh_tray(&app, running, next.state.tun_mode, next.state.sys_proxy);
    }
    result
}

fn validate_override_type(name: &str) -> Result<(), AppError> {
    if matches!(name, "tun" | "mixed") {
        Ok(())
    } else {
        Err(AppError::invalid_override_type())
    }
}

fn override_from_snapshot(snapshot: &DataSnapshot, name: &str) -> Result<String, AppError> {
    validate_override_type(name)?;
    match name {
        "tun" => Ok(snapshot.tun_config.clone()),
        "mixed" => Ok(snapshot.mixed_config.clone()),
        _ => unreachable!("override type was validated"),
    }
}

fn default_override(name: &str) -> Result<&'static str, AppError> {
    validate_override_type(name)?;
    match name {
        "tun" => Ok(DEFAULT_TUN_CONFIG),
        "mixed" => Ok(DEFAULT_MIXED_CONFIG),
        _ => unreachable!("override type was validated"),
    }
}

#[tauri::command]
pub fn get_override(name: String, storage: State<'_, Storage>) -> Result<String, AppError> {
    let snapshot = storage.load().map_err(|_| AppError::storage_load())?;
    override_from_snapshot(&snapshot, &name)
}

#[tauri::command]
pub fn get_default_override(name: String) -> Result<String, AppError> {
    default_override(&name).map(str::to_owned)
}

fn map_storage_write_error(error: StorageError) -> AppError {
    match error {
        StorageError::InvalidOverride { kind, .. } => AppError::detailed(
            "invalid_override_json",
            format!("Inbound must be a JSON object with type '{kind}'"),
        ),
        StorageError::Io { .. } | StorageError::Json { .. } => AppError::storage_write(),
    }
}

#[tauri::command]
pub fn save_override(
    name: String,
    content: String,
    storage: State<'_, Storage>,
) -> Result<(), AppError> {
    validate_override_type(&name)?;
    storage
        .save_override(&name, &content)
        .map_err(map_storage_write_error)
}

#[tauri::command]
pub fn reset_override(name: String, storage: State<'_, Storage>) -> Result<(), AppError> {
    let content = default_override(&name)?;
    storage
        .save_override(&name, content)
        .map_err(map_storage_write_error)
}

#[tauri::command(rename_all = "camelCase")]
pub fn save_settings(
    mirror: String,
    enabled: bool,
    storage: State<'_, Storage>,
) -> Result<String, AppError> {
    if enabled {
        validate_http_url(&mirror)?;
    }
    storage.update(|snapshot| {
        snapshot.settings.mirror = mirror;
        snapshot.settings.mirror_enabled = enabled;
        Ok::<_, AppError>(())
    })?;
    Ok("Success".to_owned())
}

fn autostart_name(app: &AppHandle) -> &'static str {
    if app.config().identifier == crate::REVIEW_IDENTIFIER {
        "Sing Man Review"
    } else {
        "WinBox"
    }
}

#[tauri::command]
pub async fn get_start_on_boot(app: AppHandle) -> Result<bool, AppError> {
    let name = autostart_name(&app);
    tauri::async_runtime::spawn_blocking(move || {
        let executable = std::env::current_exe()?;
        query_autostart(&executable, name)
    })
    .await
    .map_err(|error| AppError::detailed("autostart_query_failed", error.to_string()))?
    .map_err(|error| {
        AppError::detailed(
            "autostart_query_failed",
            format!("Could not read startup entry: {error}"),
        )
    })
}

#[tauri::command]
pub async fn set_start_on_boot(
    enabled: bool,
    app: AppHandle,
    runtime: State<'_, RuntimeState>,
) -> Result<bool, AppError> {
    let result = async {
        let name = autostart_name(&app);
        tauri::async_runtime::spawn_blocking(move || {
            let executable = std::env::current_exe()?;
            set_autostart(&executable, name, enabled)
        })
        .await
        .map_err(|error| AppError::detailed("autostart_failed", error.to_string()))?
        .map_err(|error| {
            AppError::detailed(
                "autostart_failed",
                format!(
                    "Could not {} startup entry: {error}",
                    if enabled { "enable" } else { "remove" }
                ),
            )
        })
    }
    .await;
    log_failed_result(&runtime, &app, "Change startup entry", result).await
}

#[tauri::command]
pub fn set_auto_connect(state: String, storage: State<'_, Storage>) -> Result<String, AppError> {
    if !matches!(state.as_str(), "off" | "smart" | "always") {
        return Err(AppError::invalid_input(
            "Auto-connect state must be off, smart, or always",
        ));
    }
    storage.update(|snapshot| {
        snapshot.settings.auto_connect_state = state;
        Ok::<_, AppError>(())
    })?;
    Ok("Success".to_owned())
}

#[tauri::command]
pub fn get_preferences(storage: State<'_, Storage>) -> Result<AppearancePreferences, AppError> {
    let settings = storage
        .load()
        .map_err(|_| AppError::storage_load())?
        .settings;
    Ok(AppearancePreferences {
        theme_mode: settings.theme_mode,
        color_scheme: settings.color_scheme,
        language: settings.language,
    })
}

#[tauri::command]
pub fn save_preferences(
    preferences: AppearancePreferences,
    storage: State<'_, Storage>,
) -> Result<(), AppError> {
    if !matches!(preferences.theme_mode.as_str(), "light" | "dark" | "system") {
        return Err(AppError::invalid_input("Theme mode is invalid"));
    }
    storage.update(|snapshot| {
        snapshot.settings.theme_mode = preferences.theme_mode;
        snapshot.settings.color_scheme = preferences.color_scheme;
        snapshot.settings.language = preferences.language;
        Ok::<_, AppError>(())
    })?;
    Ok(())
}

fn window_theme(mode: &str) -> Result<Option<Theme>, AppError> {
    match mode {
        "light" => Ok(Some(Theme::Light)),
        "dark" => Ok(Some(Theme::Dark)),
        "system" => Ok(None),
        _ => Err(AppError::invalid_input("Theme mode is invalid")),
    }
}

#[tauri::command]
pub fn set_window_theme(app: AppHandle, mode: String, dark: Option<bool>) -> Result<(), AppError> {
    let theme = window_theme(&mode)?;
    let window = app
        .get_webview_window("main")
        .ok_or_else(AppError::operation_failed)?;
    let dark = match theme {
        Some(Theme::Light) => false,
        Some(Theme::Dark) => true,
        _ => dark.unwrap_or_else(|| window.theme().is_ok_and(|theme| theme == Theme::Dark)),
    };
    window
        .set_theme(theme)
        .map_err(|_| AppError::operation_failed())?;
    let hwnd = window.hwnd().map_err(|_| AppError::operation_failed())?;
    crate::platform::windows::apply_mica(hwnd, dark)
        .map_err(|error| AppError::detailed("mica_unavailable", error.to_string()))
}

#[tauri::command(rename_all = "camelCase")]
pub async fn save_mode(
    app: AppHandle,
    tun_mode: bool,
    sys_proxy: bool,
    storage: State<'_, Storage>,
    runtime: State<'_, RuntimeState>,
) -> Result<String, AppError> {
    if app
        .state::<crate::handoff::HandoffState>()
        .busy
        .load(std::sync::atomic::Ordering::Acquire)
    {
        return Err(AppError::new(
            "handoff_in_progress",
            "Privilege change is in progress",
        ));
    }
    // Serialize with tray/startup operations without announcing an offline save
    // as a kernel restart. A running kernel must change mode through apply_state.
    let _operation = runtime.operation().await;
    if runtime.core().await.is_some() {
        return Err(AppError::invalid_input(
            "The kernel started while saving mode; retry the mode change",
        ));
    }
    if !storage
        .load()
        .map_err(|_| AppError::storage_load())?
        .settings
        .inbound_override
    {
        return Err(AppError::invalid_input("Inbound override is off"));
    }
    runtime.set_permission_pending(&app, false);
    *app.state::<crate::handoff::HandoffState>()
        .pending_mode
        .lock()
        .map_err(|_| AppError::operation_failed())? = None;
    let storage = storage.inner().clone();
    tauri::async_runtime::spawn_blocking(move || {
        storage
            .save_mode(tun_mode, sys_proxy)
            .map_err(map_storage_write_error)?;
        Ok("Success".to_owned())
    })
    .await
    .map_err(|error| AppError::detailed("mode_save_failed", error.to_string()))?
}

#[tauri::command]
pub fn toggle_ipv6(enabled: bool, storage: State<'_, Storage>) -> Result<String, AppError> {
    storage.update(|snapshot| {
        snapshot.settings.ipv6_enabled = enabled;
        Ok::<_, AppError>(())
    })?;
    Ok("Success".to_owned())
}

#[tauri::command]
pub fn set_pre_release(enabled: bool, storage: State<'_, Storage>) -> Result<String, AppError> {
    storage.update(|snapshot| {
        snapshot.settings.pre_release = enabled;
        Ok::<_, AppError>(())
    })?;
    Ok("Success".to_owned())
}

#[tauri::command(rename_all = "camelCase")]
pub fn set_log_config(
    level: String,
    to_file: bool,
    storage: State<'_, Storage>,
) -> Result<String, AppError> {
    if !level.is_empty()
        && !matches!(
            level.as_str(),
            "trace" | "debug" | "info" | "warn" | "error" | "fatal" | "panic"
        )
    {
        return Err(AppError::invalid_input("Log level is invalid"));
    }
    storage.update(|snapshot| {
        snapshot.settings.log_level = level;
        snapshot.settings.log_to_file = to_file;
        Ok::<_, AppError>(())
    })?;
    Ok("Success".to_owned())
}

#[tauri::command]
pub fn set_close_behavior(
    behavior: String,
    storage: State<'_, Storage>,
) -> Result<String, AppError> {
    if !matches!(behavior.as_str(), "ask" | "tray" | "quit") {
        return Err(AppError::invalid_input("Close behavior is invalid"));
    }
    storage.update(|snapshot| {
        snapshot.settings.close_behavior = behavior;
        Ok::<_, AppError>(())
    })?;
    Ok("Success".to_owned())
}

#[tauri::command(rename_all = "camelCase")]
pub async fn apply_state(
    app: AppHandle,
    target_tun: bool,
    target_proxy: bool,
    storage: State<'_, Storage>,
    runtime: State<'_, RuntimeState>,
) -> Result<String, AppError> {
    let target = requested_mode(target_tun, target_proxy)
        .map_or(ServiceTarget::Running(false), |(tun, proxy)| {
            ServiceTarget::Mode(tun, proxy)
        });
    let result = apply_state_impl(&app, target, &storage, &runtime).await;
    log_failed_result(&runtime, &app, "Change service state", result).await
}

#[tauri::command]
pub async fn set_service_running(
    app: AppHandle,
    running: bool,
    storage: State<'_, Storage>,
    runtime: State<'_, RuntimeState>,
) -> Result<String, AppError> {
    let result = apply_state_impl(&app, ServiceTarget::Running(running), &storage, &runtime).await;
    log_failed_result(&runtime, &app, "Change service state", result).await
}

fn requested_mode(target_tun: bool, target_proxy: bool) -> Option<(bool, bool)> {
    (target_tun || target_proxy).then_some((target_tun, target_proxy))
}

#[derive(Clone, Copy)]
enum ServiceTarget {
    Running(bool),
    Mode(bool, bool),
    Resume(bool, bool),
}

async fn apply_state_impl(
    app: &AppHandle,
    target: ServiceTarget,
    storage: &Storage,
    runtime: &RuntimeState,
) -> Result<String, AppError> {
    if app
        .state::<crate::handoff::HandoffState>()
        .busy
        .load(std::sync::atomic::Ordering::Acquire)
    {
        return Err(AppError::new(
            "handoff_in_progress",
            "Privilege change is in progress",
        ));
    }
    let _operation = runtime.core_operation(app).await;
    let mut snapshot = storage.load().map_err(|_| AppError::storage_load())?;

    if matches!(target, ServiceTarget::Running(false)) {
        let _ = app.emit("core-stopping", ());
        let result = stop_core_impl(app, runtime).await;
        if result == "Stopped" || result.starts_with("Error:") {
            let level = if result == "Stopped" { "INFO" } else { "ERROR" };
            let _ = runtime
                .append_app_log(app, level, &format!("Stop sing-box: {result}"))
                .await;
        }
        if result == "Stopped" || result == "Already stopped" {
            let _ = app.emit("status", false);
            let _ = app.emit(
                "state-sync",
                json!({
                    "tunMode": snapshot.state.tun_mode,
                    "sysProxy": snapshot.state.sys_proxy
                }),
            );
            refresh_tray(
                app,
                false,
                snapshot.state.tun_mode,
                snapshot.state.sys_proxy,
            );
        }
        return Ok(result);
    }

    let inbound_override = snapshot.settings.inbound_override;
    let (target_tun, target_proxy) = match target {
        ServiceTarget::Mode(..) if !inbound_override => {
            return Err(AppError::invalid_input("Inbound override is off"))
        }
        ServiceTarget::Mode(false, false) => {
            return Err(AppError::invalid_input("Select a connection mode"))
        }
        ServiceTarget::Mode(tun, proxy) | ServiceTarget::Resume(tun, proxy) if inbound_override => {
            (tun, proxy || !tun)
        }
        _ => {
            let tun = snapshot.state.tun_mode;
            (tun, snapshot.state.sys_proxy || (inbound_override && !tun))
        }
    };

    if active_profile_path(&snapshot, storage.paths()).is_err() {
        return Ok("config-missing".to_owned());
    }
    let core = runtime.core().await;
    let was_running = core.is_some();
    if was_running && matches!(target, ServiceTarget::Running(true)) {
        return Ok("Success".to_owned());
    }
    let applied_override = match core {
        Some(core) => core.lock().await.inbound_override,
        None => inbound_override,
    };
    let mode_changed = inbound_override
        && (snapshot.state.tun_mode != target_tun || snapshot.state.sys_proxy != target_proxy);
    let needs_restart = !was_running || mode_changed || applied_override != inbound_override;

    let previous = snapshot.clone();
    snapshot.state.tun_mode = target_tun;
    snapshot.state.sys_proxy = target_proxy;
    if config_needs_admin(&build_runtime_config(
        &active_profile_path(&snapshot, storage.paths())?,
        &snapshot,
    )?) && !crate::platform::privileges::is_elevated()
        .map_err(|e| AppError::detailed("permission_check_failed", e.to_string()))?
    {
        *app.state::<crate::handoff::HandoffState>()
            .pending_mode
            .lock()
            .map_err(|_| AppError::operation_failed())? = Some((target_tun, target_proxy));
        if !was_running && mode_changed {
            storage
                .save_mode(target_tun, target_proxy)
                .map_err(map_storage_write_error)?;
            let _ = app.emit(
                "state-sync",
                json!({"tunMode": target_tun, "sysProxy": target_proxy}),
            );
        }
        runtime.set_permission_pending(app, true);
        return Err(AppError::new(
            "permission_required",
            "Administrator authorization is required",
        ));
    }
    if mode_changed {
        storage
            .save_mode(target_tun, target_proxy)
            .map_err(map_storage_write_error)?;
    }
    if !needs_restart {
        let _ = app.emit(
            "state-sync",
            json!({"tunMode": target_tun, "sysProxy": target_proxy}),
        );
        return Ok("Success".to_owned());
    }

    let _ = app.emit(
        if was_running {
            "core-restarting"
        } else {
            "core-starting"
        },
        (),
    );
    if was_running {
        let stop_result = stop_core_impl(app, runtime).await;
        if stop_result.starts_with("Error") {
            if mode_changed {
                let _ = storage.save_mode(previous.state.tun_mode, previous.state.sys_proxy);
            }
            let _ = app.emit("status", runtime.core().await.is_some());
            let _ = app.emit(
                "state-sync",
                json!({
                    "tunMode": previous.state.tun_mode,
                    "sysProxy": previous.state.sys_proxy
                }),
            );
            return Ok(stop_result);
        }
    }
    match start_core_impl(app, storage, runtime, &snapshot).await {
        Ok(()) => {
            let _ = app.emit("status", true);
            let _ = app.emit(
                "state-sync",
                json!({"tunMode": target_tun, "sysProxy": target_proxy}),
            );
            refresh_tray(app, true, target_tun, target_proxy);
            Ok("Success".to_owned())
        }
        Err(error) => {
            if mode_changed {
                let _ = storage.save_mode(previous.state.tun_mode, previous.state.sys_proxy);
            }
            log_command_failure(runtime, app, "Start sing-box", &error).await;
            if !runtime.permission_pending() {
                runtime
                    .set_service_failure(app, Some(crate::runtime::ServiceFailure::StartFailed))
                    .await;
            }
            let _ = app.emit("status", false);
            Ok(format!("Error: {}", error.message))
        }
    }
}

#[tauri::command]
pub async fn restart_core(
    app: AppHandle,
    storage: State<'_, Storage>,
    runtime: State<'_, RuntimeState>,
) -> Result<String, AppError> {
    let result = restart_core_impl(&app, &storage, &runtime).await;
    log_failed_result(&runtime, &app, "Restart sing-box", result).await
}

async fn restart_core_impl(
    app: &AppHandle,
    storage: &Storage,
    runtime: &RuntimeState,
) -> Result<String, AppError> {
    if app
        .state::<crate::handoff::HandoffState>()
        .busy
        .load(std::sync::atomic::Ordering::Acquire)
    {
        return Err(AppError::new(
            "handoff_in_progress",
            "Privilege change is in progress",
        ));
    }
    let _operation = runtime.core_operation(app).await;
    if runtime.core().await.is_none() {
        return Ok("Error: Core is not running".to_owned());
    }
    let snapshot = storage.load().map_err(|_| AppError::storage_load())?;
    let candidate =
        build_runtime_config(&active_profile_path(&snapshot, storage.paths())?, &snapshot)?;
    if inbound_override_state(runtime, snapshot.settings.inbound_override)
        .await
        .restart_required
    {
        check_runtime_candidate(&storage.paths().core_dir, &candidate)?;
    }
    if config_needs_admin(&candidate)
        && !crate::platform::privileges::is_elevated()
            .map_err(|e| AppError::detailed("permission_check_failed", e.to_string()))?
    {
        *app.state::<crate::handoff::HandoffState>()
            .pending_mode
            .lock()
            .map_err(|_| AppError::operation_failed())? =
            Some((snapshot.state.tun_mode, snapshot.state.sys_proxy));
        runtime.set_permission_pending(app, true);
        return Err(AppError::new(
            "permission_required",
            "Administrator authorization is required",
        ));
    }
    let _ = app.emit("core-restarting", ());
    let stop_result = stop_core_impl(app, runtime).await;
    if stop_result.starts_with("Error") {
        let _ = app.emit("status", runtime.core().await.is_some());
        return Ok(stop_result);
    }
    match start_core_with_config(app, storage, runtime, &snapshot, candidate).await {
        Ok(()) => {
            let _ = app.emit("status", true);
            let _ = app.emit(
                "state-sync",
                json!({
                    "tunMode": snapshot.state.tun_mode,
                    "sysProxy": snapshot.state.sys_proxy
                }),
            );
            refresh_tray(app, true, snapshot.state.tun_mode, snapshot.state.sys_proxy);
            Ok("Success".to_owned())
        }
        Err(error) => {
            log_command_failure(runtime, app, "Restart sing-box", &error).await;
            if !runtime.permission_pending() {
                runtime
                    .set_service_failure(app, Some(crate::runtime::ServiceFailure::StartFailed))
                    .await;
            }
            let _ = app.emit("status", false);
            refresh_tray(
                app,
                false,
                snapshot.state.tun_mode,
                snapshot.state.sys_proxy,
            );
            Ok(format!("Error: {}", error.message))
        }
    }
}

async fn report_tray_result(
    app: &AppHandle,
    runtime: &RuntimeState,
    result: Result<String, AppError>,
) {
    let message = match result {
        Ok(message) if matches!(message.as_str(), "Success" | "Stopped" | "Already stopped") => {
            return
        }
        Ok(message) => message,
        Err(error) if error.code == "permission_required" => {
            let _ = show(app.clone());
            let _ = app.emit("show-authorization", ());
            return;
        }
        Err(error) => error.message,
    };
    let _ = runtime.append_app_log(app, "ERROR", &message).await;
}

pub async fn apply_state_from_tray(app: AppHandle, target_tun: bool, target_proxy: bool) {
    let storage = app.state::<Storage>().inner().clone();
    let runtime = app.state::<RuntimeState>().inner().clone();
    let target = if target_tun || target_proxy {
        ServiceTarget::Mode(target_tun, target_proxy)
    } else {
        let raw_config = storage
            .load()
            .is_ok_and(|snapshot| !snapshot.settings.inbound_override);
        ServiceTarget::Running(raw_config && runtime.core().await.is_none())
    };
    let result = apply_state_impl(&app, target, &storage, &runtime).await;
    report_tray_result(&app, &runtime, result).await;
}

pub async fn restart_core_from_tray(app: AppHandle) {
    let storage = app.state::<Storage>().inner().clone();
    let runtime = app.state::<RuntimeState>().inner().clone();
    let result = restart_core_impl(&app, &storage, &runtime).await;
    report_tray_result(&app, &runtime, result).await;
}

#[tauri::command]
pub async fn add_profile(
    app: AppHandle,
    id: String,
    name: String,
    url: String,
    storage: State<'_, Storage>,
    runtime: State<'_, RuntimeState>,
) -> Result<Profile, AppError> {
    let result = async {
        validate_profile_fields(&name, &url)?;
        Uuid::parse_str(&id).map_err(|_| AppError::invalid_input("Profile id must be a UUID"))?;
        if let Some(existing) = storage
            .load()?
            .profiles
            .into_iter()
            .find(|profile| profile.id == id)
        {
            if existing.name == name && existing.url == url {
                return Ok(existing);
            }
            return Err(AppError::invalid_input("Profile id is already in use"));
        }
        if !storage.paths().core_dir.join("sing-box.exe").is_file() {
            let error = AppError::new("kernel_missing", "Kernel is not installed");
            log_command_failure(runtime.inner(), &app, "Profile add", &error).await;
            return Err(error);
        }
        let content = download_bytes(&url, MAX_PROFILE_BYTES).await?;
        validate_profile_json(&content)?;
        let _operation = runtime.operation().await;
        let path = storage
            .paths()
            .profile_file(&id)
            .map_err(|_| AppError::invalid_input("Profile id is invalid"))?;
        let staged = path.with_extension(format!("tmp-{}", Uuid::new_v4()));
        write_atomic(&staged, &content).map_err(|_| AppError::operation_failed())?;
        if let Err(error) = run_core_check(&storage.paths().core_dir, &staged) {
            let _ = fs::remove_file(&staged);
            return Err(error);
        }
        let profile = Profile {
            id: id.clone(),
            name,
            url,
            path: format!("profiles/{id}.json"),
            updated: current_time_string(),
            ..Profile::default()
        };
        let committed = storage.update(|next| {
            if let Some(existing) = next.profiles.iter().find(|item| item.id == id) {
                if existing.name == profile.name && existing.url == profile.url {
                    return Ok(existing.clone());
                }
                return Err(AppError::invalid_input("Profile id is already in use"));
            }
            fs::rename(&staged, &path).map_err(|_| AppError::operation_failed())?;
            next.profiles.push(profile.clone());
            if next.state.active_id.is_empty() {
                next.state.active_id = id.clone();
            }
            Ok::<_, AppError>(profile)
        });
        let _ = fs::remove_file(&staged);
        let committed = committed?;
        let _ = app.emit("log", "Profile added");
        Ok(committed)
    }
    .await;
    log_failed_result(runtime.inner(), &app, "Profile add", result).await
}

#[tauri::command]
pub async fn delete_profile(
    id: String,
    storage: State<'_, Storage>,
    runtime: State<'_, RuntimeState>,
) -> Result<(), AppError> {
    delete_stored_profile(&id, &storage, &runtime).await
}

async fn delete_stored_profile(
    id: &str,
    storage: &Storage,
    runtime: &RuntimeState,
) -> Result<(), AppError> {
    let _operation = runtime.operation().await;
    let running = runtime.core().await.is_some();
    storage.update(|snapshot| {
        if !snapshot.profiles.iter().any(|profile| profile.id == id) {
            return Ok(());
        }
        if snapshot.state.active_id == id {
            if running {
                return Err(AppError::invalid_input(
                    "Stop sing-box to delete the selected profile",
                ));
            }
            snapshot.state.active_id.clear();
        }
        snapshot.profiles.retain(|profile| profile.id != id);
        Ok::<_, AppError>(())
    })?;
    if let Ok(path) = storage.paths().profile_file(id) {
        let _ = fs::remove_file(path);
    }
    Ok(())
}

#[tauri::command(rename_all = "camelCase")]
pub fn edit_profile(
    id: String,
    name: String,
    url: String,
    storage: State<'_, Storage>,
) -> Result<String, AppError> {
    validate_profile_fields(&name, &url)?;
    storage.update(|snapshot| {
        let Some(profile) = snapshot
            .profiles
            .iter_mut()
            .find(|profile| profile.id == id)
        else {
            return Ok("Error: Profile not found".to_owned());
        };
        profile.name = name;
        profile.url = url;
        Ok("Success".to_owned())
    })
}

#[tauri::command]
pub async fn select_profile(
    app: AppHandle,
    id: String,
    storage: State<'_, Storage>,
    runtime: State<'_, RuntimeState>,
) -> Result<String, AppError> {
    let _operation = runtime.core_operation(&app).await;
    let mut snapshot = storage.load().map_err(|_| AppError::storage_load())?;
    if !snapshot.profiles.iter().any(|profile| profile.id == id) {
        return Ok("Error: Profile not found".to_owned());
    }
    let was_running = runtime.core().await.is_some();
    let previous = snapshot.clone();
    storage.update(|current| {
        if !current.profiles.iter().any(|profile| profile.id == id) {
            return Err(AppError::invalid_input("Profile no longer exists"));
        }
        current.state.active_id = id.clone();
        snapshot = current.clone();
        Ok::<_, AppError>(())
    })?;
    if was_running {
        let _ = app.emit("core-restarting", ());
        let stop_result = stop_core_impl(&app, &runtime).await;
        if stop_result.starts_with("Error") {
            let _ = storage.update(|current| {
                if current.state.active_id == id {
                    current.state.active_id = previous.state.active_id.clone();
                }
                Ok::<_, AppError>(())
            });
            let _ = app.emit(
                "state-sync",
                json!({
                    "tunMode": previous.state.tun_mode,
                    "sysProxy": previous.state.sys_proxy
                }),
            );
            return Ok(stop_result);
        }
        if let Err(error) = start_core_impl(&app, &storage, &runtime, &snapshot).await {
            let _ = storage.update(|current| {
                if current.state.active_id == id {
                    current.state.active_id = previous.state.active_id.clone();
                }
                Ok::<_, AppError>(())
            });
            if start_core_impl(&app, &storage, &runtime, &previous)
                .await
                .is_ok()
            {
                let _ = app.emit("status", true);
                let _ = app.emit(
                    "state-sync",
                    json!({
                        "tunMode": previous.state.tun_mode,
                        "sysProxy": previous.state.sys_proxy
                    }),
                );
            } else {
                let _ = app.emit("status", false);
            }
            return Ok(format!("Error: {}", error.message));
        }
        let _ = app.emit("status", true);
    }
    Ok("Success".to_owned())
}

fn commit_profile_update(
    storage: &Storage,
    profile: &Profile,
    temp: &Path,
) -> Result<(), AppError> {
    let path = storage
        .paths()
        .profile_file(&profile.id)
        .map_err(|_| AppError::invalid_input("Profile id is invalid"))?;
    storage.update(|next| {
        let current = next
            .profiles
            .iter_mut()
            .find(|item| item.id == profile.id)
            .filter(|item| item.url == profile.url)
            .ok_or_else(|| {
                AppError::invalid_input("Profile changed while downloading. Retry the update.")
            })?;
        if unrestricted_ports(current) {
            let bytes = fs::read(temp).map_err(|_| AppError::operation_failed())?;
            let config = serde_json::from_slice(&bytes)
                .map_err(|_| AppError::invalid_input("Profile JSON is invalid"))?;
            if !crate::port_scope::supported(&config) {
                return Err(AppError::new("port_override_unsupported", "The new configuration no longer supports unrestricted ports. Turn off the override before updating."));
            }
        }
        fs::rename(temp, &path).map_err(|_| AppError::operation_failed())?;
        current.updated = current_time_string();
        current.path = format!("profiles/{}.json", current.id);
        Ok::<_, AppError>(())
    })
}

#[tauri::command]
pub async fn update_active_profile(
    app: AppHandle,
    storage: State<'_, Storage>,
    runtime: State<'_, RuntimeState>,
) -> Result<String, AppError> {
    let result = async {
        let snapshot = storage.load().map_err(|_| AppError::storage_load())?;
        let Some(profile) = snapshot
            .profiles
            .iter()
            .find(|profile| profile.id == snapshot.state.active_id)
            .cloned()
        else {
            let error = AppError::new("profile_missing", "No active profile");
            log_command_failure(runtime.inner(), &app, "Profile update", &error).await;
            return Ok("Error: No active profile".to_owned());
        };
        validate_profile_fields(&profile.name, &profile.url)?;
        let content = download_bytes(&profile.url, MAX_PROFILE_BYTES).await?;
        validate_profile_json(&content)?;
        let _operation = runtime.operation().await;
        let path = storage
            .paths()
            .profile_file(&profile.id)
            .map_err(|_| AppError::invalid_input("Profile id is invalid"))?;
        let temp = path.with_extension(format!("tmp-{}", Uuid::new_v4()));
        write_atomic(&temp, &content).map_err(|_| AppError::operation_failed())?;
        if let Err(error) = run_core_check(&storage.paths().core_dir, &temp) {
            let _ = fs::remove_file(&temp);
            return Err(error);
        }
        let mut current = storage.load().map_err(|_| AppError::storage_load())?;
        if current
            .profiles
            .iter()
            .find(|item| item.id == profile.id)
            .is_some_and(unrestricted_ports)
        {
            current.state.active_id = profile.id.clone();
            let checked = build_runtime_config(&temp, &current).and_then(|candidate| {
                check_runtime_candidate(&storage.paths().core_dir, &candidate)
            });
            if let Err(error) = checked {
                let _ = fs::remove_file(&temp);
                return Err(error);
            }
        }
        let committed = commit_profile_update(&storage, &profile, &temp);
        let _ = fs::remove_file(&temp);
        committed?;
        let _ = app.emit("log", "Profile updated");
        Ok("Success".to_owned())
    }
    .await;
    log_failed_result(runtime.inner(), &app, "Profile update", result).await
}

#[tauri::command]
pub async fn get_app_log(runtime: State<'_, RuntimeState>) -> Result<String, AppError> {
    let content = fs::read_to_string(&runtime.paths().app_log).unwrap_or_default();
    Ok(limit_log_lines(&content, 5_000))
}

#[tauri::command]
pub async fn clear_app_log(runtime: State<'_, RuntimeState>) -> Result<String, AppError> {
    runtime
        .clear_app_log()
        .await
        .map_err(|_| AppError::operation_failed())?;
    Ok("Success".to_owned())
}

#[tauri::command]
pub fn get_uwp_apps() -> Result<Vec<UwpAppDto>, AppError> {
    let apps = platform_get_uwp_apps().map_err(|_| AppError::operation_failed())?;
    Ok(apps
        .into_iter()
        .map(|app| UwpAppDto {
            sid: app.sid,
            display_name: app.display_name,
            package_name: app.package_name,
            is_exempt: app.is_exempt,
        })
        .collect())
}

#[tauri::command(rename_all = "camelCase")]
pub fn set_uwp_loopback_exemptions(selected_sids: Vec<String>) -> Result<String, AppError> {
    if !crate::platform::privileges::is_elevated()
        .map_err(|e| AppError::detailed("permission_check_failed", e.to_string()))?
    {
        return Err(AppError::new(
            "permission_required",
            "Administrator authorization is required",
        ));
    }
    let apps = platform_get_uwp_apps().map_err(|_| AppError::operation_failed())?;
    let current: BTreeSet<_> = apps
        .iter()
        .filter(|app| app.is_exempt)
        .map(|app| app.sid.clone())
        .collect();
    let selected: BTreeSet<_> = selected_sids.into_iter().collect();
    let add = selected.difference(&current).cloned().collect::<Vec<_>>();
    let remove = current.difference(&selected).cloned().collect::<Vec<_>>();
    set_loopback_exemptions(&add, &remove).map_err(|_| AppError::operation_failed())?;
    Ok("Success".to_owned())
}

#[tauri::command]
pub async fn open_dashboard(
    app: AppHandle,
    runtime: State<'_, RuntimeState>,
) -> Result<(), AppError> {
    let core = runtime
        .core()
        .await
        .ok_or_else(|| AppError::new("core_stopped", "Start the core before opening Web UI"))?;
    let mut process = core.lock().await;
    if process
        .try_wait()
        .map_err(|_| AppError::operation_failed())?
        .is_some()
    {
        return Err(AppError::new(
            "core_stopped",
            "Start the core before opening Web UI",
        ));
    }
    let Dashboard::Configured { url, .. } = &process.dashboard else {
        return Err(AppError::new(
            "dashboard_unavailable",
            "No dashboard is available",
        ));
    };
    tauri_plugin_opener::OpenerExt::opener(&app)
        .open_url(url.clone(), None::<String>)
        .map_err(|_| AppError::operation_failed())
}

#[derive(Serialize)]
#[serde(
    tag = "state",
    rename_all = "camelCase",
    rename_all_fields = "camelCase"
)]
pub enum DashboardPanelDto {
    Loading,
    Downloading,
    Disabled,
    BrowserOnly,
    Unavailable {
        can_open_in_browser: bool,
        #[serde(skip_serializing_if = "Option::is_none")]
        reason: Option<DashboardIssue>,
    },
    Ready {
        url: String,
        managed: bool,
        session: u32,
    },
}

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
pub enum DashboardIssue {
    Download,
    Api,
}

fn missing_dashboard(download: DashboardDownload) -> DashboardPanelDto {
    match download {
        DashboardDownload::Waiting => DashboardPanelDto::Loading,
        DashboardDownload::Downloading => DashboardPanelDto::Downloading,
        DashboardDownload::Failed => DashboardPanelDto::Unavailable {
            can_open_in_browser: false,
            reason: Some(DashboardIssue::Download),
        },
        DashboardDownload::Complete => DashboardPanelDto::Unavailable {
            can_open_in_browser: false,
            reason: None,
        },
    }
}

#[tauri::command]
pub async fn get_dashboard_panel(
    runtime: State<'_, RuntimeState>,
) -> Result<DashboardPanelDto, AppError> {
    let Some(core) = runtime.core().await else {
        return Ok(DashboardPanelDto::Unavailable {
            can_open_in_browser: false,
            reason: None,
        });
    };
    let (dashboard, pid, download) = {
        let process = core.lock().await;
        let download = if matches!(
            &process.dashboard,
            Dashboard::Configured {
                managed_secret: Some(_),
                ..
            }
        ) {
            process.dashboard_download(&runtime.paths().kernel_log)
        } else {
            DashboardDownload::Waiting
        };
        (process.dashboard.clone(), process.id(), download)
    };
    let (address, url, secret) = match dashboard {
        Dashboard::Disabled => return Ok(DashboardPanelDto::Disabled),
        Dashboard::Invalid(_) => {
            return Ok(DashboardPanelDto::Unavailable {
                can_open_in_browser: false,
                reason: None,
            })
        }
        Dashboard::Configured {
            address,
            url,
            managed_secret,
        } => (address, url, managed_secret),
    };
    if !address.ip().is_loopback() {
        return Ok(DashboardPanelDto::BrowserOnly);
    }
    let unavailable = DashboardPanelDto::Unavailable {
        can_open_in_browser: true,
        reason: None,
    };
    let Some(pid) = pid.filter(|&pid| owns_tcp_listener(pid, address).unwrap_or_default()) else {
        return Ok(unavailable);
    };
    let managed = secret.is_some();
    if managed
        && !runtime
            .paths()
            .core_dir
            .join(MANAGED_DASHBOARD_PATH)
            .join("index.html")
            .is_file()
    {
        return Ok(missing_dashboard(download));
    }
    let Ok(client) = Client::builder()
        .no_proxy()
        .redirect(reqwest::redirect::Policy::none())
        .timeout(Duration::from_secs(3))
        .build()
    else {
        return Ok(unavailable);
    };
    Ok(match client.get(&url).send().await {
        Ok(response) if response.status().is_success() => {
            let headers = response.headers();
            if !headers
                .get(reqwest::header::CONTENT_TYPE)
                .and_then(|value| value.to_str().ok())
                .is_some_and(|value| {
                    value
                        .split(';')
                        .next()
                        .is_some_and(|kind| kind.trim().eq_ignore_ascii_case("text/html"))
                })
            {
                return Ok(unavailable);
            }
            if headers.contains_key("x-frame-options")
                || headers
                    .get_all("content-security-policy")
                    .iter()
                    .filter_map(|value| value.to_str().ok())
                    .flat_map(|value| value.split(';'))
                    .any(|directive| {
                        directive
                            .split_whitespace()
                            .next()
                            .is_some_and(|name| name.eq_ignore_ascii_case("frame-ancestors"))
                    })
            {
                return Ok(DashboardPanelDto::BrowserOnly);
            }
            if let Some(secret) = secret {
                let connected =
                    match crate::native_api::Api::new(format!("http://{address}"), Some(secret)) {
                        Ok(api) => matches!(
                            tokio::time::timeout(Duration::from_secs(3), api.version()).await,
                            Ok(Ok(_))
                        ),
                        Err(_) => false,
                    };
                if !connected {
                    return Ok(DashboardPanelDto::Unavailable {
                        can_open_in_browser: true,
                        reason: Some(DashboardIssue::Api),
                    });
                }
            }
            if runtime
                .core()
                .await
                .is_some_and(|current| Arc::ptr_eq(&current, &core))
            {
                DashboardPanelDto::Ready {
                    url,
                    managed,
                    session: pid,
                }
            } else {
                unavailable
            }
        }
        Ok(response) if response.status() == reqwest::StatusCode::NOT_FOUND => {
            missing_dashboard(download)
        }
        _ => unavailable,
    })
}

#[tauri::command]
pub async fn get_managed_dashboard_secret(
    url: String,
    runtime: State<'_, RuntimeState>,
) -> Result<String, AppError> {
    if let Some(core) = runtime.core().await {
        let process = core.lock().await;
        if let Dashboard::Configured {
            url: current,
            managed_secret: Some(secret),
            ..
        } = &process.dashboard
        {
            if *current == url {
                return Ok(secret.clone());
            }
        }
    }
    Err(AppError::new(
        "dashboard_unavailable",
        "The dashboard has changed",
    ))
}
#[tauri::command]
pub fn open_url(app: AppHandle, url: String) -> Result<(), AppError> {
    validate_http_url(&url)?;
    tauri_plugin_opener::OpenerExt::opener(&app)
        .open_url(url, None::<String>)
        .map_err(|_| AppError::operation_failed())
}

#[tauri::command]
pub fn minimize(app: AppHandle) -> Result<(), AppError> {
    app.get_webview_window("main")
        .ok_or_else(AppError::operation_failed)?
        .minimize()
        .map_err(|_| AppError::operation_failed())
}

#[tauri::command]
pub fn minimize_to_tray(app: AppHandle) -> Result<(), AppError> {
    app.get_webview_window("main")
        .ok_or_else(AppError::operation_failed)?
        .hide()
        .map_err(|_| AppError::operation_failed())
}

#[tauri::command]
pub fn frontend_ready(app: AppHandle) -> Result<(), AppError> {
    let show_requested = app
        .state::<std::sync::Mutex<crate::startup::StartupWindow>>()
        .lock()
        .unwrap()
        .release(true);
    if show_requested {
        show(app)?;
    }
    Ok(())
}

pub fn show(app: AppHandle) -> Result<(), AppError> {
    let restore_maximized = {
        let state = app.state::<std::sync::Mutex<crate::startup::StartupWindow>>();
        let mut startup = state.lock().unwrap();
        if !startup.request_show() {
            return Ok(());
        }
        startup.has_shown = true;
        std::mem::take(&mut startup.restore_maximized)
    };
    let window = app
        .get_webview_window("main")
        .ok_or_else(AppError::operation_failed)?;
    if restore_maximized {
        let _ = window.maximize();
    }
    window.show().map_err(|_| AppError::operation_failed())?;
    window
        .unminimize()
        .map_err(|_| AppError::operation_failed())?;
    window.set_focus().map_err(|_| AppError::operation_failed())
}

#[tauri::command]
pub fn quit(app: AppHandle) {
    app.exit(0);
}

pub(crate) fn refresh_tray(app: &AppHandle, running: bool, tun_mode: bool, sys_proxy: bool) {
    let override_inbounds = app
        .try_state::<Storage>()
        .and_then(|storage| storage.load().ok())
        .is_none_or(|snapshot| snapshot.settings.inbound_override);
    let tun_mode = tun_mode && override_inbounds;
    let sys_proxy = sys_proxy && override_inbounds;
    let (icon_bytes, tooltip) = match (running, tun_mode, sys_proxy) {
        (true, true, true) => (
            include_bytes!("../../frontend/icon/tray_mixed.ico"),
            "Sing Man - Mixed",
        ),
        (true, true, false) => (
            include_bytes!("../../frontend/icon/tray_tun.ico"),
            "Sing Man - Tun",
        ),
        (true, false, true) => (
            include_bytes!("../../frontend/icon/tray_proxy.ico"),
            "Sing Man - Proxy",
        ),
        (true, false, false) => (
            include_bytes!("../../frontend/icon/tray.ico"),
            "Sing Man - Running",
        ),
        _ => (
            include_bytes!("../../frontend/icon/tray.ico"),
            "Sing Man - Stopped",
        ),
    };
    let tooltip = if app.state::<RuntimeState>().permission_pending() {
        "Sing Man - Needs approval"
    } else {
        tooltip
    };
    if let Some(tray) = app.tray_by_id("main") {
        if let Ok(icon) = Image::from_bytes(icon_bytes) {
            let _ = tray.set_icon(Some(icon));
        }
        let _ = tray.set_tooltip(Some(tooltip));
    }
    if let Some(menu) = app.try_state::<TrayMenuState>() {
        let _ = menu.mode_mixed.set_enabled(override_inbounds);
        let _ = menu.mode_tun.set_enabled(override_inbounds);
        let _ = menu.mode_proxy.set_enabled(override_inbounds);
        let _ = menu
            .mode_mixed
            .set_checked(running && tun_mode && sys_proxy);
        let _ = menu.mode_tun.set_checked(running && tun_mode && !sys_proxy);
        let _ = menu
            .mode_proxy
            .set_checked(running && !tun_mode && sys_proxy);
        let _ = menu.stop.set_text(if !override_inbounds && !running {
            "Start Service"
        } else {
            "Stop Service"
        });
        let _ = menu.stop.set_checked(!running && override_inbounds);
    }
}

#[tauri::command]
pub async fn check_update(
    app: AppHandle,
    storage: State<'_, Storage>,
    runtime: State<'_, RuntimeState>,
) -> Result<ReleaseUpdateDto, AppError> {
    let result = async {
        let snapshot = storage.load().map_err(|_| AppError::storage_load())?;
        let release = latest_release(
            "https://api.github.com/repos/SagerNet/sing-box",
            snapshot.settings.pre_release,
        )
        .await?;
        if release.tag_name.is_empty() {
            return Err(AppError::new(
                "update_check_failed",
                "No release version found",
            ));
        }
        Ok(ReleaseUpdateDto {
            changelog: release.body.filter(|body| !body.trim().is_empty()).unwrap_or_else(|| format!("Release notes are unavailable. [View release on GitHub](https://github.com/SagerNet/sing-box/releases/tag/{})", release.tag_name)),
            version: release.tag_name,
        })
    }
    .await;
    log_failed_result(runtime.inner(), &app, "Kernel update check", result).await
}

#[tauri::command]
pub async fn check_program_update(
    app: AppHandle,
    storage: State<'_, Storage>,
    runtime: State<'_, RuntimeState>,
) -> Result<ReleaseUpdateDto, AppError> {
    ensure_program_updates_enabled(&app)?;
    let result = async {
        let snapshot = storage.load().map_err(|_| AppError::storage_load())?;
        let release = listed_release(
            PROGRAM_REPOSITORY_API,
            snapshot.settings.pre_release,
            Some(PRODUCT_RELEASE_PREFIX),
        )
        .await?;
        let Some(release) = release else {
            return Ok(ReleaseUpdateDto {
                version: app.package_info().version.to_string(),
                changelog: String::new(),
            });
        };
        if release.tag_name.strip_prefix(PRODUCT_RELEASE_PREFIX)
            == Some(app.package_info().version.to_string().as_str())
        {
            return Ok(ReleaseUpdateDto {
                version: app.package_info().version.to_string(),
                changelog: String::new(),
            });
        }
        let updater = build_program_updater(&app, &release.tag_name)?;
        let update = updater
            .check()
            .await
            .map_err(|error| AppError::detailed("update_check_failed", error.to_string()))?;
        Ok(match update {
            Some(update) => ReleaseUpdateDto {
                changelog: program_changelog(&release, &update.version),
                version: update.version,
            },
            None => ReleaseUpdateDto {
                version: app.package_info().version.to_string(),
                changelog: String::new(),
            },
        })
    }
    .await;
    log_failed_result(runtime.inner(), &app, "Program update check", result).await
}

#[tauri::command]
pub async fn update_kernel(
    app: AppHandle,
    mirror: String,
    expected_version: Option<String>,
    storage: State<'_, Storage>,
    runtime: State<'_, RuntimeState>,
) -> Result<String, AppError> {
    let _operation = runtime.core_operation(&app).await;
    let snapshot = log_failed_result(
        runtime.inner(),
        &app,
        "Kernel update",
        storage.load().map_err(|_| AppError::storage_load()),
    )
    .await?;
    let release = log_failed_result(
        runtime.inner(),
        &app,
        "Kernel update metadata",
        match expected_version.as_deref() {
            Some(version) => {
                release_by_version("https://api.github.com/repos/SagerNet/sing-box", version).await
            }
            None => {
                latest_release(
                    "https://api.github.com/repos/SagerNet/sing-box",
                    snapshot.settings.pre_release,
                )
                .await
            }
        },
    )
    .await?;
    if let Some(expected) = expected_version.as_deref() {
        ensure_update_version(expected, &release.tag_name)?;
    }
    let version = release.tag_name.trim_start_matches('v');
    let architecture = log_failed_result(
        runtime.inner(),
        &app,
        "Kernel update metadata",
        TargetArchitecture::current().map_err(|error| {
            update_phase_error("update_metadata_failed", "selecting the x64 asset", error)
        }),
    )
    .await?;
    let expected = log_failed_result(
        runtime.inner(),
        &app,
        "Kernel update metadata",
        expected_sing_box_asset_name(version, architecture).map_err(|error| {
            update_phase_error(
                "update_metadata_failed",
                "selecting the release asset",
                error,
            )
        }),
    )
    .await?;
    let asset = log_failed_result(
        runtime.inner(),
        &app,
        "Kernel update metadata",
        release
            .assets
            .iter()
            .find(|asset| asset.name == expected)
            .ok_or_else(|| {
                AppError::detailed(
                    "update_asset_missing",
                    format!("Kernel update asset {expected} was not found"),
                )
            }),
    )
    .await?;
    let digest = log_failed_result(
        runtime.inner(),
        &app,
        "Kernel update metadata",
        asset.digest.clone().ok_or_else(|| {
            AppError::detailed(
                "update_digest_missing",
                format!("Kernel update asset {} has no SHA-256 digest", asset.name),
            )
        }),
    )
    .await?;
    let download_url = log_failed_result(
        runtime.inner(),
        &app,
        "Kernel update metadata",
        mirrored_url(&mirror, &asset.browser_download_url),
    )
    .await?;
    let archive = storage
        .paths()
        .core_dir
        .join(format!(".download-{}.zip", Uuid::new_v4()));
    let staging = storage
        .paths()
        .core_dir
        .join(format!(".update-{}", Uuid::new_v4()));
    if let Some(parent) = archive.parent() {
        log_failed_result(
            runtime.inner(),
            &app,
            "Kernel update preparation",
            fs::create_dir_all(parent).map_err(|error| {
                update_phase_error(
                    "update_prepare_failed",
                    "preparing the kernel directory",
                    io_error_detail(&error),
                )
            }),
        )
        .await?;
    }
    log_update_phase(
        &runtime,
        &app,
        "INFO",
        format!("Kernel update started for sing-box {version}"),
    )
    .await;
    let result = async {
        let download = tokio::select! {
            biased;
            _ = runtime.cancelled() => Err(update_cancelled()),
            result = download_file(&app, &download_url, &archive) => result,
        };
        if let Err(error) = download {
            log_update_phase(
                &runtime,
                &app,
                "ERROR",
                format!("Kernel update download failed: {}", error.message),
            )
            .await;
            return Err(error);
        }
        log_update_phase(&runtime, &app, "INFO", "Kernel update download complete").await;

        let staged = match stage_sing_box_archive(
            &archive,
            &asset.name,
            &digest,
            &staging,
            version,
            architecture,
        )
        {
            Ok(staged) => staged,
            Err(error) => {
                let error = update_phase_error("update_stage_failed", "staging the downloaded core", error);
                log_update_phase(&runtime, &app, "ERROR", error.message.clone()).await;
                return Err(error);
            }
        };
        log_update_phase(&runtime, &app, "INFO", "Checking staged sing-box core").await;
        if let Err(error) = check_staged_core(&staging, &storage, &snapshot) {
            log_update_phase(
                &runtime,
                &app,
                "ERROR",
                format!(
                    "Kernel update staged check failed: {}",
                    safe_error_message(&error)
                ),
            )
            .await;
            return Err(error);
        }
        log_update_phase(&runtime, &app, "INFO", "Staged sing-box core passed check").await;

        let was_running = runtime.core().await.is_some();
        if was_running {
            let _ = app.emit("core-stopping", ());
            let stop_result = stop_core_impl(&app, &runtime).await;
            if stop_result.starts_with("Error") {
                log_update_phase(&runtime, &app, "ERROR", stop_result.clone()).await;
                return Err(AppError::detailed("core_stop_failed", stop_result));
            }
            log_update_phase(&runtime, &app, "INFO", "Running sing-box core stopped").await;
        }
        let target = storage.paths().core_dir.join("sing-box.exe");
        let backup = match install_staged_file(&staged, &target) {
            Ok(backup) => backup,
            Err(error) => {
                log_update_phase(&runtime, &app, "ERROR", error.message.clone()).await;
                return Err(error);
            }
        };
        log_update_phase(&runtime, &app, "INFO", "New sing-box core installed").await;
        if !was_running {
            remove_backup(backup);
        } else {
            match start_core_impl(&app, &storage, &runtime, &snapshot).await {
                Ok(()) => {
                    remove_backup(backup);
                    let _ = app.emit("status", true);
                    log_update_phase(&runtime, &app, "INFO", "New sing-box core started").await;
                }
                Err(start_error) => {
                    log_update_phase(
                        &runtime,
                        &app,
                        "ERROR",
                        format!(
                            "New sing-box core failed to start: {}",
                            safe_error_message(&start_error)
                        ),
                    )
                    .await;
                    let restored = match restore_installed_file(backup, &target) {
                        Ok(()) => true,
                        Err(error) => {
                            log_update_phase(
                                &runtime,
                                &app,
                                "ERROR",
                                format!("Kernel rollback failed: {}", error.message),
                            )
                            .await;
                            false
                        }
                    };
                    if restored
                        && start_core_impl(&app, &storage, &runtime, &snapshot)
                            .await
                            .is_ok()
                    {
                        let _ = app.emit("status", true);
                        let _ = app.emit("log", "Update failed; previous core restored");
                        return Err(AppError::detailed(
                            "update_rolled_back",
                            format!(
                                "The new core could not start; the previous core was restored ({})",
                                start_error.message
                            ),
                        ));
                    }
                    let _ = app.emit("status", false);
                    return Err(if restored {
                        AppError::detailed(
                            "update_rollback_start_failed",
                            format!(
                                "The new core failed ({}) and the previous core could not be restarted",
                                start_error.message
                            ),
                        )
                    } else {
                        AppError::detailed(
                            "update_rollback_failed",
                            format!(
                                "The new core failed ({}) and the previous core could not be restored",
                                start_error.message
                            ),
                        )
                    });
                }
            }
        }
        let _ = app.emit("log", "Update Complete");
        Ok::<(), AppError>(())
    }
    .await;
    let _ = fs::remove_file(&archive);
    let _ = fs::remove_dir_all(&staging);
    result.map(|()| "Success".to_owned())
}

#[tauri::command]
pub async fn update_program(
    app: AppHandle,
    mirror: String,
    expected_version: String,
    runtime: State<'_, RuntimeState>,
) -> Result<String, AppError> {
    ensure_program_updates_enabled(&app)?;
    let result = async {
        let tag = format!("{PRODUCT_RELEASE_PREFIX}{}", expected_version.trim_start_matches('v'));
        let updater = build_program_updater(&app, &tag)?;
        let (update, bytes) = tokio::select! {
            biased;
            _ = runtime.cancelled() => return Err(update_cancelled()),
            result = download_program(&app, &runtime, updater, &mirror, &expected_version) => result?,
        };
        if crate::platform::privileges::is_elevated()
            .map_err(|e| AppError::detailed("permission_check_failed", e.to_string()))?
        {
            crate::handoff::begin(app.clone(), crate::handoff::Action::Update {
                version: update.version,
                signature: update.signature,
                bytes: Arc::new(bytes),
            }).await.map_err(|e| AppError::detailed("handoff_failed", e))?;
        } else {
            install_program(&app, &runtime, update, bytes).await?;
        }
        Ok("Success".to_owned())
    }
    .await;
    log_failed_result(runtime.inner(), &app, "Program update", result).await
}

fn update_cancelled() -> AppError {
    AppError::new(
        "update_cancelled",
        "Update cancelled because Sing Man is exiting",
    )
}

async fn download_program(
    app: &AppHandle,
    runtime: &RuntimeState,
    updater: Updater,
    mirror: &str,
    expected_version: &str,
) -> Result<(tauri_plugin_updater::Update, Vec<u8>), AppError> {
    let _operation = runtime.core_operation(app).await;
    let mut update = updater
        .check()
        .await
        .map_err(|error| AppError::detailed("update_check_failed", error.to_string()))?
        .ok_or_else(|| AppError::new("update_not_available", "No program update is available"))?;
    ensure_update_version(expected_version, &update.version)?;
    update.timeout = Some(Duration::from_secs(30 * 60));
    if !mirror.trim().is_empty() {
        let download_url = mirrored_url(mirror, update.download_url.as_str())?;
        update.download_url = Url::parse(&download_url)
            .map_err(|error| AppError::detailed("update_download_failed", error.to_string()))?;
    }
    log_update_phase(runtime, app, "INFO", "Downloading Sing Man update").await;
    let mut downloaded = 0_u64;
    let mut last_progress = None;
    let (size_tx, mut size_rx) = tokio::sync::mpsc::channel(1);
    let download = update.download(
        |chunk, total| {
            downloaded = downloaded.saturating_add(chunk as u64);
            if downloaded > MAX_UPDATE_BYTES || total.is_some_and(|size| size > MAX_UPDATE_BYTES) {
                let _ = size_tx.try_send(());
            }
            let progress = total
                .and_then(|total| downloaded.checked_mul(100)?.checked_div(total))
                .unwrap_or(0)
                .min(100) as u32;
            if last_progress != Some(progress) {
                last_progress = Some(progress);
                let _ = app.emit("download-progress", progress);
            }
        },
        || {
            let _ = app.emit("download-progress", 100_u32);
        },
    );
    let bytes = tokio::select! {
        biased;
        Some(()) = size_rx.recv() => return Err(AppError::new("update_download_failed", "Update package exceeds 512 MiB")),
        result = download => result.map_err(|error| AppError::detailed("update_download_failed", error.to_string()))?,
    };
    if bytes.len() > MAX_UPDATE_BYTES as usize {
        return Err(AppError::new(
            "update_download_failed",
            "Update package exceeds 512 MiB",
        ));
    }
    Ok((update, bytes))
}

async fn install_program(
    app: &AppHandle,
    runtime: &RuntimeState,
    update: tauri_plugin_updater::Update,
    bytes: Vec<u8>,
) -> Result<(), AppError> {
    if runtime.is_exiting() {
        return Err(update_cancelled());
    }
    // Once shutdown starts, finish restoring the proxy even if Quit arrives.
    prepare_handoff(app, runtime)
        .await
        .map_err(|e| AppError::detailed("update_cleanup_failed", e))?;
    if runtime.is_exiting() {
        return Err(update_cancelled());
    }
    log_update_phase(runtime, app, "INFO", "Installing Sing Man update").await;
    crate::window_placement::save(app);
    tauri::async_runtime::spawn_blocking(move || update.install(bytes))
        .await
        .map_err(|e| AppError::detailed("update_install_failed", e.to_string()))?
        .map_err(|e| AppError::detailed("update_install_failed", e.to_string()))
}

fn restore_installed_file(backup: Option<PathBuf>, target: &Path) -> Result<(), AppError> {
    let backup = backup.ok_or_else(AppError::update_failed)?;
    let displaced = target.with_extension(format!("rollback-{}", Uuid::new_v4()));
    let had_target = replace_file_with_backup(&backup, target, &displaced).map_err(|error| {
        update_phase_error(
            "update_rollback_failed",
            "restoring the previous core",
            io_error_detail(&error),
        )
    })?;
    if had_target {
        let _ = fs::remove_file(displaced);
    }
    Ok(())
}

async fn start_core_impl(
    app: &AppHandle,
    storage: &Storage,
    runtime: &RuntimeState,
    snapshot: &DataSnapshot,
) -> Result<(), AppError> {
    let profile = active_profile_path(snapshot, storage.paths())?;
    let config = build_runtime_config(&profile, snapshot)?;
    start_core_with_config(app, storage, runtime, snapshot, config).await
}

async fn start_core_with_config(
    app: &AppHandle,
    storage: &Storage,
    runtime: &RuntimeState,
    snapshot: &DataSnapshot,
    mut config: Value,
) -> Result<(), AppError> {
    if runtime.is_exiting() {
        return Err(AppError::new("app_exiting", "Sing Man is exiting"));
    }
    if runtime.core().await.is_none() {
        runtime.restore_proxy_if_owned(app).await.map_err(|error| {
            AppError::detailed(
                "proxy_recovery_failed",
                format!("System proxy recovery failed: {error}"),
            )
        })?;
    }
    if app
        .state::<crate::handoff::HandoffState>()
        .busy
        .load(std::sync::atomic::Ordering::Acquire)
    {
        return Err(AppError::new(
            "handoff_in_progress",
            "Privilege change is in progress",
        ));
    }
    let config_path = storage.paths().core_dir.join("config.json");
    ensure_native_core_version(&local_version(&storage.paths().core_dir))?;
    if config_needs_admin(&config)
        && !crate::platform::privileges::is_elevated()
            .map_err(|e| AppError::detailed("permission_check_failed", e.to_string()))?
    {
        *app.state::<crate::handoff::HandoffState>()
            .pending_mode
            .lock()
            .map_err(|_| AppError::operation_failed())? =
            Some((snapshot.state.tun_mode, snapshot.state.sys_proxy));
        runtime.set_permission_pending(app, true);
        return Err(AppError::new(
            "permission_required",
            "Administrator authorization is required",
        ));
    }
    runtime.set_permission_pending(app, false);
    let PreparedApi {
        address: api_address,
        secret,
        dashboard,
    } = crate::native_api::prepare(&mut config)
        .map_err(|detail| AppError::detailed("native_api_invalid", detail))?;
    let bytes = serde_json::to_vec_pretty(&config).map_err(|_| AppError::operation_failed())?;
    write_atomic(&config_path, &bytes).map_err(|_| AppError::operation_failed())?;
    run_core_check(&storage.paths().core_dir, &config_path)?;

    let proxy_restore = if config_enables_system_proxy(&config) {
        Some(read_system_proxy().map_err(|_| {
            AppError::new("proxy_state_failed", "System proxy state could not be read")
        })?)
    } else {
        None
    };
    let dashboard_log_offset = (config["log"]["output"] == "box.log")
        .then(|| fs::metadata(&runtime.paths().kernel_log).map_or(0, |file| file.len()));
    let mut process = CoreProcess::start(&storage.paths().core_dir)
        .await
        .map_err(|error| {
            AppError::detailed(
                "core_start_failed",
                format!("Failed to start sing-box: {}", io_error_detail(&error)),
            )
        })?;
    let mut output = process
        .take_output()
        .ok_or_else(|| AppError::new("core_start_failed", "Failed to capture sing-box output"))?;
    if let Dashboard::Invalid(reason) = &dashboard {
        let _ = runtime
            .append_app_log(app, "WARN", &format!("Dashboard unavailable: {reason}"))
            .await;
    }
    process.dashboard = dashboard;
    process.dashboard_log_offset = dashboard_log_offset;
    process.inbound_override = snapshot.settings.inbound_override;
    let mut last_output = None;
    let readiness = {
        let ready = process.wait_ready(api_address, secret.as_deref(), Duration::from_secs(30));
        tokio::pin!(ready);
        let mut output_open = true;
        loop {
            tokio::select! {
                result = &mut ready => break result,
                line = output.recv(), if output_open => match line {
                    Some(line) => last_output = Some(line),
                    None => output_open = false,
                }
            }
        }
    };
    if let Err(error) = readiness {
        let stop_result = process.stop().await;
        while let Ok(line) = output.try_recv() {
            last_output = Some(line);
        }
        if let Some(previous) = &proxy_restore {
            let _ = restore_system_proxy(previous);
        }
        let mut detail = format!("Core startup failed: {error}; cleanup: {stop_result:?}");
        if let Some(line) = last_output {
            detail.push('\n');
            detail.push_str(&line);
        }
        let _ = runtime.append_app_log(app, "ERROR", &detail).await;
        let _ = app.emit("log", format!("Error: {detail}"));
        return Err(AppError::detailed("core_start_failed", detail));
    }
    if let Some(proxy_restore) = proxy_restore {
        let proxy_owned = match read_system_proxy() {
            Ok(proxy_owned) => proxy_owned,
            Err(_) => {
                let _ = process.stop().await;
                let _ = restore_system_proxy(&proxy_restore);
                return Err(AppError::new(
                    "proxy_state_failed",
                    "System proxy state could not be read",
                ));
            }
        };
        if runtime
            .remember_proxy_state(proxy_restore.clone(), proxy_owned)
            .await
            .is_err()
        {
            let _ = process.stop().await;
            let _ = restore_system_proxy(&proxy_restore);
            return Err(AppError::new(
                "proxy_state_failed",
                "System proxy state could not be saved",
            ));
        }
    }
    let process = Arc::new(Mutex::new(process));
    runtime.set_core(process.clone()).await;
    runtime.set_service_failure(app, None).await;
    runtime.spawn_core_monitor(app, process);
    let _ = runtime
        .append_app_log(app, "INFO", "Core started successfully")
        .await;
    Ok(())
}

async fn stop_core_impl(app: &AppHandle, runtime: &RuntimeState) -> String {
    runtime.request_stop(true);
    let core = runtime.core().await;
    let result = if let Some(core) = core {
        match core.lock().await.stop().await {
            Ok(_) => {
                runtime.clear_core_if(&core).await;
                "Stopped".to_owned()
            }
            Err(error) => format!(
                "Error: Failed to stop sing-box: {}",
                io_error_detail(&error)
            ),
        }
    } else {
        "Already stopped".to_owned()
    };
    let result = if matches!(result.as_str(), "Stopped" | "Already stopped")
        && runtime.restore_proxy_if_owned(app).await.is_err()
    {
        "Error: Failed to restore system proxy".to_owned()
    } else {
        result
    };
    runtime.request_stop(false);
    let _ = app.emit("status", runtime.core().await.is_some());
    result
}

pub async fn prepare_handoff(app: &AppHandle, runtime: &RuntimeState) -> Result<(), String> {
    let _operation = runtime.core_operation(app).await;
    let result = stop_core_impl(app, runtime).await;
    if result.starts_with("Error") {
        return Err(result);
    }
    Ok(())
}

pub async fn shutdown_runtime(app: &AppHandle, runtime: &RuntimeState) {
    let _operation = runtime.core_operation(app).await;
    let _ = stop_core_impl(app, runtime).await;
    let _ = runtime
        .append_app_log(app, "INFO", "Application shutdown")
        .await;
}

pub async fn startup_runtime(app: AppHandle, runtime: RuntimeState) {
    let storage = app.state::<Storage>();
    let Ok(snapshot) = startup_snapshot(&app, &runtime, &storage).await else {
        let _ = app.emit("status", false);
        refresh_tray(&app, false, false, false);
        return;
    };
    if snapshot.settings.auto_connect_state == "off"
        || !storage.paths().core_dir.join("sing-box.exe").is_file()
        || active_profile_path(&snapshot, storage.paths()).is_err()
    {
        let _ = app.emit("status", false);
        refresh_tray(
            &app,
            false,
            snapshot.state.tun_mode,
            snapshot.state.sys_proxy,
        );
        return;
    }

    let report = if snapshot.settings.auto_connect_state == "smart" {
        {
            let _operation = runtime.operation().await;
            if runtime.is_exiting() || runtime.core().await.is_some() {
                return;
            }
            runtime
                .set_startup_status(&app, Some(StartupStatus::Detecting))
                .await;
        }
        let _ = runtime
            .append_app_log(
                &app,
                "INFO",
                "Smart connect: checking direct network access",
            )
            .await;
        Some(tokio::select! {
            biased;
            _ = runtime.cancelled() => return,
            report = smart_connect() => report,
        })
    } else {
        None
    };

    let operation = runtime.operation().await;
    if runtime.is_exiting() {
        return;
    }
    if report.is_some() && runtime.startup_status().await != Some(StartupStatus::Detecting) {
        let _ = runtime
            .append_app_log(
                &app,
                "INFO",
                "Smart connect: superseded by a service operation",
            )
            .await;
        return;
    }
    if runtime.core().await.is_some() {
        runtime.set_startup_status(&app, None).await;
        return;
    }
    let snapshot = match startup_snapshot(&app, &runtime, &storage).await {
        Ok(snapshot) => snapshot,
        Err(_) => {
            runtime.set_startup_status(&app, None).await;
            let _ = app.emit("status", false);
            refresh_tray(&app, false, false, false);
            return;
        }
    };
    if snapshot.settings.auto_connect_state == "off"
        || !storage.paths().core_dir.join("sing-box.exe").is_file()
        || active_profile_path(&snapshot, storage.paths()).is_err()
    {
        runtime.set_startup_status(&app, None).await;
        let _ = app.emit("status", false);
        refresh_tray(
            &app,
            false,
            snapshot.state.tun_mode,
            snapshot.state.sys_proxy,
        );
        return;
    }

    if let Some(report) = report {
        let (level, decision, status) = match report.decision {
            Decision::Standby => ("INFO", "standby", Some(StartupStatus::Standby)),
            Decision::Start => ("INFO", "starting sing-box", None),
            Decision::TimedOut => (
                "WARN",
                "network check timed out",
                Some(StartupStatus::NetTimeout),
            ),
            Decision::Unverified => (
                "WARN",
                "could not verify the network",
                Some(StartupStatus::NetworkUnverified),
            ),
        };
        if snapshot.settings.auto_connect_state == "smart" {
            let _ = runtime
                .append_app_log(
                    &app,
                    level,
                    &format!("Smart connect: {decision}. {}", report.detail),
                )
                .await;
            if status.is_some() {
                runtime.set_startup_status(&app, status).await;
                let _ = app.emit("status", false);
                refresh_tray(
                    &app,
                    false,
                    snapshot.state.tun_mode,
                    snapshot.state.sys_proxy,
                );
                return;
            }
        } else {
            let _ = runtime
                .append_app_log(
                    &app,
                    "INFO",
                    "Smart connect: superseded by the Always setting",
                )
                .await;
        }
    }

    let _operation = runtime.begin_core_operation(&app, operation).await;
    let _ = app.emit("core-starting", ());
    if let Err(error) = start_core_impl(&app, &storage, &runtime, &snapshot).await {
        if !runtime.permission_pending() {
            log_command_failure(&runtime, &app, "Auto-start", &error).await;
            runtime
                .set_service_failure(&app, Some(crate::runtime::ServiceFailure::StartupFailed))
                .await;
        }
        let _ = app.emit("status", false);
        refresh_tray(
            &app,
            false,
            snapshot.state.tun_mode,
            snapshot.state.sys_proxy,
        );
    } else {
        let _ = app.emit("status", true);
        let _ = app.emit(
            "state-sync",
            json!({"tunMode": snapshot.state.tun_mode, "sysProxy": snapshot.state.sys_proxy}),
        );
        refresh_tray(
            &app,
            true,
            snapshot.state.tun_mode,
            snapshot.state.sys_proxy,
        );
    }
}

async fn startup_snapshot(
    app: &AppHandle,
    runtime: &RuntimeState,
    storage: &Storage,
) -> Result<DataSnapshot, AppError> {
    log_failed_result(
        runtime,
        app,
        "Read auto-connect settings",
        storage.load().map_err(|_| AppError::storage_load()),
    )
    .await
}

fn active_profile_path(snapshot: &DataSnapshot, paths: &AppPaths) -> Result<PathBuf, AppError> {
    if snapshot.state.active_id.is_empty()
        || !snapshot
            .profiles
            .iter()
            .any(|profile| profile.id == snapshot.state.active_id)
    {
        return Err(AppError::new(
            "config_missing",
            "No active configuration selected",
        ));
    }
    let path = paths
        .profile_file(&snapshot.state.active_id)
        .map_err(|_| AppError::new("config_missing", "Profile file is invalid"))?;
    if path.is_file() {
        Ok(path)
    } else {
        Err(AppError::new("config_missing", "Profile file is missing"))
    }
}

fn staged_profile_path(
    snapshot: &DataSnapshot,
    paths: &AppPaths,
) -> Result<Option<PathBuf>, AppError> {
    if snapshot.state.active_id.is_empty() {
        return Ok(None);
    }
    active_profile_path(snapshot, paths).map(Some)
}

fn build_runtime_config(profile_path: &Path, snapshot: &DataSnapshot) -> Result<Value, AppError> {
    let bytes = fs::read(profile_path).map_err(|_| AppError::operation_failed())?;
    let mut config: Value = serde_json::from_slice(&bytes)
        .map_err(|_| AppError::invalid_input("Profile JSON is invalid"))?;
    if snapshot
        .profiles
        .iter()
        .find(|profile| profile.id == snapshot.state.active_id)
        .is_some_and(unrestricted_ports)
        && !crate::port_scope::remove_limits(&mut config)
    {
        return Err(AppError::new("port_override_unsupported", "This profile no longer supports the unrestricted ports override. Turn it off in Config override."));
    }
    let object = config
        .as_object_mut()
        .ok_or_else(|| AppError::invalid_input("Profile JSON must be an object"))?;
    if snapshot.settings.inbound_override {
        let mut inbounds = Vec::new();
        if snapshot.state.tun_mode {
            let mut tun: Value = serde_json::from_str(&snapshot.tun_config)
                .map_err(|_| AppError::invalid_override_json())?;
            if let Some(addresses) = tun.get_mut("address").and_then(Value::as_array_mut) {
                addresses.retain(|address| {
                    address.as_str() != Some("fdfe:dcba:9876::1/126")
                        || snapshot.settings.ipv6_enabled
                });
                if snapshot.settings.ipv6_enabled
                    && !addresses
                        .iter()
                        .any(|address| address.as_str() == Some("fdfe:dcba:9876::1/126"))
                {
                    addresses.push(Value::String("fdfe:dcba:9876::1/126".to_owned()));
                }
            }
            inbounds.push(tun);
        }
        if snapshot.state.sys_proxy || !snapshot.state.tun_mode {
            inbounds.push(
                serde_json::from_str(&snapshot.mixed_config)
                    .map_err(|_| AppError::invalid_override_json())?,
            );
        }
        object.insert("inbounds".to_owned(), Value::Array(inbounds));
    }
    if snapshot.settings.log_level.is_empty() && !snapshot.settings.log_to_file {
        return Ok(config);
    }
    let mut log = object
        .remove("log")
        .and_then(|value| value.as_object().cloned())
        .unwrap_or_default();
    if !snapshot.settings.log_level.is_empty() {
        log.insert(
            "level".to_owned(),
            Value::String(snapshot.settings.log_level.clone()),
        );
    }
    log.insert("timestamp".to_owned(), Value::Bool(true));
    if snapshot.settings.log_to_file {
        log.insert("output".to_owned(), Value::String("box.log".to_owned()));
    }
    object.insert("log".to_owned(), Value::Object(log));
    Ok(config)
}

fn check_runtime_candidate(core_dir: &Path, config: &Value) -> Result<(), AppError> {
    let path = core_dir.join(format!("candidate-{}.json", Uuid::new_v4()));
    let bytes = serde_json::to_vec(config).map_err(|_| AppError::operation_failed())?;
    write_atomic(&path, &bytes).map_err(|_| AppError::operation_failed())?;
    let result = run_core_check(core_dir, &path);
    let _ = fs::remove_file(path);
    result
}

fn check_staged_core(
    staging_dir: &Path,
    storage: &Storage,
    snapshot: &DataSnapshot,
) -> Result<(), AppError> {
    run_core_version_check(staging_dir)?;
    let Some(profile) = staged_profile_path(snapshot, storage.paths())? else {
        return Ok(());
    };
    let config = build_runtime_config(&profile, snapshot)?;
    let bytes = serde_json::to_vec_pretty(&config).map_err(|_| AppError::operation_failed())?;
    let config_path = staging_dir.join("config.check.json");
    fs::write(&config_path, bytes).map_err(|error| {
        update_phase_error(
            "update_check_failed",
            "writing the staged check configuration",
            io_error_detail(&error),
        )
    })?;
    let result = run_core_check(staging_dir, &config_path);
    let _ = fs::remove_file(config_path);
    result.map_err(|error| {
        if error.code == "config_invalid" {
            AppError::detailed(
                "update_check_failed",
                format!(
                    "Kernel update configuration check failed: {}",
                    error.message
                ),
            )
        } else {
            error
        }
    })
}

fn run_core_check(core_dir: &Path, config: &Path) -> Result<(), AppError> {
    let executable = core_dir.join("sing-box.exe");
    if !executable.is_file() {
        return Err(AppError::new("kernel_missing", "sing-box is not installed"));
    }
    let mut command = Command::new(executable);
    configure_hidden_command(&mut command);
    let output = command
        .current_dir(core_dir)
        .args(["check", "-c"])
        .arg(config)
        .output()
        .map_err(|_| AppError::operation_failed())?;
    if output.status.success() {
        Ok(())
    } else {
        let detail = String::from_utf8_lossy(&output.stderr).trim().to_owned();
        let message = if detail.is_empty() {
            "sing-box rejected the configuration".to_owned()
        } else {
            format!("sing-box rejected the configuration: {detail}")
        };
        Err(AppError::detailed("config_invalid", message))
    }
}

fn run_core_version_check(core_dir: &Path) -> Result<(), AppError> {
    let executable = core_dir.join("sing-box.exe");
    if !executable.is_file() {
        return Err(AppError::new("kernel_missing", "sing-box is not installed"));
    }
    let output = core_version_output(core_dir).map_err(|error| {
        update_phase_error(
            "update_check_failed",
            "staged executable check",
            io_error_detail(&error),
        )
    })?;
    if output.status.success() {
        return ensure_native_core_version(&version_from_output(&String::from_utf8_lossy(
            &output.stdout,
        )));
    }
    let detail = String::from_utf8_lossy(&output.stderr).trim().to_owned();
    Err(update_phase_error(
        "update_check_failed",
        "staged executable check",
        if detail.is_empty() {
            "sing-box version command returned a failure status"
        } else {
            &detail
        },
    ))
}

fn local_version(core_dir: &Path) -> String {
    let executable = core_dir.join("sing-box.exe");
    if !executable.is_file() {
        return "Not Installed".to_owned();
    }
    let Ok(output) = core_version_output(core_dir) else {
        return "Unknown".to_owned();
    };
    version_from_output(&String::from_utf8_lossy(&output.stdout))
}

fn ensure_native_core_version(version: &str) -> Result<(), AppError> {
    let mut parts = version.trim_start_matches('v').split('.');
    let numbers = parts
        .next()
        .and_then(|p| p.parse::<u64>().ok())
        .zip(parts.next().and_then(|p| p.parse::<u64>().ok()));
    if numbers.is_some_and(|v| v >= (1, 14)) {
        return Ok(());
    }
    Err(AppError::new(
        "kernel_upgrade_required",
        "Sing Man requires sing-box 1.14 or newer. Update the core before starting.",
    ))
}

fn version_from_output(text: &str) -> String {
    let Some(version) = text
        .split_whitespace()
        .collect::<Vec<_>>()
        .windows(2)
        .find_map(|parts| (parts[0].eq_ignore_ascii_case("version")).then_some(parts[1]))
    else {
        return "Unknown".to_owned();
    };
    version.to_owned()
}

fn core_version_output(core_dir: &Path) -> io::Result<std::process::Output> {
    let mut command = Command::new(core_dir.join("sing-box.exe"));
    configure_hidden_command(&mut command);
    command.current_dir(core_dir).args(["version"]).output()
}

fn program_update_endpoint(tag: &str) -> Result<Url, AppError> {
    if tag
        .strip_prefix(PRODUCT_RELEASE_PREFIX)
        .and_then(|version| semver::Version::parse(version).ok())
        .is_none()
    {
        return Err(AppError::new(
            "update_check_failed",
            "Desktop release tag is invalid",
        ));
    }
    Url::parse(&format!(
        "{PROGRAM_REPOSITORY}/releases/download/{tag}/latest.json"
    ))
    .map_err(|error| AppError::detailed("update_check_failed", error.to_string()))
}

fn build_program_updater(app: &AppHandle, tag: &str) -> Result<Updater, AppError> {
    let endpoint = program_update_endpoint(tag)?;
    program_updater_builder(app)
        .endpoints(vec![endpoint])
        .and_then(|builder| builder.build())
        .map_err(|error| AppError::detailed("update_check_failed", error.to_string()))
}

fn program_updater_builder(app: &AppHandle) -> tauri_plugin_updater::UpdaterBuilder {
    let cleanup_app = app.clone();
    let cleanup_runtime = app.state::<RuntimeState>().inner().clone();
    app.updater_builder()
        .target("windows-x86_64-nsis")
        .timeout(Duration::from_secs(20))
        .configure_client(|client| {
            client
                .connect_timeout(Duration::from_secs(8))
                .read_timeout(Duration::from_secs(30))
        })
        .on_before_exit(move || {
            let app = cleanup_app.clone();
            let runtime = cleanup_runtime.clone();
            let _ = std::thread::spawn(move || {
                tauri::async_runtime::block_on(shutdown_runtime(&app, &runtime));
            })
            .join();
            cleanup_app.cleanup_before_exit();
        })
}

async fn release_response(url: &str) -> Result<reqwest::Response, AppError> {
    let response = http_client()?
        .get(url)
        .timeout(Duration::from_secs(20))
        .send()
        .await
        .map_err(|error| {
            AppError::detailed("network_error", format!("Release request failed: {error}"))
        })?;
    if !response.status().is_success() {
        return Err(AppError::detailed(
            "network_error",
            format!(
                "The release service returned HTTP {}",
                response.status().as_u16()
            ),
        ));
    }
    Ok(response)
}

async fn release_by_version(repo: &str, version: &str) -> Result<ReleaseInfo, AppError> {
    let version = semver::Version::parse(version.trim_start_matches('v'))
        .map_err(|_| AppError::new("update_check_failed", "Core release version is invalid"))?;
    let tag = format!("v{version}");
    release_response(&format!("{repo}/releases/tags/{tag}"))
        .await?
        .json()
        .await
        .map_err(|error| {
            AppError::detailed("network_error", format!("Release data is invalid: {error}"))
        })
}

async fn latest_release(repo: &str, pre_release: bool) -> Result<ReleaseInfo, AppError> {
    if !pre_release {
        let release = release_response(&format!("{repo}/releases/latest"))
            .await?
            .json()
            .await
            .map_err(|error| {
                AppError::detailed("network_error", format!("Release data is invalid: {error}"))
            })?;
        return select_release(vec![release], false);
    }
    listed_release(repo, true, None)
        .await?
        .ok_or_else(|| AppError::new("update_check_failed", "No valid release found"))
}

async fn listed_release(
    repo: &str,
    include_pre_release: bool,
    desktop_prefix: Option<&str>,
) -> Result<Option<ReleaseInfo>, AppError> {
    // GitHub release order is not semantic version order (e.g. maintenance releases).
    tokio::time::timeout(Duration::from_secs(30), async {
        let mut candidates = Vec::new();
        for page in 1..=30 {
            let releases: Vec<ReleaseInfo> =
                release_response(&format!("{repo}/releases?per_page=100&page={page}"))
                    .await?
                    .json()
                    .await
                    .map_err(|error| {
                        AppError::detailed(
                            "network_error",
                            format!("Release data is invalid: {error}"),
                        )
                    })?;
            let last_page = releases.len() < 100;
            candidates.extend(releases);
            if last_page {
                return Ok(highest_release(
                    candidates,
                    include_pre_release,
                    desktop_prefix,
                ));
            }
        }
        Err(AppError::new(
            "update_check_failed",
            "Release lookup exceeded page limit",
        ))
    })
    .await
    .map_err(|_| AppError::new("network_error", "Release lookup timed out"))?
}

fn select_release(
    releases: Vec<ReleaseInfo>,
    include_pre_release: bool,
) -> Result<ReleaseInfo, AppError> {
    highest_release(releases, include_pre_release, None)
        .ok_or_else(|| AppError::new("update_check_failed", "No valid release found"))
}

fn highest_release(
    releases: Vec<ReleaseInfo>,
    include_pre_release: bool,
    desktop_prefix: Option<&str>,
) -> Option<ReleaseInfo> {
    releases
        .into_iter()
        .filter(|release| !release.draft && (include_pre_release || !release.prerelease))
        .filter_map(|release| {
            let version = match desktop_prefix {
                Some(prefix) if release_has_updater_metadata(&release) => {
                    release.tag_name.strip_prefix(prefix)?
                }
                Some(_) => return None,
                None => release.tag_name.trim_start_matches('v'),
            };
            let version = semver::Version::parse(version).ok()?;
            (include_pre_release || version.pre.is_empty()).then_some((version, release))
        })
        .max_by(|(left, _), (right, _)| left.cmp_precedence(right))
        .map(|(_, release)| release)
}

fn ensure_update_version(expected: &str, actual: &str) -> Result<(), AppError> {
    if expected.trim_start_matches('v') != actual.trim_start_matches('v') {
        return Err(AppError::new(
            "update_version_changed",
            "The available release changed. Check for updates and confirm again.",
        ));
    }
    Ok(())
}

fn program_changelog(release: &ReleaseInfo, version: &str) -> String {
    if release.tag_name.strip_prefix(PRODUCT_RELEASE_PREFIX) == Some(version) {
        if let Some(body) = release
            .body
            .as_deref()
            .filter(|body| !body.trim().is_empty())
        {
            return body.to_owned();
        }
    }
    format!("Release notes are unavailable. [View release on GitHub]({PROGRAM_REPOSITORY}/releases/tag/{PRODUCT_RELEASE_PREFIX}{version})")
}

fn release_has_updater_metadata(release: &ReleaseInfo) -> bool {
    release
        .assets
        .iter()
        .any(|asset| asset.name == "latest.json")
}

fn http_client() -> Result<Client, AppError> {
    Client::builder()
        .connect_timeout(Duration::from_secs(8))
        .read_timeout(Duration::from_secs(30))
        .user_agent(HTTP_USER_AGENT)
        .build()
        .map_err(|_| AppError::operation_failed())
}

async fn download_bytes(url: &str, limit: usize) -> Result<Vec<u8>, AppError> {
    validate_http_url(url)?;
    let response = http_client()?
        .get(url)
        .timeout(Duration::from_secs(120))
        .send()
        .await
        .map_err(|_| AppError::new("network_error", "Download failed"))?;
    if !response.status().is_success() {
        return Err(AppError::detailed(
            "network_error",
            format!("Download failed (HTTP {})", response.status().as_u16()),
        ));
    }
    let mut body = Vec::new();
    let mut stream = response.bytes_stream();
    while let Some(chunk) = futures_util::StreamExt::next(&mut stream).await {
        let chunk = chunk.map_err(|_| AppError::new("network_error", "Download failed"))?;
        if body.len().saturating_add(chunk.len()) > limit {
            return Err(AppError::new(
                "download_too_large",
                "Downloaded data is too large",
            ));
        }
        body.extend_from_slice(&chunk);
    }
    Ok(body)
}

async fn download_file(app: &AppHandle, url: &str, target: &Path) -> Result<(), AppError> {
    validate_http_url(url)?;
    let response = http_client()?
        .get(url)
        .timeout(Duration::from_secs(30 * 60))
        .send()
        .await
        .map_err(|_| AppError::new("network_error", "Download failed"))?;
    if !response.status().is_success() {
        return Err(AppError::detailed(
            "network_error",
            format!("Download failed (HTTP {})", response.status().as_u16()),
        ));
    }
    if response
        .content_length()
        .is_some_and(|size| size > MAX_UPDATE_BYTES)
    {
        return Err(AppError::new(
            "download_too_large",
            "Downloaded data is too large",
        ));
    }
    let total = response.content_length().unwrap_or(0);
    let mut current = 0_u64;
    let mut last_progress = None;
    let temp = target.with_extension(format!("part-{}", Uuid::new_v4()));
    let result = async {
        let mut file = tokio::fs::File::create(&temp)
            .await
            .map_err(|_| AppError::operation_failed())?;
        let mut stream = response.bytes_stream();
        while let Some(chunk) = futures_util::StreamExt::next(&mut stream).await {
            let chunk = chunk.map_err(|_| AppError::new("network_error", "Download failed"))?;
            current = current.saturating_add(chunk.len() as u64);
            if current > MAX_UPDATE_BYTES {
                return Err(AppError::new(
                    "download_too_large",
                    "Downloaded data is too large",
                ));
            }
            file.write_all(&chunk)
                .await
                .map_err(|_| AppError::operation_failed())?;
            let progress = current
                .saturating_mul(100)
                .checked_div(total)
                .unwrap_or(0)
                .min(100) as u32;
            if last_progress != Some(progress) {
                last_progress = Some(progress);
                let _ = app.emit("download-progress", progress);
            }
        }
        file.flush()
            .await
            .map_err(|_| AppError::operation_failed())?;
        drop(file);
        tokio::fs::rename(&temp, target)
            .await
            .map_err(|_| AppError::operation_failed())
    }
    .await;
    if result.is_err() {
        let _ = tokio::fs::remove_file(&temp).await;
    }
    result
}

fn mirrored_url(mirror: &str, url: &str) -> Result<String, AppError> {
    if mirror.trim().is_empty() {
        return Ok(url.to_owned());
    }
    validate_http_url(mirror)?;
    Ok(format!("{}/{}", mirror.trim_end_matches('/'), url))
}

fn validate_profile_fields(name: &str, url: &str) -> Result<(), AppError> {
    if name.trim().is_empty() || name.chars().count() > 128 {
        return Err(AppError::invalid_input("Profile name is invalid"));
    }
    validate_http_url(url)
}

fn validate_http_url(url: &str) -> Result<(), AppError> {
    let parsed = reqwest::Url::parse(url).map_err(|_| AppError::invalid_input("URL is invalid"))?;
    if !matches!(parsed.scheme(), "http" | "https") || parsed.host_str().is_none() {
        return Err(AppError::invalid_input(
            "Only HTTP and HTTPS URLs are supported",
        ));
    }
    Ok(())
}

fn validate_profile_json(content: &[u8]) -> Result<(), AppError> {
    let value: Value = serde_json::from_slice(content)
        .map_err(|_| AppError::invalid_input("Profile JSON is invalid"))?;
    if !value.is_object() {
        return Err(AppError::invalid_input("Profile JSON must be an object"));
    }
    Ok(())
}

fn write_atomic(path: &Path, content: &[u8]) -> io::Result<()> {
    if let Some(parent) = path.parent() {
        fs::create_dir_all(parent)?;
    }
    let temp = path.with_extension(format!("tmp-{}", Uuid::new_v4()));
    fs::write(&temp, content)?;
    if let Err(error) = fs::rename(&temp, path) {
        let _ = fs::remove_file(&temp);
        return Err(error);
    }
    Ok(())
}

fn install_staged_file(staged: &Path, target: &Path) -> Result<Option<PathBuf>, AppError> {
    let backup = target.with_extension(format!("bak-{}", Uuid::new_v4()));
    let had_target = replace_file_with_backup(staged, target, &backup).map_err(|error| {
        let detail = io_error_detail(&error);
        if matches!(
            error.raw_os_error(),
            Some(code) if matches!(code, 5 | 32 | 33)
        ) || error.kind() == io::ErrorKind::PermissionDenied
        {
            AppError::detailed(
                "update_permission_denied",
                format!("The sing-box executable is in use: {detail}"),
            )
        } else {
            update_phase_error("update_replace_failed", "replacing the core", detail)
        }
    })?;
    Ok(had_target.then_some(backup))
}

fn remove_backup(backup: Option<PathBuf>) {
    if let Some(path) = backup {
        let _ = fs::remove_file(path);
    }
}

fn current_time_string() -> String {
    crate::runtime::local_time_string(false)
}

fn limit_log_lines(content: &str, max_lines: usize) -> String {
    let mut starts = vec![0];
    starts.extend(
        content
            .char_indices()
            .filter_map(|(index, character)| (character == '\n').then_some(index + 1)),
    );
    let line_count = starts.len() - usize::from(content.ends_with('\n'));
    if line_count > max_lines {
        return content[starts[line_count - max_lines]..].to_owned();
    }
    content.to_owned()
}

#[cfg(test)]
mod tests {
    #[tokio::test]
    #[ignore = "requires WINBOX_TEST_CORE; the core listens on loopback without a system proxy"]
    async fn real_core_profile_deletion_protects_only_the_live_selection() {
        use super::*;

        let root = temp_dir();
        let paths = AppPaths::from_data_dir(&root);
        let storage = Storage::new(paths.clone());
        storage
            .update(|snapshot| {
                snapshot.state.active_id = "active".into();
                snapshot.profiles = ["active", "backup", "spare"]
                    .into_iter()
                    .map(|id| Profile {
                        id: id.into(),
                        name: id.into(),
                        ..Default::default()
                    })
                    .collect();
                Ok::<_, AppError>(())
            })
            .unwrap();
        fs::create_dir_all(&paths.profiles_dir).unwrap();
        for id in ["active", "backup", "spare"] {
            fs::write(paths.profile_file(id).unwrap(), b"{}").unwrap();
        }
        fs::create_dir_all(&paths.core_dir).unwrap();
        fs::copy(
            std::env::var_os("WINBOX_TEST_CORE").unwrap(),
            paths.core_dir.join("sing-box.exe"),
        )
        .unwrap();
        let socket = std::net::TcpListener::bind("127.0.0.1:0").unwrap();
        let address = socket.local_addr().unwrap();
        let config = json!({"log":{"disabled":true},"services":[{"type":"api","listen":"127.0.0.1","listen_port":address.port(),"secret":"fixture-secret","dashboard":false}]});
        fs::write(paths.core_dir.join("config.json"), config.to_string()).unwrap();
        drop(socket);

        let runtime = RuntimeState::new(paths.clone());
        let mut core = CoreProcess::start(&paths.core_dir).await.unwrap();
        core.wait_ready(address, Some("fixture-secret"), Duration::from_secs(10))
            .await
            .unwrap();
        let core = Arc::new(Mutex::new(core));
        runtime.set_core(core.clone()).await;

        assert!(delete_stored_profile("active", &storage, &runtime)
            .await
            .is_err());
        assert!(paths.profile_file("active").unwrap().is_file());
        delete_stored_profile("backup", &storage, &runtime)
            .await
            .unwrap();
        assert_eq!(storage.load().unwrap().state.active_id, "active");

        core.lock().await.stop().await.unwrap();
        runtime.clear_core_if(&core).await;
        delete_stored_profile("active", &storage, &runtime)
            .await
            .unwrap();
        let snapshot = storage.load().unwrap();
        assert!(snapshot.state.active_id.is_empty());
        assert_eq!(snapshot.profiles[0].id, "spare");
        assert!(!paths.profile_file("active").unwrap().exists());
        fs::remove_dir_all(root).unwrap();
    }

    #[test]
    fn downloaded_profile_commit_preserves_new_settings_and_rejects_changed_targets() {
        let root = temp_dir();
        let storage = crate::storage::Storage::new(crate::paths::AppPaths::from_data_dir(&root));
        let original = crate::models::Profile {
            id: "one".into(),
            name: "Original".into(),
            url: "https://example.invalid/one".into(),
            ..Default::default()
        };
        storage
            .update(|next| {
                next.profiles.push(original.clone());
                Ok::<_, super::AppError>(())
            })
            .unwrap();
        let staged = root.join("download.tmp");
        std::fs::create_dir_all(&storage.paths().profiles_dir).unwrap();
        std::fs::write(&staged, b"downloaded").unwrap();
        storage
            .update(|next| {
                next.settings.theme_mode = "dark".into();
                next.profiles[0].name = "Renamed".into();
                Ok::<_, super::AppError>(())
            })
            .unwrap();
        super::commit_profile_update(&storage, &original, &staged).unwrap();
        let current = storage.load().unwrap();
        assert_eq!(current.settings.theme_mode, "dark");
        assert_eq!(current.profiles[0].name, "Renamed");
        std::fs::write(&staged, b"stale download").unwrap();
        storage
            .update(|next| {
                next.profiles[0].url = "https://example.invalid/changed".into();
                Ok::<_, super::AppError>(())
            })
            .unwrap();
        assert!(super::commit_profile_update(&storage, &original, &staged).is_err());
        assert_eq!(
            std::fs::read(storage.paths().profile_file("one").unwrap()).unwrap(),
            b"downloaded"
        );
        storage
            .update(|next| {
                next.profiles.clear();
                Ok::<_, super::AppError>(())
            })
            .unwrap();
        assert!(super::commit_profile_update(&storage, &original, &staged).is_err());
        assert!(storage.load().unwrap().profiles.is_empty());
        std::fs::remove_dir_all(root).unwrap();
    }
    use super::{
        current_time_string, highest_release, http_client, install_staged_file, limit_log_lines,
        mirrored_url, program_update_endpoint, release_has_updater_metadata, requested_mode,
        restore_installed_file, select_release, staged_profile_path, window_theme, AppPaths,
        DataSnapshot, Profile, ReleaseInfo, Theme, HTTP_USER_AGENT, PRODUCT_RELEASE_PREFIX,
    };
    use super::{ensure_update_version, program_changelog};
    use serde_json::json;
    use std::fs;
    use std::path::PathBuf;
    use std::time::{SystemTime, UNIX_EPOCH};

    fn temp_dir() -> PathBuf {
        let nonce = SystemTime::now()
            .duration_since(UNIX_EPOCH)
            .expect("clock")
            .as_nanos();
        let path = std::env::temp_dir().join(format!("winbox-command-tests-{nonce}"));
        fs::create_dir_all(&path).expect("temporary directory");
        path
    }

    #[test]
    fn native_api_requires_supported_kernel_and_defaults_match_windows_template() {
        for version in ["1.14.0", "1.14.3", "1.15.0-alpha.1", "2.0.0"] {
            assert!(super::ensure_native_core_version(version).is_ok());
        }
        for version in ["1.13.9", "Unknown", "Not Installed", "invalid"] {
            assert_eq!(
                super::ensure_native_core_version(version).unwrap_err().code,
                "kernel_upgrade_required"
            );
        }
        let directory = temp_dir();
        let profile = directory.join("profile.json");
        fs::write(
            &profile,
            r#"{"inbounds":[{"type":"direct"}],"services":[{"type":"api","listen_port":9999}]}"#,
        )
        .unwrap();
        let mut snapshot = DataSnapshot::default();
        for (tun, mixed, count) in [(true, false, 1), (false, true, 1), (true, true, 2)] {
            snapshot.state.tun_mode = tun;
            snapshot.state.sys_proxy = mixed;
            let config = super::build_runtime_config(&profile, &snapshot).unwrap();
            assert_eq!(config["inbounds"].as_array().unwrap().len(), count);
            for inbound in config["inbounds"].as_array().unwrap() {
                if inbound["type"] == "tun" {
                    assert_eq!(inbound["auto_redirect"], false);
                } else {
                    assert_eq!(inbound["listen"], "127.0.0.1");
                    assert_eq!(inbound["set_system_proxy"], true);
                }
            }
            assert_eq!(config["services"][0]["listen_port"], 9999);
        }
        snapshot.settings.ipv6_enabled = false;
        let config = super::build_runtime_config(&profile, &snapshot).unwrap();
        assert_eq!(
            config["inbounds"][0]["address"].as_array().unwrap().len(),
            1
        );
        fs::remove_dir_all(directory).unwrap();
    }
    #[test]
    fn log_level_override_preserves_default_and_kernel_values() {
        let directory = temp_dir();
        let profile = directory.join("profile.json");
        fs::write(&profile, r#"{"log":{"level":"warn"}}"#).unwrap();
        let mut snapshot = DataSnapshot::default();
        for level in [
            "", "trace", "debug", "info", "warn", "error", "fatal", "panic",
        ] {
            snapshot.settings.log_level = level.to_owned();
            let config = super::build_runtime_config(&profile, &snapshot).unwrap();
            assert_eq!(
                config["log"]["level"],
                if level.is_empty() { "warn" } else { level }
            );
        }
        fs::remove_dir_all(directory).unwrap();
    }

    #[test]
    fn disabled_inbound_override_preserves_profile_inbounds_and_proxy_intent() {
        let directory = temp_dir();
        let profile = directory.join("profile.json");
        let inbounds = json!([{"type":"mixed","listen":"127.0.0.1","listen_port":18731,"set_system_proxy":false}]);
        fs::write(&profile, json!({"inbounds":inbounds}).to_string()).unwrap();
        let mut snapshot = DataSnapshot::default();
        snapshot.settings.inbound_override = false;
        snapshot.state.sys_proxy = true;
        snapshot.state.tun_mode = true;
        let config = super::build_runtime_config(&profile, &snapshot).unwrap();
        assert_eq!(config["inbounds"], inbounds);
        assert!(!super::config_needs_admin(&config));
        assert!(!super::config_enables_system_proxy(&config));
        let mut config = config;
        config["inbounds"][0]["set_system_proxy"] = json!(true);
        assert!(super::config_enables_system_proxy(&config));
        fs::remove_dir_all(directory).unwrap();
    }

    #[test]
    fn small_helpers_keep_boundaries() {
        assert_eq!(limit_log_lines("a\nb\nc\n", 2), "b\nc\n");
        assert_eq!(
            mirrored_url("https://mirror.example/", "https://example.com/a").expect("mirror"),
            "https://mirror.example/https://example.com/a"
        );
    }

    #[test]
    fn stop_request_is_not_a_mode_selection() {
        assert_eq!(requested_mode(false, false), None);
        assert_eq!(requested_mode(false, true), Some((false, true)));
        assert_eq!(requested_mode(true, false), Some((true, false)));
        assert_eq!(requested_mode(true, true), Some((true, true)));
    }

    #[test]
    fn program_update_endpoints_only_use_product_tags() {
        assert_eq!(
            program_update_endpoint("v3.0.1")
                .expect("stable endpoint")
                .as_str(),
            "https://github.com/Leovikii/sing-man/releases/download/v3.0.1/latest.json"
        );
        assert_eq!(
            program_update_endpoint("v3.0.1-test.1")
                .expect("pre-release endpoint")
                .as_str(),
            "https://github.com/Leovikii/sing-man/releases/download/v3.0.1-test.1/latest.json"
        );
        assert!(program_update_endpoint("3.0.1").is_err());
        assert!(program_update_endpoint("v../other").is_err());
    }

    #[test]
    fn desktop_updates_skip_other_products_and_releases_without_metadata() {
        let metadata = json!([{"name":"latest.json","browser_download_url":"https://example.invalid/latest.json"}]);
        let releases = json!([
            {"tag_name":"9.0.0","assets":metadata},
            {"tag_name":"webui-v9.0.0","assets":metadata},
            {"tag_name":"v9.0.0"},
            {"tag_name":"v3.1.0-rc.1","prerelease":true,"assets":metadata},
            {"tag_name":"v3.0.1","assets":metadata}
        ]);
        for (preview, expected) in [(false, "v3.0.1"), (true, "v3.1.0-rc.1")] {
            let releases = serde_json::from_value(releases.clone()).unwrap();
            assert_eq!(
                highest_release(releases, preview, Some(PRODUCT_RELEASE_PREFIX))
                    .unwrap()
                    .tag_name,
                expected
            );
        }
    }

    #[test]
    fn release_selection_includes_stable_and_uses_semantic_precedence() {
        for (values, include_pre_release, expected) in [
            (
                json!([
                    {"tag_name":"v3.0.0-rc.1","prerelease":true},
                    {"tag_name":"v3.0.0","prerelease":false}
                ]),
                true,
                "v3.0.0",
            ),
            (
                json!([
                    {"tag_name":"v3.0.1","prerelease":false},
                    {"tag_name":"v3.1.0-rc.2","prerelease":true},
                    {"tag_name":"v3.1.0-rc.10","prerelease":true},
                    {"tag_name":"v9.0.0","draft":true},
                    {"tag_name":"invalid"}
                ]),
                true,
                "v3.1.0-rc.10",
            ),
            (
                json!([
                    {"tag_name":"v3.1.0-rc.1","prerelease":true},
                    {"tag_name":"v3.0.0","prerelease":false}
                ]),
                false,
                "v3.0.0",
            ),
            (
                json!([{"tag_name":"v3.0.0","prerelease":false}]),
                true,
                "v3.0.0",
            ),
        ] {
            let releases = serde_json::from_value(values).unwrap();
            assert_eq!(
                select_release(releases, include_pre_release)
                    .unwrap()
                    .tag_name,
                expected
            );
        }
        assert!(select_release(Vec::new(), true).is_err());
    }

    #[test]
    fn update_must_match_confirmed_version() {
        assert!(ensure_update_version("v1.15.0-alpha.7", "1.15.0-alpha.7").is_ok());
        assert!(ensure_update_version("1.15.0-alpha.7", "1.15.0-alpha.8").is_err());
    }

    #[test]
    fn changelog_uses_matching_release_body_or_a_release_link() {
        let mut release: ReleaseInfo = serde_json::from_value(json!({
            "tag_name": "v3.0.0-alpha.2", "body": "Edited release notes"
        }))
        .unwrap();
        assert_eq!(
            program_changelog(&release, "3.0.0-alpha.2"),
            "Edited release notes"
        );
        assert!(program_changelog(&release, "3.0.0-alpha.3").contains("/tag/v3.0.0-alpha.3"));
        release.body = None;
        assert!(
            program_changelog(&release, "3.0.0-alpha.2").contains("Release notes are unavailable")
        );
        release.body = Some("  ".into());
        assert!(program_changelog(&release, "3.0.0-alpha.2").contains("View release on GitHub"));
    }

    #[test]
    fn legacy_release_without_updater_metadata_is_not_updateable() {
        let legacy: ReleaseInfo = serde_json::from_value(json!({
            "tag_name":"v2.8.0",
            "prerelease":false,
            "assets":[{"name":"WinBox-v2.8.0-windows-amd64.zip","browser_download_url":"https://example.invalid/legacy.zip"}]
        }))
        .expect("legacy release");
        assert!(!release_has_updater_metadata(&legacy));

        let current: ReleaseInfo = serde_json::from_value(json!({
            "tag_name":"v3.0.0-alpha.1",
            "prerelease":true,
            "assets":[{"name":"latest.json","browser_download_url":"https://example.invalid/latest.json"}]
        }))
        .expect("updater release");
        assert!(release_has_updater_metadata(&current));
    }

    #[test]
    fn staged_core_check_needs_a_profile_only_when_one_is_selected() {
        let root = temp_dir();
        let paths = AppPaths::from_data_dir(&root);
        let no_selection = DataSnapshot::default();
        assert!(staged_profile_path(&no_selection, &paths)
            .expect("version-only check")
            .is_none());

        let mut selected = DataSnapshot::default();
        selected.state.active_id = "profile-1".to_owned();
        selected.profiles.push(Profile {
            id: "profile-1".to_owned(),
            ..Profile::default()
        });
        let error =
            staged_profile_path(&selected, &paths).expect_err("selected profile file is missing");
        assert_eq!(error.code, "config_missing");
        assert_eq!(error.message, "Profile file is missing");
        let _ = fs::remove_dir_all(root);
    }

    #[test]
    fn profile_time_uses_legacy_shape() {
        let value = current_time_string();
        assert_eq!(value.len(), 16);
        for (index, byte) in value.bytes().enumerate() {
            match index {
                4 | 7 => assert_eq!(byte, b'-'),
                10 => assert_eq!(byte, b' '),
                13 => assert_eq!(byte, b':'),
                _ => assert!(byte.is_ascii_digit()),
            }
        }
    }

    #[tokio::test]
    async fn remote_requests_use_the_sing_box_user_agent() {
        use tokio::io::{AsyncReadExt, AsyncWriteExt};
        use tokio::net::TcpListener;

        let listener = TcpListener::bind("127.0.0.1:0").await.expect("listener");
        let address = listener.local_addr().expect("listener address");
        let server = tokio::spawn(async move {
            let (mut socket, _) = listener.accept().await.expect("connection");
            let mut request = Vec::new();
            let mut chunk = [0_u8; 1024];
            loop {
                let read = socket.read(&mut chunk).await.expect("request");
                if read == 0 {
                    break;
                }
                request.extend_from_slice(&chunk[..read]);
                if request.windows(4).any(|window| window == b"\r\n\r\n") {
                    break;
                }
            }
            let request = String::from_utf8_lossy(&request);
            assert!(request.lines().any(|line| {
                line.eq_ignore_ascii_case(&format!("user-agent: {HTTP_USER_AGENT}"))
            }));
            socket
                .write_all(b"HTTP/1.1 200 OK\r\nContent-Length: 0\r\n\r\n")
                .await
                .expect("response");
        });

        let response = http_client()
            .expect("HTTP client")
            .get(format!("http://{address}"))
            .send()
            .await
            .expect("HTTP response");
        assert!(response.status().is_success());
        server.await.expect("server task");
    }

    #[tokio::test]
    async fn release_paging_exact_version_and_subscription_limits() {
        use tokio::io::{AsyncReadExt, AsyncWriteExt};
        let listener = tokio::net::TcpListener::bind("127.0.0.1:0").await.unwrap();
        let base = format!("http://{}", listener.local_addr().unwrap());
        let first_page = serde_json::to_string(&vec![
            json!({"tag_name":"v1.1.0-alpha.1","prerelease":true});
            100
        ])
        .unwrap();
        let server = tokio::spawn(async move {
            for (path, body) in [
                ("/releases?per_page=100&page=1", first_page.as_str()),
                (
                    "/releases?per_page=100&page=2",
                    r#"[{"tag_name":"v1.1.0","prerelease":false}]"#,
                ),
                (
                    "/releases/latest",
                    r#"{"tag_name":"v1.1.0","prerelease":false}"#,
                ),
                (
                    "/releases/tags/v1.1.0-alpha.1",
                    r#"{"tag_name":"v1.1.0-alpha.1","prerelease":true}"#,
                ),
                ("/profile", "profile-data"),
                ("/large", "oversized"),
            ] {
                let (mut socket, _) = listener.accept().await.unwrap();
                let mut request = vec![0; 8192];
                let count = socket.read(&mut request).await.unwrap();
                assert!(String::from_utf8_lossy(&request[..count])
                    .starts_with(&format!("GET {path} HTTP/1.1")));
                socket
                    .write_all(
                        format!(
                            "HTTP/1.1 200 OK\r\nContent-Length: {}\r\nConnection: close\r\n\r\n{}",
                            body.len(),
                            body
                        )
                        .as_bytes(),
                    )
                    .await
                    .unwrap();
            }
        });
        let release = super::latest_release(&base, true).await.unwrap();
        assert_eq!(release.tag_name, "v1.1.0");
        assert_eq!(
            super::latest_release(&base, false).await.unwrap().tag_name,
            "v1.1.0"
        );
        assert_eq!(
            super::release_by_version(&base, "1.1.0-alpha.1")
                .await
                .unwrap()
                .tag_name,
            "v1.1.0-alpha.1"
        );
        assert_eq!(
            super::download_bytes(&format!("{base}/profile"), 32)
                .await
                .unwrap(),
            b"profile-data"
        );
        assert_eq!(
            super::download_bytes(&format!("{base}/large"), 3)
                .await
                .unwrap_err()
                .code,
            "download_too_large"
        );
        server.await.unwrap();
    }

    #[test]
    fn window_theme_matches_webview_modes() {
        assert_eq!(window_theme("light").unwrap(), Some(Theme::Light));
        assert_eq!(window_theme("dark").unwrap(), Some(Theme::Dark));
        assert_eq!(window_theme("system").unwrap(), None);
        assert!(window_theme("unknown").is_err());
    }

    #[test]
    fn staged_core_install_can_restore_previous_binary() {
        let root = temp_dir();
        let target = root.join("sing-box.exe");
        let staged = root.join("staged.exe");
        fs::write(&target, b"old core").expect("old core");
        fs::write(&staged, b"new core").expect("new core");

        let backup = install_staged_file(&staged, &target).expect("install");
        assert_eq!(fs::read(&target).expect("installed core"), b"new core");
        restore_installed_file(backup, &target).expect("restore");
        assert_eq!(fs::read(&target).expect("restored core"), b"old core");

        fs::remove_dir_all(root).expect("cleanup");
    }
}

fn config_needs_admin(config: &Value) -> bool {
    let has_type = |field: &str, kind: &str| {
        config[field].as_array().is_some_and(|entries| {
            entries
                .iter()
                .any(|entry| entry["type"].as_str() == Some(kind))
        })
    };
    // On Windows the bridge outbound opens a WinDivert injection handle at startup.
    has_type("inbounds", "tun") || has_type("outbounds", "bridge")
}

fn config_enables_system_proxy(config: &Value) -> bool {
    config
        .get("inbounds")
        .and_then(Value::as_array)
        .is_some_and(|inbounds| {
            inbounds.iter().any(|inbound| {
                inbound.get("set_system_proxy").and_then(Value::as_bool) == Some(true)
            })
        })
}

#[tauri::command]
pub async fn authorize(app: AppHandle, selected: Option<Vec<String>>) -> Result<(), AppError> {
    if crate::platform::privileges::is_elevated()
        .map_err(|e| AppError::detailed("permission_check_failed", e.to_string()))?
    {
        return Err(AppError::new(
            "already_elevated",
            "Sing Man already has administrator permission",
        ));
    }
    let action = match selected {
        Some(selected) => {
            if selected.len() > 4096
                || selected.iter().any(|sid| {
                    !sid.starts_with("S-1-")
                        || !sid
                            .chars()
                            .all(|c| c == 'S' || c == '-' || c.is_ascii_digit())
                })
            {
                return Err(AppError::new("invalid_input", "Invalid UWP selection"));
            }
            let snapshot = app
                .state::<Storage>()
                .load()
                .map_err(|_| AppError::storage_load())?;
            let resume = app
                .state::<RuntimeState>()
                .core()
                .await
                .is_some()
                .then_some((snapshot.state.tun_mode, snapshot.state.sys_proxy));
            crate::handoff::Action::Uwp { selected, resume }
        }
        None => {
            let mut snapshot = app
                .state::<Storage>()
                .load()
                .map_err(|_| AppError::storage_load())?;
            let (tun_mode, sys_proxy) = app
                .state::<crate::handoff::HandoffState>()
                .pending_mode
                .lock()
                .map_err(|_| AppError::operation_failed())?
                .unwrap_or((snapshot.state.tun_mode, snapshot.state.sys_proxy));
            snapshot.state.tun_mode = tun_mode;
            snapshot.state.sys_proxy = sys_proxy;
            let storage = app.state::<Storage>();
            let config =
                build_runtime_config(&active_profile_path(&snapshot, storage.paths())?, &snapshot)?;
            if !config_needs_admin(&config) {
                return Err(AppError::new("permission_not_required", "This configuration no longer needs administrator permission. Start it normally."));
            }
            crate::handoff::Action::Connect {
                tun_mode,
                sys_proxy,
            }
        }
    };
    crate::handoff::begin(app, action)
        .await
        .map_err(|e| AppError::detailed("handoff_failed", e))
}

#[tauri::command]
pub async fn continue_handoff(app: AppHandle) -> Result<(), AppError> {
    let initial = app
        .state::<crate::handoff::HandoffState>()
        .initial
        .lock()
        .map_err(|_| AppError::operation_failed())?
        .take();
    match initial {
        Some(crate::handoff::Action::Connect {
            tun_mode,
            sys_proxy,
        }) => {
            let result = apply_state_impl(
                &app,
                ServiceTarget::Resume(tun_mode, sys_proxy),
                &app.state::<Storage>(),
                &app.state::<RuntimeState>(),
            )
            .await?;
            if result != "Success" {
                return Err(AppError::detailed("connect_failed", result));
            }
        }
        Some(crate::handoff::Action::Update {
            version,
            signature,
            bytes,
        }) => {
            ensure_program_updates_enabled(&app)?;
            let runtime = app.state::<RuntimeState>();
            let local = crate::program_update::LocalPackage::serve(&version, &signature, bytes)
                .await
                .map_err(|e| AppError::detailed("update_handoff_failed", e.to_string()))?;
            let updater = program_updater_builder(&app)
                .no_proxy()
                // Our NSIS template always launches after success. Never replay --handoff.
                .restart_after_install(false)
                .endpoints(vec![local.endpoint.clone()])
                .and_then(|builder| builder.build())
                .map_err(|e| AppError::detailed("update_check_failed", e.to_string()))?;
            let (update, bytes) = tokio::select! {
                biased;
                _ = runtime.cancelled() => return Err(update_cancelled()),
                result = download_program(&app, &runtime, updater, "", &version) => result?,
            };
            drop(local);
            install_program(&app, &runtime, update, bytes).await?;
        }
        Some(crate::handoff::Action::Uwp {
            resume: Some((tun_mode, sys_proxy)),
            ..
        }) => {
            let result = apply_state_impl(
                &app,
                ServiceTarget::Resume(tun_mode, sys_proxy),
                &app.state::<Storage>(),
                &app.state::<RuntimeState>(),
            )
            .await?;
            if result != "Success" {
                return Err(AppError::detailed("connect_failed", result));
            }
        }
        _ => {}
    }
    Ok(())
}

#[cfg(test)]
mod privilege_tests {
    use serde_json::json;

    #[test]
    fn effective_config_detects_tun_and_bridge_privilege_requirements() {
        for config in [
            json!({"inbounds":[{"type":"mixed"},{"type":"tun"}]}),
            json!({"inbounds":[{"type":"mixed"}],"outbounds":[{"type":"bridge","tag":"BR"}]}),
            json!({"outbounds":[{"type":"bridge","tag":"custom"}]}),
        ] {
            assert!(super::config_needs_admin(&config), "{config}");
        }
        for config in [
            json!({"inbounds":[{"type":"mixed"}],"outbounds":[{"type":"direct","tag":"BR"}]}),
            json!({"inbounds":[{"type":"bridge"}],"outbounds":[{"type":"tun"}]}),
            json!({}),
        ] {
            assert!(!super::config_needs_admin(&config), "{config}");
        }
    }
}
