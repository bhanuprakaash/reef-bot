use signal_hook::{
    consts::{SIGHUP, SIGINT, SIGTERM},
    iterator::Signals,
};
use std::{
    fs::File,
    io::{BufRead, BufReader, Read},
    path::Path,
    process::{ChildStdin, Command, Stdio},
    sync::{
        atomic::{AtomicBool, AtomicU32, Ordering},
        Condvar, Mutex,
    },
    thread::{self, JoinHandle},
    time::{Duration, Instant},
};
use tauri::{
    menu::{Menu, MenuItem},
    tray::TrayIconBuilder,
    webview::{Color, NewWindowResponse},
    AppHandle, Manager, RunEvent, Theme, WebviewUrl, WebviewWindow, WebviewWindowBuilder,
    WindowEvent,
};
use tauri_plugin_autostart::{MacosLauncher, ManagerExt};

mod restart_policy;

use restart_policy::Backoff;

// reefd's own stop is bounded (HTTP shutdown and a run's Stop ladder, at once: about 9 s); past
// this, kill it.
const QUIT_LIMIT: Duration = Duration::from_secs(20);

#[derive(Default)]
struct Reefd {
    quitting: AtomicBool,
    // reefd exits when this pipe closes.
    stdin: Mutex<Option<ChildStdin>>,
    pid: AtomicU32, // the running reefd's, 0 when none
    thread: Mutex<Option<JoinHandle<()>>>,
    retry: Mutex<bool>,
    wake: Condvar,
}

fn main() {
    tauri::Builder::default()
        .plugin(tauri_plugin_autostart::init(
            MacosLauncher::LaunchAgent,
            Some(vec!["--hidden"]),
        ))
        .plugin(tauri_plugin_updater::Builder::new().build())
        .plugin(tauri_plugin_process::init())
        .manage(Reefd::default())
        .setup(|app| {
            let mut signals = Signals::new([SIGTERM, SIGINT, SIGHUP])?;
            let handle = app.handle().clone();
            thread::spawn(move || {
                if signals.forever().next().is_some() {
                    handle.exit(0);
                }
            });
            let builder = WebviewWindowBuilder::new(
                app,
                "main",
                WebviewUrl::External("about:blank".parse().expect("valid URL")),
            )
            .title("Reef Bot")
            .visible(!std::env::args().any(|arg| arg == "--hidden"))
            // The error page's Try now link: the page can't call the supervisor any other way.
            .on_navigation({
                let app = app.handle().clone();
                move |url| {
                    if url.scheme() != "reef-retry" {
                        return true;
                    }
                    let reefd = app.state::<Reefd>();
                    *reefd.retry.lock().unwrap() = true;
                    reefd.wake.notify_all();
                    false
                }
            });
            // A link in a chat asks for a new window: it opens in the owner's browser or mail app.
            let builder = builder.on_new_window(|url, _| {
                if matches!(url.scheme(), "http" | "https" | "mailto") {
                    // Waited for, on its own thread, or each one stays a dead process until Reef quits.
                    thread::spawn(move || {
                        if let Err(err) = Command::new("open").arg(url.as_str()).status() {
                            eprintln!("open a link: {err}");
                        }
                    });
                }
                NewWindowResponse::Deny
            });
            // No title bar: the traffic lights sit in the sidebar's top row, 32 px high under 12 px.
            #[cfg(target_os = "macos")]
            let builder = builder
                .with_webview_configuration(sealed_webview())
                .title_bar_style(tauri::TitleBarStyle::Overlay)
                .hidden_title(true)
                .traffic_light_position(tauri::LogicalPosition::new(16.0, 29.0));
            let window = builder
                .theme(Some(Theme::Dark))
                .background_color(Color(0, 0, 0, 255))
                .inner_size(1200.0, 800.0)
                .min_inner_size(700.0, 500.0)
                .build()?;
            // Tauri doesn't load about:blank by itself, and a window that has loaded nothing keeps every
            // script waiting: the error page of a Reef that never started would not show.
            window.navigate("about:blank".parse().expect("valid URL"))?;
            if let Err(err) = enable_open_at_login_once(app.handle()) {
                eprintln!("open at login: {err}");
            }
            let open = MenuItem::with_id(app, "open", "Open Reef", true, None::<&str>)?;
            let quit = MenuItem::with_id(app, "quit", "Quit Reef", true, None::<&str>)?;
            TrayIconBuilder::new()
                .icon_templated(tauri::include_image!("icons/tray.png"))
                .menu(&Menu::with_items(app, &[&open, &quit])?)
                .on_menu_event(|app, event| match event.id().as_ref() {
                    "open" => show_main(app),
                    "quit" => app.exit(0),
                    _ => {}
                })
                .build(app)?;
            let handle = app.handle().clone();
            *app.state::<Reefd>().thread.lock().unwrap() =
                Some(thread::spawn(move || supervise(handle, window)));
            Ok(())
        })
        // Closing the window hides it; the app keeps running until Quit Reef or Cmd+Q. The Dock icon and Open Reef show it again.
        .on_window_event(|window, event| {
            if let WindowEvent::CloseRequested { api, .. } = event {
                api.prevent_close();
                let _ = window.hide();
            }
        })
        .build(tauri::generate_context!())
        .expect("build Reef Bot")
        .run(|app, event| match event {
            RunEvent::Exit => stop(app),
            #[cfg(target_os = "macos")]
            RunEvent::Reopen { .. } => show_main(app),
            _ => {}
        });
}

fn show_main(app: &AppHandle) {
    if let Some(window) = app.get_webview_window("main") {
        let _ = window.show();
        let _ = window.set_focus();
    }
}

// WebKit with WebRTC and early connections off: an artifact's page could send data out through them,
// and its CSP can't stop it. The calls are private, so each is made only if it is there: one that a
// macOS update drops would otherwise crash Reef at launch.
#[cfg(target_os = "macos")]
fn sealed_webview() -> objc2::rc::Retained<objc2_web_kit::WKWebViewConfiguration> {
    use objc2::{
        msg_send,
        rc::Retained,
        runtime::{NSObject, NSObjectProtocol},
        sel, ClassType, MainThreadMarker,
    };
    use objc2_foundation::{NSArray, NSSet, NSString};
    use objc2_web_kit::{WKPreferences, WKWebViewConfiguration};

    let mtm = MainThreadMarker::new().expect("setup runs on the main thread");
    // SAFETY: the private selectors are sent with the argument and return types WebKit declares.
    unsafe {
        let config = WKWebViewConfiguration::new(mtm);
        if config.respondsToSelector(sel!(_setAllowedNetworkHosts:)) {
            let hosts = NSSet::from_retained_slice(&[NSString::from_str("127.0.0.1")]);
            let _: () = msg_send![&*config, _setAllowedNetworkHosts: &*hosts];
        }
        let preferences = config.preferences();
        if WKPreferences::class()
            .class_method(sel!(_features))
            .is_some()
            && preferences.respondsToSelector(sel!(_setEnabled:forFeature:))
        {
            let features: Retained<NSArray<NSObject>> =
                msg_send![WKPreferences::class(), _features];
            for i in 0..features.count() {
                let feature = features.objectAtIndex(i);
                if !feature.respondsToSelector(sel!(key)) {
                    continue;
                }
                let key: Retained<NSString> = msg_send![&*feature, key];
                if matches!(
                    key.to_string().as_str(),
                    "PeerConnectionEnabled" | "LinkPreconnect"
                ) {
                    let _: () = msg_send![&*preferences, _setEnabled: false, forFeature: &*feature];
                }
            }
        }
        config
    }
}

// Turned on at the first launch only; the marker keeps a later switch-off from being undone.
fn enable_open_at_login_once(app: &AppHandle) -> Result<(), Box<dyn std::error::Error>> {
    let dir = app.path().app_config_dir()?;
    let marker = dir.join("open-at-login-set");
    if !marker.exists() {
        app.autolaunch().enable()?;
        std::fs::create_dir_all(&dir)?;
        std::fs::write(marker, "")?;
    }
    Ok(())
}

// Closing reefd's stdin makes it stop its runs and exit; wait for that, at most QUIT_LIMIT, then
// kill it. Its engines then read EOF and kill their own groups.
fn stop(app: &AppHandle) {
    let reefd = app.state::<Reefd>();
    reefd.quitting.store(true, Ordering::SeqCst);
    // Taking the lock first keeps the wakeup from slipping between the supervisor's check and its sleep.
    drop(reefd.retry.lock().unwrap());
    reefd.wake.notify_all();
    drop(reefd.stdin.lock().unwrap().take());
    let Some(thread) = reefd.thread.lock().unwrap().take() else {
        return;
    };
    let deadline = Instant::now() + QUIT_LIMIT;
    while !thread.is_finished() && Instant::now() < deadline {
        thread::sleep(Duration::from_millis(50));
    }
    if !thread.is_finished() {
        let pid = reefd.pid.load(Ordering::SeqCst);
        if pid != 0 {
            eprintln!("reefd still running after {QUIT_LIMIT:?}; killing it");
            unsafe { libc::kill(pid as libc::pid_t, libc::SIGKILL) };
        }
    }
    let _ = thread.join();
}

fn supervise(app: AppHandle, window: WebviewWindow) {
    let reefd = app.state::<Reefd>();
    let binary = std::env::current_exe()
        .expect("own path")
        .with_file_name("reefd");
    let path = login_path();
    let mut backoff = Backoff::default();
    let mut error_page_up = false;
    while !reefd.quitting.load(Ordering::SeqCst) {
        // Cleared before the start, so a Try now clicked during it makes the next try immediate.
        *reefd.retry.lock().unwrap() = false;
        let started = Instant::now();
        let last_line = run_reefd(&app, &window, &binary, &path, &mut error_page_up);
        if reefd.quitting.load(Ordering::SeqCst) {
            break;
        }
        let wait = backoff.failed(started.elapsed());
        // Once up, the page stays and is redrawn, so Try now's next failure shows too.
        if backoff.show_window() || error_page_up {
            if !error_page_up {
                show_main(&app);
            }
            error_page_up = true;
            show_error(&window, &last_line, wait);
        }
        let retry = reefd.retry.lock().unwrap();
        let (mut retry, _) = reefd
            .wake
            .wait_timeout_while(retry, wait, |retry| {
                !*retry && !reefd.quitting.load(Ordering::SeqCst)
            })
            .unwrap();
        if std::mem::take(&mut *retry) {
            backoff.reset();
        }
    }
}

fn run_reefd(
    app: &AppHandle,
    window: &WebviewWindow,
    binary: &Path,
    path: &str,
    error_page_up: &mut bool,
) -> String {
    let reefd = app.state::<Reefd>();
    let token = token();
    let mut child = match Command::new(binary)
        .env("PATH", path)
        .env("REEF_TOKEN", &token)
        .stdin(Stdio::piped())
        .stdout(Stdio::piped())
        .stderr(Stdio::piped())
        .spawn()
    {
        Ok(child) => child,
        Err(err) => {
            eprintln!("start reefd: {err}");
            return format!("start reefd: {err}");
        }
    };
    reefd.pid.store(child.id(), Ordering::SeqCst);
    {
        let mut stdin = reefd.stdin.lock().unwrap();
        if reefd.quitting.load(Ordering::SeqCst) {
            drop(child.stdin.take()); // quit came first: reefd exits at once
        } else {
            *stdin = child.stdin.take();
        }
    }
    let stderr = child.stderr.take().expect("piped stderr");
    let stderr = thread::spawn(move || {
        let mut reader = BufReader::new(stderr);
        let mut buf = Vec::new();
        let mut last = String::new();
        // Bytes, not lines(): a non-UTF-8 line must not end the reader and close the pipe under a running reefd.
        while matches!(reader.read_until(b'\n', &mut buf), Ok(n) if n > 0) {
            let line = String::from_utf8_lossy(&buf);
            let line = line.trim_end_matches(['\r', '\n']);
            eprintln!("{line}");
            if !line.trim().is_empty() {
                last = line.to_string();
            }
            buf.clear();
        }
        last
    });
    // Held until reefd exits, so its stdout stays open.
    let mut lines = BufReader::new(child.stdout.take().expect("piped stdout"))
        .lines()
        .map_while(Result::ok);
    let port = lines.find_map(|line| {
        let ready: serde_json::Value = serde_json::from_str(&line).ok()?;
        ready["ready"].as_bool()?.then(|| ready["port"].as_u64())?
    });
    if let Some(port) = port {
        let url = format!("http://127.0.0.1:{port}/?token={token}");
        match window.navigate(url.parse().expect("valid URL")) {
            Ok(()) => *error_page_up = false,
            Err(err) => eprintln!("navigate: {err}"),
        }
    }
    let exited = match child.wait() {
        Ok(status) => format!("reefd exited: {status}"),
        Err(err) => format!("wait for reefd: {err}"),
    };
    eprintln!("{exited}");
    reefd.pid.store(0, Ordering::SeqCst);
    // reefd may die without a word (a signal), and the page must still say why.
    let last = stderr.join().unwrap_or_default();
    if last.is_empty() {
        exited
    } else {
        last
    }
}

fn token() -> String {
    let mut bytes = [0u8; 32];
    File::open("/dev/urandom")
        .and_then(|mut f| f.read_exact(&mut bytes))
        .expect("read /dev/urandom");
    bytes.iter().map(|byte| format!("{byte:02x}")).collect()
}

// A Finder launch has a bare PATH; reefd needs the login shell's to find claude.
fn login_path() -> String {
    let shell = std::env::var("SHELL").unwrap_or_else(|_| "/bin/zsh".into());
    Command::new(shell)
        .args(["-l", "-c", r#"printf %s "$PATH""#])
        .output()
        .ok()
        .filter(|out| out.status.success())
        .and_then(|out| String::from_utf8(out.stdout).ok())
        .filter(|path| !path.is_empty())
        .unwrap_or_else(|| std::env::var("PATH").unwrap_or_default())
}

fn show_error(window: &WebviewWindow, why: &str, wait: Duration) {
    let why = serde_json::to_string(why).expect("a string is JSON");
    let secs = wait.as_secs();
    // An IIFE: a second eval into the same page must not redeclare top-level let/const.
    let script = format!(
        r#"
(() => {{
clearInterval(window.reefTick);
document.documentElement.innerHTML = '<head><title>Reef Bot</title></head><body style="font:16px system-ui;padding:48px;color-scheme:dark"><h1>Reef can’t start</h1><p id="why"></p><p>See ~/.reef/logs/reefd.log.</p><p>Next try in <span id="left"></span> s. <a href="reef-retry:now">Try now</a></p></body>';
document.getElementById('why').textContent = {why};
let left = {secs};
const span = document.getElementById('left');
span.textContent = left;
window.reefTick = setInterval(() => (span.textContent = Math.max(0, --left)), 1000);
}})();
"#
    );
    if let Err(err) = window.eval(&script) {
        eprintln!("show error: {err}");
    }
}
