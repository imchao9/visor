// Carbon dispatches registered hot keys on the existing Tao main event loop.
// Registration and callback live until process exit. No keyboard event tap.
use std::ffi::c_void;
type Ref = *mut c_void;
#[repr(C)]
#[derive(Clone, Copy, PartialEq)]
struct Pair(u32, u32);
const ID: Pair = Pair(u32::from_be_bytes(*b"Inst"), 28);
#[link(name = "Carbon", kind = "framework")]
extern "C" {
    fn GetApplicationEventTarget() -> Ref;
    fn InstallEventHandler(
        target: Ref,
        callback: extern "C" fn(Ref, Ref, Ref) -> i32,
        count: u32,
        types: *const Pair,
        data: Ref,
        handle: *mut Ref,
    ) -> i32;
    fn RegisterEventHotKey(
        key: u32,
        modifiers: u32,
        id: Pair,
        target: Ref,
        options: u32,
        handle: *mut Ref,
    ) -> i32;
    fn GetEventParameter(
        event: Ref,
        name: u32,
        kind: u32,
        actual: *mut u32,
        size: u32,
        used: *mut u32,
        data: *mut Pair,
    ) -> i32;
}

extern "C" fn pressed(_: Ref, event: Ref, _: Ref) -> i32 {
    use std::ptr::null_mut;
    let mut id = Pair(0, 0);
    let status = unsafe {
        GetEventParameter(
            event,
            u32::from_be_bytes(*b"----"),
            u32::from_be_bytes(*b"hkid"),
            null_mut(),
            8,
            null_mut(),
            &mut id,
        )
    };
    if status != 0 || id != ID {
        return -9874;
    }
    let _ = std::thread::Builder::new().spawn(|| {
        let path = super::visor_dir().join("host_state.json");
        if !matches!(
            super::curl_local_daemon_api(&path, "POST", "/local/handoff-to-phone", None),
            Ok((200, _))
        ) {
            eprintln!("Visor handoff failed");
        }
    });
    0
}

pub fn register() {
    use std::ptr::null_mut;
    let enabled = std::fs::read(super::visor_dir().join("client.json"))
        .ok()
        .and_then(|b| serde_json::from_slice::<serde_json::Value>(&b).ok())
        .and_then(|v| v["handoff_hotkey_enabled"].as_bool())
        .unwrap_or(true);
    if !enabled {
        return;
    }
    unsafe {
        let target = GetApplicationEventTarget();
        let kind = Pair(u32::from_be_bytes(*b"keyb"), 5);
        let mut key = null_mut();
        if InstallEventHandler(target, pressed, 1, &kind, null_mut(), null_mut()) != 0
            || RegisterEventHotKey(1, (1 << 8) | (1 << 11), ID, target, 0, &mut key) != 0
        {
            eprintln!("Visor ⌥⌘S unavailable");
        }
    }
}
