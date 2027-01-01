// Reads and uses an app's window as a person does: through macOS accessibility, with real mouse and
// key events. backend/e2e/window_test.go builds and calls it, once per step.
//   driver <pid> tree                 the windows' elements, a JSON line each
//   driver <pid> front                whether the app is the one in front
//   driver <pid> reveal <path>        scrolls an element of the tree into view
//   driver <pid> tray <item>          picks an item of the app's menu bar icon
//   driver <pid> click <x> <y>
//   driver <pid> type <text>
//   driver <pid> key <code> [cmd|shift]
//   driver 0 record <file>            films the screen until its input closes; prints a line once it does
import AVFoundation
import AppKit
import ApplicationServices

let args = CommandLine.arguments
let app = AXUIElementCreateApplication(pid_t(args[1])!)

func attr(_ e: AXUIElement, _ name: String) -> CFTypeRef? {
  var v: CFTypeRef?
  return AXUIElementCopyAttributeValue(e, name as CFString, &v) == .success ? v : nil
}
func text(_ e: AXUIElement, _ name: String) -> String { attr(e, name) as? String ?? "" }
func children(_ e: AXUIElement, _ name: String = "AXChildren") -> [AXUIElement] {
  attr(e, name) as? [AXUIElement] ?? []
}
func frame(_ e: AXUIElement) -> CGRect {
  var p = CGPoint.zero, s = CGSize.zero
  if let v = attr(e, "AXPosition") { AXValueGetValue(v as! AXValue, .cgPoint, &p) }
  if let v = attr(e, "AXSize") { AXValueGetValue(v as! AXValue, .cgSize, &s) }
  return CGRect(origin: p, size: s)
}
func fail(_ why: String) -> Never {
  FileHandle.standardError.write(Data((why + "\n").utf8))
  exit(1)
}

final class Started: NSObject, AVCaptureFileOutputRecordingDelegate {
  func fileOutput(_: AVCaptureFileOutput, didStartRecordingTo _: URL, from _: [AVCaptureConnection]) {
    print("recording")
    fflush(stdout)
  }
  func fileOutput(_: AVCaptureFileOutput, didFinishRecordingTo _: URL, from _: [AVCaptureConnection], error: Error?) {
    fail("record: \(String(describing: error))")
  }
}

// Without flags of its own an event takes those of the last chord: Cmd+Q would make the next click a
// Cmd+click.
func post(_ e: CGEvent?, _ flags: CGEventFlags = []) {
  e?.flags = flags
  e?.post(tap: .cghidEventTap)
  usleep(20_000)
}
func click(_ p: CGPoint) {
  for t in [CGEventType.mouseMoved, .leftMouseDown, .leftMouseUp] {
    post(CGEvent(mouseEventSource: nil, mouseType: t, mouseCursorPosition: p, mouseButton: .left))
  }
}

func tree(_ e: AXUIElement, _ path: String) {
  let f = frame(e)
  let value = attr(e, "AXValue")
  let node: [String: Any] = [
    "path": path, "role": text(e, "AXRole"), "subrole": text(e, "AXSubrole"),
    "title": text(e, "AXTitle"), "description": text(e, "AXDescription"),
    "value": value as? String ?? (value as? NSNumber)?.stringValue ?? "",
    "enabled": attr(e, "AXEnabled") as? Bool ?? true,
    "focused": attr(e, "AXFocused") as? Bool ?? false,
    "x": f.minX, "y": f.minY, "w": f.width, "h": f.height,
  ]
  print(String(decoding: try! JSONSerialization.data(withJSONObject: node), as: UTF8.self))
  for (i, c) in children(e).enumerated() { tree(c, "\(path).\(i)") }
}

switch args[2] {
case "tree":
  for (i, w) in children(app, "AXWindows").enumerated() { tree(w, "\(i)") }
case "front":
  print(attr(app, "AXFrontmost") as? Bool ?? false)
case "reveal":
  let path = args[3].split(separator: ".").map { Int($0)! }
  var level = children(app, "AXWindows")
  var hit: AXUIElement?
  for i in path {
    guard i < level.count else { fail("the element is gone") }
    hit = level[i]
    level = children(level[i])
  }
  AXUIElementPerformAction(hit!, "AXScrollToVisible" as CFString)
case "tray":
  guard let bar = attr(app, "AXExtrasMenuBar"), let icon = children(bar as! AXUIElement).first else {
    fail("no menu bar icon")
  }
  for tries in 0..<100 {
    // A click can come before macOS has the menu ready; one on an open menu would close it.
    if tries % 20 == 0 { click(CGPoint(x: frame(icon).midX, y: frame(icon).midY)) }
    let items = children(icon).flatMap { children($0) }
    if let item = items.first(where: { text($0, "AXTitle") == args[3] }), frame(item).width > 0 {
      click(CGPoint(x: frame(item).midX, y: frame(item).midY))
      exit(0)
    }
    usleep(100_000)
  }
  fail("the menu bar icon has no \(args[3])")
case "click":
  click(CGPoint(x: Double(args[3])!, y: Double(args[4])!))
case "type":
  for ch in args[3] {
    var units = Array(String(ch).utf16)
    for down in [true, false] {
      let e = CGEvent(keyboardEventSource: nil, virtualKey: 0, keyDown: down)
      e?.keyboardSetUnicodeString(stringLength: units.count, unicodeString: &units)
      post(e)
    }
  }
case "key":
  let held: CGEventFlags = args.count < 5 ? [] : args[4] == "cmd" ? .maskCommand : .maskShift
  for down in [true, false] {
    post(CGEvent(keyboardEventSource: nil, virtualKey: CGKeyCode(args[3])!, keyDown: down), held)
  }
case "record":
  let session = AVCaptureSession()
  let input = AVCaptureScreenInput(displayID: CGMainDisplayID())!
  input.minFrameDuration = CMTime(value: 1, timescale: 15)
  session.addInput(input)
  let file = AVCaptureMovieFileOutput()
  // The file can be played up to its last whole second however this program ends. screencapture's is
  // lost when it doesn't stop in time, which a slow Mac made common.
  file.movieFragmentInterval = CMTime(value: 1, timescale: 1)
  session.addOutput(file)
  session.startRunning()
  let started = Started()
  file.startRecording(to: URL(fileURLWithPath: args[3]), recordingDelegate: started)
  while readLine() != nil {}
  sleep(2)
default:
  fail("unknown command \(args[2])")
}
