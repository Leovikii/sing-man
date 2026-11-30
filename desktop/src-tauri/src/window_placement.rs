use crate::{
    startup::StartupWindow,
    storage::{atomic_write, Storage},
};
use serde::{Deserialize, Serialize};
use std::{fs, path::Path, sync::Mutex};
use tauri::{AppHandle, Manager, WebviewWindow};
use windows::Win32::{
    Foundation::RECT,
    UI::WindowsAndMessaging::{
        GetWindowPlacement, SetWindowPlacement, SW_HIDE, SW_SHOWMAXIMIZED, WINDOWPLACEMENT,
        WPF_RESTORETOMAXIMIZED,
    },
};

#[derive(Deserialize, Serialize)]
struct WindowPlacement {
    left: i32,
    top: i32,
    right: i32,
    bottom: i32,
    maximized: bool,
}

fn native_placement() -> WINDOWPLACEMENT {
    WINDOWPLACEMENT {
        length: size_of::<WINDOWPLACEMENT>() as u32,
        ..Default::default()
    }
}

pub fn restore(window: &WebviewWindow, path: &Path) -> bool {
    let Ok(bytes) = fs::read(path) else {
        return false;
    };
    let Ok(saved) = serde_json::from_slice::<WindowPlacement>(&bytes) else {
        return false;
    };
    if saved
        .right
        .checked_sub(saved.left)
        .is_none_or(|width| width <= 0)
        || saved
            .bottom
            .checked_sub(saved.top)
            .is_none_or(|height| height <= 0)
    {
        return false;
    }

    let Ok(hwnd) = window.hwnd() else {
        return false;
    };
    let mut placement = native_placement();
    placement.showCmd = SW_HIDE.0 as u32;
    // Keep Win32 workspace coordinates so Windows can correct an off-screen placement.
    placement.rcNormalPosition = RECT {
        left: saved.left,
        top: saved.top,
        right: saved.right,
        bottom: saved.bottom,
    };
    unsafe { SetWindowPlacement(hwnd, &placement) }.is_ok() && saved.maximized
}

pub fn save(app: &AppHandle) {
    if !app
        .state::<Mutex<StartupWindow>>()
        .lock()
        .unwrap()
        .has_shown
    {
        return;
    }
    let Some(window) = app.get_webview_window("main") else {
        return;
    };
    let Ok(hwnd) = window.hwnd() else { return };
    let mut placement = native_placement();
    if unsafe { GetWindowPlacement(hwnd, &mut placement) }.is_err() {
        return;
    }
    let RECT {
        left,
        top,
        right,
        bottom,
    } = placement.rcNormalPosition;
    let saved = WindowPlacement {
        left,
        top,
        right,
        bottom,
        maximized: placement.showCmd == SW_SHOWMAXIMIZED.0 as u32
            || placement.flags.contains(WPF_RESTORETOMAXIMIZED),
    };
    if let Ok(bytes) = serde_json::to_vec(&saved) {
        let _ = atomic_write(
            &app.state::<Storage>().paths().window_placement_file(),
            &bytes,
        );
    }
}
