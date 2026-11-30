use std::sync::Arc;
use winbox_backend::program_update::LocalPackage;

fn updater_app(current: &str) -> tauri::App<tauri::test::MockRuntime> {
    let mut context = tauri::test::mock_context(tauri::test::noop_assets());
    context.package_info_mut().version = semver::Version::parse(current).unwrap();
    let config: serde_json::Value =
        serde_json::from_str(include_str!("../tauri.conf.json")).unwrap();
    let mut updater_config = config["plugins"]["updater"].clone();
    updater_config["dangerousInsecureTransportProtocol"] = true.into();
    context
        .config_mut()
        .plugins
        .0
        .insert("updater".into(), updater_config);
    tauri::test::mock_builder()
        .plugin(tauri_plugin_updater::Builder::new().build())
        .build(context)
        .unwrap()
}

#[tokio::test]
async fn official_updater_upgrades_rc_to_stable_and_rejects_invalid_signature() {
    use tauri_plugin_updater::UpdaterExt;

    let app = updater_app("3.0.0-rc.1");
    let local = LocalPackage::serve(
        "3.0.0",
        "invalid signature",
        Arc::new(b"tampered package".to_vec()),
    )
    .await
    .unwrap();
    let update = app
        .updater_builder()
        .target("windows-x86_64-nsis")
        .no_proxy()
        .endpoints(vec![local.endpoint.clone()])
        .unwrap()
        .build()
        .unwrap()
        .check()
        .await
        .unwrap()
        .unwrap();
    assert_eq!(update.version, "3.0.0");
    let mut received = 0;
    assert!(update
        .download(|length, _| received += length, || {})
        .await
        .is_err());
    assert_eq!(received, b"tampered package".len());
}

#[tokio::test]
#[ignore = "requires a signed release installer"]
async fn signed_installer_matches_embedded_public_key() {
    use tauri_plugin_updater::UpdaterExt;

    let installer = std::env::var("SING_MAN_SIGNED_INSTALLER").unwrap();
    let bytes = Arc::new(std::fs::read(&installer).unwrap());
    let signature = std::fs::read_to_string(format!("{installer}.sig")).unwrap();
    let version = env!("CARGO_PKG_VERSION");
    let app = updater_app("0.0.0");
    let local = LocalPackage::serve(version, signature.trim(), bytes.clone())
        .await
        .unwrap();
    let update = app
        .updater_builder()
        .target("windows-x86_64-nsis")
        .no_proxy()
        .endpoints(vec![local.endpoint.clone()])
        .unwrap()
        .build()
        .unwrap()
        .check()
        .await
        .unwrap()
        .unwrap();
    assert_eq!(update.download(|_, _| {}, || {}).await.unwrap(), *bytes);
}
