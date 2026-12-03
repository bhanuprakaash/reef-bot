use signal_hook::{
    consts::{SIGHUP, SIGINT, SIGTERM},
    iterator::Signals,
};
use std::{
    fs::File,
    io::{BufRead, BufReader, Read},
    process::{ChildStdin, Command, Stdio},
    sync::{
        atomic::{AtomicBool, Ordering},
        Mutex,
    },
    thread::{self, JoinHandle},
    time::{Duration, Instant},
};
use tauri::{AppHandle, Manager, RunEvent, WebviewUrl, WebviewWindow, WebviewWindowBuilder};

const MAX_RESTARTS: usize = 3;

#[derive(Default)]
struct Reefd {
    quitting: AtomicBool,
    // reefd exits when this pipe closes.
    stdin: Mutex<Option<ChildStdin>>,
    thread: Mutex<Option<JoinHandle<()>>>,
}

fn main() {
    tauri::Builder::default()
        .manage(Reefd::default())
        .setup(|app| {
            let mut signals = Signals::new([SIGTERM, SIGINT, SIGHUP])?;
            let handle = app.handle().clone();
            thread::spawn(move || {
                if signals.forever().next().is_some() {
                    handle.exit(0);
                }
            });
            let window = WebviewWindowBuilder::new(
                app,
                "main",
                WebviewUrl::External("about:blank".parse().expect("valid URL")),
            )
            .title("Reef Bot")
            .inner_size(1200.0, 800.0)
            .build()?;
            let handle = app.handle().clone();
            *app.state::<Reefd>().thread.lock().unwrap() =
                Some(thread::spawn(move || supervise(handle, window)));
            Ok(())
        })
        .build(tauri::generate_context!())
        .expect("build Reef Bot")
        .run(|app, event| {
            if matches!(event, RunEvent::Exit) {
                stop(app);
            }
        });
}

// Closing reefd's stdin makes it stop its runs and exit; wait for that.
fn stop(app: &AppHandle) {
    let reefd = app.state::<Reefd>();
    reefd.quitting.store(true, Ordering::SeqCst);
    drop(reefd.stdin.lock().unwrap().take());
    let thread = reefd.thread.lock().unwrap().take();
    if let Some(thread) = thread {
        let _ = thread.join();
    }
}

// Runs reefd, and starts it again when it dies, at most MAX_RESTARTS times in any 60 s.
fn supervise(app: AppHandle, window: WebviewWindow) {
    let reefd = app.state::<Reefd>();
    let binary = std::env::current_exe()
        .expect("own path")
        .with_file_name("reefd");
    let path = login_path();
    let mut starts: Vec<Instant> = Vec::new();
    while !reefd.quitting.load(Ordering::SeqCst) {
        starts.retain(|start| start.elapsed() < Duration::from_secs(60));
        if starts.len() > MAX_RESTARTS {
            show_error(&window);
            return;
        }
        starts.push(Instant::now());

        let token = token();
        let mut child = match Command::new(&binary)
            .env("PATH", &path)
            .env("REEF_TOKEN", &token)
            .stdin(Stdio::piped())
            .stdout(Stdio::piped())
            .spawn()
        {
            Ok(child) => child,
            Err(err) => {
                eprintln!("start reefd: {err}");
                continue;
            }
        };
        {
            let mut stdin = reefd.stdin.lock().unwrap();
            if !reefd.quitting.load(Ordering::SeqCst) {
                *stdin = child.stdin.take();
            }
        }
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
            if let Err(err) = window.navigate(url.parse().expect("valid URL")) {
                eprintln!("navigate: {err}");
            }
        }
        match child.wait() {
            Ok(status) => eprintln!("reefd exited: {status}"),
            Err(err) => eprintln!("wait for reefd: {err}"),
        }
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

fn show_error(window: &WebviewWindow) {
    let script = r#"document.documentElement.innerHTML = '<head><title>Reef Bot</title></head><body style="font:16px system-ui;padding:48px"><h1>Reef Bot can’t start</h1><p>Its backend stopped 4 times in a minute. See ~/.reef/logs/reefd.log.</p></body>';"#;
    if let Err(err) = window.eval(script) {
        eprintln!("show error: {err}");
    }
}
