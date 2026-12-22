import { c, check, css, one, origin, out, settle, size, test } from "./kit";

// Run against a server started with VERIFY_SEED=firstrun.
const R = "First run";
const claude = (o: object) =>
  JSON.stringify({
    path: "/opt/homebrew/bin/claude",
    version: "2.1.340",
    minimum: "2.1.332",
    signedIn: true,
    method: "subscription",
    problem: "",
    fix: "",
    error: "",
    ...o,
  });
test("first run", async ({ page, app }) => {
  await app();
  const shot = (n: string) => page.screenshot({ path: `${out}/shots/${n}.png` });
  const next = page.getByRole("button", { name: "Continue" });
  await next.waitFor();
  await settle(page);
  await shot("firstrun-name");
  await check(
    "FR-01",
    "First run: name",
    "empty",
    "'Welcome to Reef Bot' 20/500, a 40px field, Continue off",
    R,
    ["20px", "500", 40, true],
    async () => [
      ...(await css(
        page.getByRole("heading", { name: "Welcome to Reef Bot" }),
        "font-size",
        "font-weight",
      )),
      (await size(page.getByRole("textbox", { name: "Your name" })))[1],
      await next.isDisabled(),
    ],
  );
  await check(
    "CT-41",
    "Primary button",
    "disabled",
    "s2 with ink-off text",
    "Tokens and states",
    [c.s2, c.off],
    () => css(next, "background-color", "color"),
  );
  await check(
    "FR-02",
    "First run: name",
    "boundary",
    "Only spaces keeps Continue off",
    R,
    true,
    async () => {
      await page.getByRole("textbox", { name: "Your name" }).fill("  ");
      return next.isDisabled();
    },
  );
  await page.getByRole("textbox", { name: "Your name" }).fill("Sam");
  const states: [string, object, string, string][] = [
    [
      "Too old",
      { problem: "old", version: "2.1.300", fix: "claude update" },
      "2.1.300 found; needs 2.1.332 or newer",
      c.needsYou,
    ],
    [
      "Not installed",
      {
        problem: "missing",
        path: "",
        version: "",
        signedIn: false,
        fix: "npm install -g @anthropic-ai/claude-code",
      },
      "No claude on your PATH",
      c.failed,
    ],
    [
      "Signed out",
      { problem: "signed-out", signedIn: false, fix: "claude /login" },
      "Installed, not signed in",
      c.needsYou,
    ],
    ["Ready", {}, "Signed in · subscription", c.done],
  ];
  let cur: object = states[0][1];
  await page.route("**/api/claude", (r) =>
    r.fulfill({ contentType: "application/json", body: claude(cur) }),
  );
  await page.route("**/api/claude/refresh", (r) =>
    r.fulfill({ contentType: "application/json", body: claude(cur) }),
  );
  await next.click();
  await page.getByRole("heading", { name: "Connect Claude" }).waitFor();
  let i = 2;
  for (const [word, state, line, col] of states) {
    cur = state;
    await page.getByRole("button", { name: "Check again" }).click();
    await page.getByText(word, { exact: true }).waitFor();
    await settle(page);
    await shot(`firstrun-claude-${word.replace(" ", "-").toLowerCase()}`);
    await check(
      `FR-0${++i}`,
      "First run: Claude",
      word.toLowerCase(),
      `The row says '${line}' with a ${word} pill in its colour`,
      R,
      [1, col],
      async () => [
        await page.getByText(line).count(),
        await one(page.getByText(word, { exact: true }), "color"),
      ],
    );
    await check(
      `FR-${i + 5}`,
      "First run: Claude",
      word.toLowerCase(),
      "Continue is on only when Claude works",
      R,
      word !== "Ready",
      () => next.isDisabled(),
    );
  }
  await next.click();
  await page.getByRole("heading", { name: "Your first bot" }).waitFor();
  await settle(page);
  await shot("firstrun-bot");
  await check(
    "FR-12",
    "First run: bot",
    "default",
    "The first bot is Catch-up, with 'Create Catch-up'",
    R,
    1,
    () => page.getByRole("button", { name: "Create Catch-up" }).count(),
  );
  await page.unroute("**/api/claude");
  await page.unroute("**/api/claude/refresh");
  await page.getByRole("button", { name: /Open Reef|Create Catch-up/ }).click();
  await check(
    "FR-13",
    "First run",
    "done",
    "It ends in the first bot's chat",
    R,
    true,
    async () => {
      await page.getByRole("log").waitFor({ timeout: 15000 });
      return /\/bots\/\d+$/.test(page.url());
    },
  );
  await page.route("**/api/claude", (r) =>
    r.fulfill({
      contentType: "application/json",
      body: claude({ problem: "old", version: "2.1.300", fix: "claude update" }),
    }),
  );
  await page.reload();
  const P = "Claude problems";
  const b = page.getByRole("alert").filter({ hasText: "Bots are paused" });
  await b.waitFor();
  await settle(page);
  await shot("claude-banner");
  await check(
    "CP-01",
    "Claude banner",
    "too old",
    "'Bots are paused: Claude Code is too old.' 13px, radius 12, a 28px Check again",
    P,
    ["13px", "12px", 28],
    async () => [
      ...(await css(b, "font-size", "border-top-left-radius")),
      (await size(b.getByRole("button", { name: "Check again" })))[1],
    ],
  );
  await check(
    "CP-02",
    "Composer",
    "paused",
    "The composer says why: 'Bots are paused until Claude Code works'",
    P,
    "Bots are paused until Claude Code works",
    () => page.getByRole("textbox", { name: /^Message/ }).getAttribute("placeholder"),
  );
  await page.getByRole("button", { name: "Settings" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "Claude", exact: true }).click();
  await settle(page);
  await shot("claude-page-old");
  await check(
    "CP-03",
    "Settings: Claude",
    "too old",
    "A 'Needs you' pill and the version in the needs-you colour",
    P,
    [c.needsYou, c.needsYou],
    async () => [
      await one(page.getByRole("dialog").getByText("Needs you"), "color"),
      await one(page.getByRole("dialog").getByText("2.1.300", { exact: true }), "color"),
    ],
  );
  await page.unroute("**/api/claude");
});
test("no session and no bots", async ({ page, context }) => {
  await page.setViewportSize({ width: 1280, height: 860 });
  await context.clearCookies();
  await page.goto(origin);
  await page.waitForTimeout(800);
  await page.screenshot({ path: `${out}/shots/no-session.png` });
  await check(
    "ER-05",
    "Window",
    "no session",
    "A page with no session says how to get in",
    "No board",
    1,
    () => page.getByRole("heading", { name: "Open Reef from the app" }).count(),
  );
  await page.goto(`${origin}/?token=reef-verify`);
  const bots = await (await page.request.get(`${origin}/api/bots`)).json();
  for (const b of bots) await page.request.delete(`${origin}/api/bots/${b.id}`);
  await page.goto(origin);
  await page.getByText("No bots yet").waitFor();
  await page.screenshot({ path: `${out}/shots/no-bots.png` });
  await check(
    "EM-01",
    "Window",
    "no bots",
    "'No bots yet' 16/500, 'A bot does one job for you, in its own chat.' 13px ink-2, a primary New bot",
    "Empty states",
    ["16px", "500", "13px", c.ink2, c.ink1],
    async () => [
      ...(await css(
        page.getByRole("heading", { name: "No bots yet" }),
        "font-size",
        "font-weight",
      )),
      ...(await css(
        page.getByText("A bot does one job for you, in its own chat."),
        "font-size",
        "color",
      )),
      await one(page.getByRole("button", { name: "New bot" }), "background-color"),
    ],
  );
});
