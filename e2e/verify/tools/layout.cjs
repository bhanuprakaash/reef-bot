// Looks at every screen for neighbours whose size or alignment depends on their content or state.
const { chromium } = require("@playwright/test");
const fs = require("node:fs");
const O = process.env.VERIFY_ORIGIN || "http://127.0.0.1:7801",
  S = `${process.env.VERIFY_OUT || "verify-out"}/layout/`;
fs.mkdirSync(S, { recursive: true });
const scan = () => {
  const root = document.querySelector("dialog[open]") || document.body;
  const out = [];
  const box = (e) => e.getBoundingClientRect();
  const vis = (e) => {
    const r = box(e);
    return r.width > 4 && r.height > 4 && getComputedStyle(e).visibility !== "hidden";
  };
  const nm = (e) =>
    (e.getAttribute("aria-label") || e.textContent || e.tagName)
      .trim()
      .replace(/\s+/g, " ")
      .slice(0, 46);
  const framed = (e) => {
    const s = getComputedStyle(e);
    return (
      (parseFloat(s.borderTopWidth) > 0 && s.borderTopColor !== "rgba(0, 0, 0, 0)") ||
      s.backgroundColor !== "rgba(0, 0, 0, 0)"
    );
  };
  for (const p of [root, ...root.querySelectorAll("*")]) {
    if (p.closest("svg") || !vis(p)) continue;
    const k = [...p.children].filter(
      (c) => c.tagName !== "svg" && vis(c) && getComputedStyle(c).position !== "absolute",
    );
    if (k.length < 2) continue;
    const same = k.filter((c) => c.tagName === k[0].tagName);
    const rowwise = k.filter((c, i) =>
      k.some(
        (d, j) =>
          i !== j && Math.min(box(c).bottom, box(d).bottom) - Math.max(box(c).top, box(d).top) > 8,
      ),
    );
    // side by side, framed
    const fr = rowwise.filter(framed);
    if (fr.length > 1) {
      const lines = {};
      for (const c of fr) {
        const t = Math.round(box(c).top / 12);
        lines[t] = [...(lines[t] ?? []), c];
      }
      for (const g of Object.values(lines)) {
        const h = g.map((c) => Math.round(box(c).height));
        if (g.length > 1 && Math.max(...h) - Math.min(...h) > 1)
          out.push({
            kind: "side by side, different heights",
            items: g.map((c, i) => `${nm(c)} = ${h[i]}px`),
          });
      }
    }
    // stacked list rows
    if (same.length > 2 && rowwise.length === 0 && !p.matches("[role=log] *")) {
      const h = same.map((c) => Math.round(box(c).height));
      if (Math.max(...h) - Math.min(...h) > 1 && Math.max(...h) < 120)
        out.push({
          kind: "rows of one list, different heights",
          items: same.map((c, i) => `${nm(c)} = ${h[i]}px`),
        });
    }
    // overflow: content wider than its box, or outside its parent
  }
  for (const e of root.querySelectorAll("button,a,span,p,h1,h2,h3,td,code")) {
    if (!vis(e) || e.closest("svg")) continue;
    const r = box(e);
    let a = e.parentElement;
    while (a && a !== root && getComputedStyle(a).overflowX === "visible") a = a.parentElement;
    if (a && a !== document.body) {
      const q = box(a);
      if (r.right > q.right + 1.5 && getComputedStyle(a).overflowX !== "auto")
        out.push({
          kind: "cut off by its box",
          items: [`${nm(e)} ends ${Math.round(r.right - q.right)}px past ${nm(a)}`],
        });
    }
    if (e.tagName === "BUTTON" && e.textContent.trim() && r.height > 0) {
      const _lh = parseFloat(getComputedStyle(e).lineHeight) || 18;
      const w = document.createRange();
      w.selectNodeContents(e);
      const _n = new Set([...w.getClientRects()].map((x) => Math.round(x.top / 6))).size;
      if (getComputedStyle(e).whiteSpace === "nowrap" && e.scrollWidth > e.clientWidth + 1)
        out.push({ kind: "button text cut", items: [nm(e)] });
    }
  }
  return out;
};
const LONG =
  "Quarterly infrastructure reliability review with every on-call team and their managers";
const NOSP = "Verylongunbrokenname".repeat(6);
(async () => {
  const b = await chromium.launch({ executablePath: process.env.CHROME });
  const res = [];
  const mk = async (w = 1280, h = 860) => {
    const p = await b.newPage({
      viewport: { width: w, height: h },
      deviceScaleFactor: 2,
      timezoneId: "Asia/Kolkata",
    });
    await p.goto(`${O}/?token=reef-verify`);
    return p;
  };
  const add = async (p, screen) => {
    await p.waitForTimeout(450);
    const f = await p.evaluate(scan);
    const s = `${S + screen.replace(/[^a-z0-9]+/gi, "-").toLowerCase()}.png`;
    await p.screenshot({ path: s, scale: "css" });
    const seen = new Set();
    for (const x of f) {
      const k = x.kind + x.items.join();
      if (seen.has(k)) continue;
      seen.add(k);
      res.push({ screen, ...x, shot: s });
    }
    console.log(`· ${screen}: ${seen.size}`);
  };
  let p = await mk();
  const post = (u, d) => p.request.post(`${O}/api/bots/1${u}`, { data: d });
  for (const [n, s, pa] of [
    [LONG, "weekdays 08:30", false],
    ["Short", "every 240m", false],
    [NOSP, "fridays 17:00", true],
  ])
    await post("/timers", { name: n, schedule: s, prompt: "Do it.", paused: pa, skills: [] });
  await post("/skills", {
    name: "a-skill-with-a-really-long-name-that-goes-on-and-on",
    description: `${LONG}. ${LONG}`,
    text: "x",
  });
  await post("/skills", { name: "b", description: "Short.", text: "x" });
  const conns = (sl, gh) => [
    { name: "slack", status: sl },
    { name: "github", ...gh },
  ];
  const G = {
    missing: { status: "missing" },
    signing: { status: "signing-in", code: "ABCD-1234", url: "https://github.com/login/device" },
    connected: { status: "connected", login: "a-really-long-github-login-name-here" },
    expired: { status: "needs-auth", login: "sam" },
    failed: {
      status: "failed",
      error:
        "Couldn't read the token from the Mac's keychain: the user name or passphrase you entered is not correct.",
    },
  };
  for (const sl of ["connected", "needs-auth", "missing", "failed"])
    for (const [g, v] of Object.entries(G)) {
      if (sl !== "connected" && !["missing", "connected"].includes(g)) continue;
      await p.route("**/api/connections", (r) => r.fulfill({ json: conns(sl, v) }));
      await p.route("**/api/connections/refresh", (r) => r.fulfill({ json: conns(sl, v) }));
      await p.goto(`${O}/bots/1/profile?tab=Connections`);
      await p.getByRole("region", { name: "GitHub" }).waitFor();
      await add(p, `profile connections slack ${sl} github ${g}`);
      await p.goto(`${O}/bots/1`);
      await p.getByRole("button", { name: "Settings" }).click();
      await p.getByRole("dialog").getByRole("button", { name: "Connections" }).click();
      await p.getByRole("region", { name: "GitHub" }).waitFor();
      await add(p, `settings connections slack ${sl} github ${g}`);
      await p.unroute("**/api/connections");
      await p.unroute("**/api/connections/refresh");
    }
  await p.request.patch(`${O}/api/bots/1`, {
    data: { connections: ["slack", "github", "github:code"] },
  });
  await p.route("**/api/connections", (r) => r.fulfill({ json: conns("connected", G.connected) }));
  await p.goto(`${O}/bots/1/profile?tab=Connections`);
  await p.getByRole("region", { name: "GitHub" }).waitFor();
  await add(p, "profile connections github switched on");
  await p.unroute("**/api/connections");
  for (const t of ["General", "Memory", "Skills", "Artifacts"]) {
    await p.goto(`${O}/bots/1/profile?tab=${t}`);
    await p.getByRole("tab", { name: t }).waitFor();
    await add(p, `profile ${t}`);
  }
  for (const [l, _c] of [
    ["Off", "off"],
    ["Explore only", "explore"],
    ["Code and explore", "code"],
  ]) {
    await p.goto(`${O}/bots/1/profile`);
    await p.getByRole("radio", { name: l, exact: true }).click();
    await p.waitForTimeout(500);
    const y = await p.getByRole("switch", { name: "Web" }).boundingBox();
    console.log("  Web switch y with Coding", l, Math.round(y.y));
  }
  await p.goto(`${O}/bots/1`);
  await p.getByText("Tell Sam").waitFor();
  await add(p, "chat");
  await p.getByRole("button", { name: "Show side panel" }).click();
  await add(p, "side panel");
  const as = p.getByRole("complementary");
  await as.getByRole("button", { name: /View all jobs/ }).click();
  await as.getByText("Wait on the fake clock").waitFor();
  await add(p, "all jobs");
  await p.goto(`${O}/bots/4`);
  await p.getByRole("region", { name: /Question/ }).waitFor();
  await add(p, "setup question");
  for (const n of ["General", "Claude", "Reef agent", "Shared memory", "Usage"]) {
    await p.goto(`${O}/bots/1`);
    await p.getByRole("button", { name: "Settings" }).click();
    await p.getByRole("dialog").getByRole("button", { name: n, exact: true }).click();
    await add(p, `settings ${n}`);
  }
  // dialog height by state
  await p.goto(`${O}/bots/1`);
  await p.getByRole("button", { name: "Show side panel" }).click();
  await as.getByRole("button", { name: "New routine" }).click();
  const d = p.getByRole("dialog");
  const H = async () => {
    await p.waitForTimeout(250);
    const r = await d.boundingBox();
    return `${Math.round(r.y)} top, ${Math.round(r.height)} high`;
  };
  for (const r of ["Daily", "Weekdays", "Weekly", "Every"]) {
    await d.getByRole("radio", { name: r }).click();
    console.log("  new routine dialog,", `${r}:`, await H());
  }
  await add(p, "routine dialog every");
  await p.keyboard.press("Escape");
  await p.goto(`${O}/bots/1/artifacts/job-hunt.md`);
  await add(p, "artifact dialog");
  await p.keyboard.press("Escape");
  await p.getByRole("button", { name: "New bot" }).click();
  console.log("  new bot dialog, no name:", await H());
  await d.getByRole("textbox", { name: "Name" }).fill("Zed");
  console.log("  new bot dialog, a name typed:", await H());
  await p.keyboard.press("Escape");
  await p.close();
  p = await mk(960, 640);
  for (const [n, u] of [
    ["chat 960", "/bots/1"],
    ["profile Connections 960", "/bots/1/profile?tab=Connections"],
    ["profile Artifacts 960", "/bots/1/profile?tab=Artifacts"],
    ["artifact page 960", "/bots/1/artifacts/job-hunt.md"],
  ]) {
    await p.goto(O + u);
    await p.waitForTimeout(600);
    await add(p, n);
  }
  await p.goto(`${O}/bots/1`);
  await p.getByRole("button", { name: "Show side panel" }).click();
  await add(p, "side panel 960");
  fs.writeFileSync(`${S}layout.json`, JSON.stringify(res, null, 1));
  for (const r of res)
    console.log(`\n[${r.screen}] ${r.kind}\n   ${r.items.slice(0, 9).join("\n   ")}`);
  await b.close();
})();
