#!/usr/bin/env node
// The AI tester's only way to the app. Set by tester_test.go: DRIVER, LAUNCH, APP_BIN, OUT, DEADLINE.
import { execFileSync as run, spawnSync } from "node:child_process";
import { appendFileSync, existsSync, mkdirSync, readFileSync, readdirSync, writeFileSync } from "node:fs";

const { DRIVER, LAUNCH, APP_BIN, OUT, DEADLINE, STARTED } = process.env;
const [cmd, ...args] = process.argv.slice(2);
const say = (s) => console.log(s);
const sleep = (ms) => Atomics.wait(new Int32Array(new SharedArrayBuffer(4)), 0, 0, ms);
const at = () => {
  const s = Math.round((Date.now() - Number(STARTED)) / 1000);
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, "0")}`;
};
mkdirSync("shots", { recursive: true });
appendFileSync(`${OUT}/steps.txt`, `${at()} ${cmd} ${args.join(" ")}\n`);

if (cmd === "note") {
  const last = readdirSync("shots").sort().at(-1) ?? "none";
  appendFileSync(`${OUT}/notes.md`, `\n## ${at()} (picture ${last})\n\n${args.join(" ")}\n`);
  say("noted");
  process.exit(0);
}
if (existsSync(`${OUT}/over`) || Date.now() > Number(DEADLINE)) {
  say("The session is over: you can't use the app any more. Note anything you haven't noted yet, then stop.");
  process.exit(0);
}

const pid = () => {
  const line = run("ps", ["-axww", "-o", "pid=,command="]).toString().split("\n")
    .find((l) => l.trim().replace(/^\d+ /, "").startsWith(APP_BIN));
  return line?.trim().split(" ")[0];
};
const drive = (...a) => {
  const p = pid();
  if (!p) return fail("Reef isn't running. Open it with: ./app open");
  const r = spawnSync(DRIVER, [p, ...a.map(String)], { maxBuffer: 1 << 26 });
  if (r.status !== 0) fail(`that didn't work: ${r.stderr.toString().trim()}`);
  return r.stdout.toString();
};
function fail(why) {
  say(why);
  process.exit(0);
}
const tree = () => drive("tree").split("\n").filter(Boolean).map((l) => JSON.parse(l));
const name = (e) => e.title || e.description || e.subrole.slice(2);
const shown = (e) => e.w > 0 && e.h > 0 && (name(e) || e.value || /Button|TextField|TextArea|CheckBox|PopUp|Link|Slider/.test(e.role));

function look() {
  const all = tree().filter(shown);
  const file = `shots/${String(readdirSync("shots").length + 1).padStart(3, "0")}.png`;
  run("/usr/sbin/screencapture", ["-x", file]);
  writeFileSync(`${OUT}/last.json`, JSON.stringify(all));
  if (!all.length) say("Reef has no window open.");
  all.forEach((e, i) => say(`${i} ${e.role.slice(2)} ${JSON.stringify(name(e))}${e.value && e.value !== name(e) ? ` = ${JSON.stringify(e.value.slice(0, 600))}` : ""}${e.enabled ? "" : " (disabled)"}${e.focused ? " (focused)" : ""}`));
  say(`picture: ${file}`);
}

const keys = { return: 36, tab: 48, escape: 53, space: 49, delete: 51, left: 123, right: 124, down: 125, up: 126, a: 0, c: 8, v: 9, z: 6, n: 45, w: 13, q: 12, comma: 43 };
switch (cmd) {
  case "look":
    break;
  case "click":
  case "doubleclick": {
    const e = JSON.parse(readFileSync(`${OUT}/last.json`))[Number(args[0])];
    if (!e) fail(`there is no ${args[0]} in the last look`);
    const same = (x) => x.path === e.path && x.role === e.role && name(x) === name(e);
    if (!tree().some(same)) fail("the window has changed since the last look: look again");
    drive("reveal", e.path);
    sleep(300);
    const now = tree().find(same);
    if (!now) fail("it went away while scrolling to it: look again");
    for (let i = 0; i < (cmd === "click" ? 1 : 2); i++) drive("click", now.x + now.w / 2, now.y + now.h / 2);
    break;
  }
  case "type":
    drive("type", args.join(" "));
    break;
  case "key": {
    const code = keys[args[0]];
    if (code === undefined) fail(`keys: ${Object.keys(keys).join(" ")}`);
    drive("key", code, ...(["cmd", "shift"].includes(args[1]) ? [args[1]] : []));
    break;
  }
  case "menubar":
    drive("tray", args.join(" "));
    break;
  case "wait":
    sleep(Math.min(Number(args[0]) || 5, 60) * 1000);
    break;
  case "open":
    run("/bin/sh", [LAUNCH]);
    sleep(4000);
    break;
  default:
    fail("commands: look, click <n>, doubleclick <n>, type <text>, key <name> [cmd|shift], menubar <item>, wait <seconds>, open, note <text>");
}
if (cmd !== "look" && cmd !== "wait") sleep(900);
if (!pid()) fail("Reef isn't running now. Open it with: ./app open");
look();
