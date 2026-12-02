use crate::native_api::Dashboard;
use crate::platform::windows::owns_tcp_listener;
use crate::runtime::RuntimeState;
use std::net::SocketAddr;
use tauri::WebviewWindow;
use webview2_com::Microsoft::Web::WebView2::Win32::{
    ICoreWebView2_22, COREWEBVIEW2_WEB_RESOURCE_CONTEXT_ALL,
    COREWEBVIEW2_WEB_RESOURCE_REQUEST_SOURCE_KINDS_DOCUMENT,
};
use webview2_com::{take_pwstr, WebResourceRequestedEventHandler};
use windows::core::{w, Interface, HSTRING, PWSTR};

pub fn install(window: &WebviewWindow, runtime: RuntimeState) -> tauri::Result<()> {
    window.with_webview(move |view| {
        let result = unsafe {
            view.controller()
                .CoreWebView2()
                .and_then(|view| install_handler(&view.cast()?, runtime))
        };
        if let Err(error) = result {
            eprintln!("Sing Man could not configure dashboard authentication: {error}");
        }
    })
}

unsafe fn install_handler(
    view: &ICoreWebView2_22,
    runtime: RuntimeState,
) -> windows::core::Result<()> {
    view.AddWebResourceRequestedFilterWithRequestSourceKinds(
        w!("http://127.0.0.1:*/daemon.StartedService/*"),
        COREWEBVIEW2_WEB_RESOURCE_CONTEXT_ALL,
        COREWEBVIEW2_WEB_RESOURCE_REQUEST_SOURCE_KINDS_DOCUMENT,
    )?;
    let handler = WebResourceRequestedEventHandler::create(Box::new(move |_, event| {
        let Some(event) = event else { return Ok(()) };
        let request = event.Request()?;
        let mut method = PWSTR::null();
        request.Method(&mut method)?;
        if take_pwstr(method) != "POST" {
            return Ok(());
        }
        let headers = request.Headers()?;
        let mut origin = PWSTR::null();
        if headers.GetHeader(w!("Origin"), &mut origin).is_err() {
            return Ok(());
        }
        let mut uri = PWSTR::null();
        request.Uri(&mut uri)?;
        let origin = take_pwstr(origin);
        let uri = take_pwstr(uri);
        runtime
            .with_current_core(|core| {
                let Dashboard::Configured {
                    address,
                    managed_secret: Some(secret),
                    ..
                } = &core.dashboard
                else {
                    return Ok(());
                };
                if managed_dashboard_request(&uri, &origin, *address)
                    && core
                        .id()
                        .is_some_and(|pid| owns_tcp_listener(pid, *address).unwrap_or(false))
                {
                    headers.SetHeader(
                        w!("Authorization"),
                        &HSTRING::from(format!("Bearer {secret}")),
                    )?;
                }
                Ok(())
            })
            .unwrap_or(Ok(()))
    }));
    let mut token = 0;
    view.add_WebResourceRequested(&handler, &mut token)
}

fn managed_dashboard_request(uri: &str, origin: &str, address: SocketAddr) -> bool {
    origin == format!("http://{address}")
        && uri
            .strip_prefix(origin)
            .and_then(|path| path.strip_prefix("/daemon.StartedService/"))
            .is_some_and(|method| {
                !method.is_empty() && method.bytes().all(|byte| byte.is_ascii_alphanumeric())
            })
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn dashboard_credentials_are_scoped_to_current_same_origin_rpc() {
        let origin = "http://127.0.0.1:7890";
        let address = "127.0.0.1:7890".parse().unwrap();
        let rpc = format!("{origin}/daemon.StartedService/SubscribeServiceStatus");
        assert!(managed_dashboard_request(&rpc, origin, address));
        assert!(!managed_dashboard_request(
            &rpc,
            "https://example.com",
            address
        ));
        assert!(!managed_dashboard_request(
            &rpc,
            origin,
            "127.0.0.1:7891".parse().unwrap()
        ));
        assert!(!managed_dashboard_request(
            &format!("{rpc}?other"),
            origin,
            address
        ));
        assert!(!managed_dashboard_request(
            &format!("{origin}/dashboard/"),
            origin,
            address
        ));
    }
}
