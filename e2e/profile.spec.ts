import type { Locator, Page } from "@playwright/test";
import { expect, pressTab, type Reef, test } from "./fixtures";

// backend/e2e/ui_test.go scripts each flow (owner named Sam, the seeded Reef bot
// open, no model). profile.7 finds loops.md and done.md in Reef's memory folder. A flow makes its
// bots, skills and routines through the API, with the page's own cookie.
test.use({ viewport: { width: 1440, height: 900 } });

const profileUrl = /\/bots\/\d+\/profile$/;
const described = "Writes Sam's weekly status update.";

async function open(page: Page, reef: Reef) {
  await page.goto(reef.url);
  await expect(page.getByRole("textbox", { name: "Message" })).toBeVisible();
}

async function makeBot(page: Page, reef: Reef, data: Record<string, string>): Promise<number> {
  const res = await page.request.post(reef.api("/api/bots"), { data });
  expect(res.status()).toBe(201);
  return (await res.json()).id;
}

async function botId(page: Page, reef: Reef, name = "Reef"): Promise<number> {
  const bots: { id: number; name: string }[] = await (
    await page.request.get(reef.api("/api/bots"))
  ).json();
  return bots.filter((b) => b.name === name)[0].id;
}

async function bot(page: Page, reef: Reef, id: number) {
  const bots = await (await page.request.get(reef.api("/api/bots"))).json();
  return bots.find((b: { id: number }) => b.id === id);
}

// toProfile opens a bot's profile page the way the owner does and gives the tab's panel.
async function toProfile(page: Page, name = "Reef", tab = "General"): Promise<Locator> {
  await page.getByRole("link", { name: `Open ${name}'s profile` }).click();
  await expect(page).toHaveURL(profileUrl);
  await page.getByRole("tab", { name: tab }).click();
  return page.getByRole("tabpanel");
}

test("profile.1 the island, the side panel's header and a row's Open profile open the profile page; a reload stays on it; Back and Escape return to the chat", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const id = await botId(page, reef);
  const chat = new RegExp(`/bots/${id}$`);
  const heading = page.getByRole("heading", { name: "Reef", level: 1 });

  await toProfile(page);
  await expect(heading).toBeVisible();
  await page.reload();
  await expect(page).toHaveURL(profileUrl);
  await expect(heading).toBeVisible();
  await page.getByRole("link", { name: "Back to chat" }).click();
  await expect(page).toHaveURL(chat);
  await expect(page.getByRole("textbox", { name: "Message" })).toBeVisible();

  await page.getByRole("button", { name: "Show side panel" }).click();
  const panel = page.getByRole("complementary", { name: "Reef's work" });
  await panel.getByRole("link", { name: "Reef, view profile" }).click();
  await expect(page).toHaveURL(profileUrl);
  await expect(heading).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(page).toHaveURL(chat);
  await expect(panel).toBeVisible();

  const row = page
    .getByRole("navigation", { name: "Bots" })
    .getByRole("link")
    .filter({ hasText: /^Reef/ });
  await row.hover();
  await page.getByRole("button", { name: "More for Reef", exact: true }).click();
  await page.getByRole("menuitem", { name: "Open profile" }).click();
  await expect(page).toHaveURL(profileUrl);

  // Escape closes a row's menu, a dialog, or ends editing, and stays on the page.
  await row.click({ button: "right" });
  await expect(page.getByRole("menu")).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(page.getByRole("menu")).toBeHidden();
  await expect(page).toHaveURL(profileUrl);
  await page.getByRole("button", { name: "Change look" }).click();
  const dialog = page.getByRole("dialog", { name: "Change look" });
  await expect(dialog).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
  await expect(page).toHaveURL(profileUrl);
  await page.getByRole("button", { name: "Edit" }).click();
  await expect(page.getByRole("textbox", { name: "Job and voice" })).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(page.getByRole("textbox", { name: "Job and voice" })).toHaveCount(0);
  await expect(page).toHaveURL(profileUrl);
  await page.keyboard.press("Escape");
  await expect(page).toHaveURL(chat);
});

test("profile.3 the tabs are General, Connections, Memory, Skills and Artifacts, 40 px with one underline under the active tab; there is no Lately, thinking status or Open chat", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await toProfile(page);
  const bar = page.getByRole("tablist", { name: "Profile sections" });
  const tabs = bar.getByRole("tab");
  await expect(tabs).toHaveText(["General", "Connections", "Memory", "Skills", "Artifacts"]);
  await expect(bar).toHaveCSS("border-bottom-color", "rgb(31, 31, 31)");
  await expect(bar).toHaveCSS("border-bottom-width", "1px");
  const underline = page.locator("[data-underline]");
  await expect(underline).toHaveCount(1);
  await expect(underline).toHaveCSS("background-color", "rgb(237, 237, 237)");

  for (const name of ["General", "Connections", "Memory", "Skills", "Artifacts"]) {
    const tab = bar.getByRole("tab", { name });
    await tab.click();
    await expect(tab).toHaveAttribute("aria-selected", "true");
    await expect(tab).toHaveCSS("font-size", "13px");
    await expect(tab).toHaveCSS("color", "rgb(237, 237, 237)");
    // The underline slides to the tab (#115); measure it once there.
    await underline.evaluate((el) => Promise.all(el.getAnimations().map((x) => x.finished)));
    const t = await tab.boundingBox();
    const u = await underline.boundingBox();
    expect(t?.height).toBe(40);
    expect(u?.height).toBe(2);
    expect(u?.x).toBeCloseTo(t?.x ?? 0, 0);
    expect(u?.width).toBeCloseTo(t?.width ?? 0, 0);
    // The underline sits on the bar's own line.
    expect((u?.y ?? 0) + (u?.height ?? 0)).toBe((t?.y ?? 0) + (t?.height ?? 0) + 1);
    await expect(page.getByRole("tabpanel")).toBeVisible();
    await expect(page.getByText(/Lately|Open chat|Thinking/)).toHaveCount(0);
    await expect(page.getByRole("button", { name: /Open chat/ })).toHaveCount(0);
    await expect(page.getByRole("link", { name: /Open chat/ })).toHaveCount(0);
  }
});

test("profile.12 the profile's header is one row, the creature at 40 px, the name with Rename, and Change look, with no cover", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await toProfile(page);
  const profile = page.getByRole("region", { name: "Reef's profile" });
  const name = profile.getByRole("heading", { name: "Reef", level: 1 });
  await expect(name).toHaveCSS("font-size", "20px");
  const parts = [
    profile.getByRole("img", { name: "Jellyfish, idle" }),
    name,
    profile.getByRole("button", { name: "Rename" }),
    profile.getByRole("button", { name: "Change look" }),
  ];
  const boxes = await Promise.all(parts.map((p) => p.boundingBox()));
  expect([boxes[0]?.width, boxes[0]?.height]).toEqual([40, 40]);
  for (const [i, box] of boxes.entries()) {
    if (!box) throw new Error(`part ${i} has no box`);
    expect(box.y + box.height / 2).toBeCloseTo((boxes[0]?.y ?? 0) + 20, 0);
    if (i > 0) expect(box.x).toBeGreaterThan(boxes[i - 1]?.x ?? 0);
  }
  await expect(profile.locator('[style*="gradient"]')).toHaveCount(0);
  await page.screenshot({ path: "test-results/profile-header.png" });
});

test("profile.5 General has Job and voice with Edit, then Model, Effort, Time zone, Coding and Web search in one label column, then Delete; each saves", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const id = await botId(page, reef);
  const set = await page.request.patch(reef.api(`/api/bots/${id}`), {
    data: { persona: "Keeps the tide table." },
  });
  expect(set.ok()).toBe(true);
  await page.reload();
  const panel = await toProfile(page);

  const text = panel.getByText("Keeps the tide table.");
  await expect(text).toBeVisible();
  await expect(text).toHaveCSS("font-size", "14px");
  await expect(text).toHaveCSS("line-height", "23.1px");

  const label = (name: string) => panel.getByText(name, { exact: true });
  const controls = [
    panel.getByRole("button", { name: /^Model: / }),
    panel.getByRole("radiogroup", { name: "Effort" }),
    panel.getByRole("combobox", { name: "Time zone" }),
    panel.getByRole("radiogroup", { name: "Coding" }),
    panel.getByRole("switch", { name: "Web search" }),
  ];
  const lefts = await Promise.all(
    [...controls, ...["Model", "Effort", "Time zone", "Coding", "Web search"].map(label)].map(
      async (l) => {
        const box = await l.boundingBox();
        return box?.x ?? Number.NaN;
      },
    ),
  );
  const [model, effort, zone, choice, web, ...labels] = lefts;
  expect(new Set(labels.map(Math.round)).size).toBe(1);
  for (const x of [model, effort, zone, choice, web]) expect(x - labels[0]).toBeCloseTo(120, 0);
  for (const name of ["Model", "Effort", "Time zone", "Coding", "Web search"]) {
    await expect(label(name)).toHaveCSS("font-size", "13px");
    await expect(label(name)).toHaveCSS("color", "rgb(163, 163, 168)");
  }
  await expect(panel.locator("p")).toHaveText(["Keeps the tide table."]);
  await expect(controls[3]).toHaveAccessibleDescription(
    "This bot can't start code or explore jobs.",
  );
  await expect(controls[4]).toHaveAccessibleDescription(/^It can search the web in its runs/);

  // Delete: below a hairline, in the delete red.
  const del = panel.getByRole("button", { name: "Delete Reef" });
  await expect(del).toHaveCSS("color", "rgb(241, 154, 157)");
  const rule = await del.evaluate((el) => {
    const bar = el.parentElement;
    return bar ? getComputedStyle(bar).borderTopColor : "";
  });
  expect(rule).toBe("rgb(31, 31, 31)");
  const coding = await controls[4].boundingBox();
  expect((await del.boundingBox())?.y).toBeGreaterThan((coding?.y ?? 0) + (coding?.height ?? 0));
  await page.screenshot({ path: "test-results/profile-general.png" });

  // The persona saves 500 ms after typing stops, and on blur.
  const patches: { at: number; body: Record<string, string> }[] = [];
  page.on("request", (req) => {
    if (req.method() === "PATCH" && req.url().includes(`/api/bots/${id}`)) {
      patches.push({ at: Date.now(), body: req.postDataJSON() });
    }
  });
  await panel.getByRole("button", { name: "Edit" }).click();
  const field = panel.getByRole("textbox", { name: "Job and voice" });
  await expect(field).toBeFocused();
  await field.selectText();
  await field.pressSequentially("Keeps the tide", { delay: 120 });
  const lastKeyAt = Date.now();
  await field.press("s");
  expect(patches).toHaveLength(0);
  await expect.poll(() => patches.length).toBe(1);
  expect(patches[0].at - lastKeyAt).toBeGreaterThanOrEqual(480);
  expect(patches[0].body).toEqual({ persona: "Keeps the tides" });
  await field.pressSequentially(" and the moon.");
  const blurredAt = Date.now();
  await field.blur();
  await expect.poll(() => patches.length).toBe(2);
  expect(patches[1].at - blurredAt).toBeLessThan(300);
  expect(patches[1].body).toEqual({ persona: "Keeps the tides and the moon." });
  await expect(field).toBeVisible();
  await panel.getByRole("button", { name: "Done" }).click();
  await expect(field).toHaveCount(0);
  await expect(panel.getByText("Keeps the tides and the moon.")).toBeVisible();

  // The choices save at once.
  await panel.getByRole("button", { name: "Model: Sonnet" }).click();
  await panel.getByRole("menuitemradio", { name: "Opus" }).click();
  await panel
    .getByRole("radiogroup", { name: "Effort" })
    .getByRole("radio", { name: "High" })
    .click();
  await panel.getByRole("combobox", { name: "Time zone" }).selectOption("Pacific/Auckland");
  const codingChoice = panel.getByRole("radiogroup", { name: "Coding" });
  await codingChoice.getByRole("radio", { name: "Explore only" }).click();
  await expect(codingChoice).toHaveAccessibleDescription(
    "It can ask questions about a repo. It changes nothing.",
  );
  const webSwitch = panel.getByRole("switch", { name: "Web search" });
  await expect(webSwitch).toHaveAttribute("aria-checked", "false");
  await webSwitch.click();
  await expect(webSwitch).toHaveAttribute("aria-checked", "true");
  await expect
    .poll(async () => {
      const b = await bot(page, reef, id);
      return [b.persona, b.model, b.effort, b.timezone, b.coding];
    })
    .toEqual(["Keeps the tides and the moon.", "opus", "high", "Pacific/Auckland", "explore"]);
  await page.reload();
  expect((await bot(page, reef, id)).web).toBe(true);
  const after = page.getByRole("tabpanel");
  await expect(after.getByText("Keeps the tides and the moon.")).toBeVisible();
  await expect(after.getByRole("button", { name: "Model: Opus" })).toBeVisible();
  await expect(after.getByRole("radio", { name: "High" })).toBeChecked();
  await expect(after.getByRole("combobox", { name: "Time zone" })).toHaveValue("Pacific/Auckland");
  await expect(after.getByRole("radio", { name: "Explore only" })).toBeChecked();
  await expect(after.getByRole("switch", { name: "Web search" })).toHaveAttribute(
    "aria-checked",
    "true",
  );
});

test("profile.6 Skills lists the skills with the routines that use each; + New skill opens an empty dialog that writes nothing until Create; with none it says No skills yet", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const id = await botId(page, reef);
  const make = async (name: string, description: string) => {
    const res = await page.request.post(reef.api(`/api/bots/${id}/skills`), {
      data: { name, description, text: "Three bullets." },
    });
    expect(res.status()).toBe(201);
  };
  await make("status-update", described);
  await make("delegate-code", "When to start a job, and the brief.");
  const routine = await page.request.post(reef.api(`/api/bots/${id}/timers`), {
    data: {
      name: "Morning brief",
      schedule: "weekdays 08:30",
      prompt: "Read #eng since the last brief.",
      paused: false,
      skills: ["status-update"],
    },
  });
  expect(routine.status()).toBe(201);
  const skills = async (): Promise<string[]> =>
    page.evaluate(
      (bot) =>
        new Promise<string[]>((resolve) => {
          const events = new EventSource(`/api/bots/${bot}/stream`);
          events.addEventListener("snapshot", (e) => {
            events.close();
            resolve(JSON.parse(e.data).skills.map((s: { name: string }) => s.name));
          });
        }),
      id,
    );

  const panel = await toProfile(page, "Reef", "Skills");
  await expect(panel.getByRole("heading", { name: "2 skills" })).toBeVisible();
  await expect(panel.getByRole("button", { name: /^status-update/ })).toContainText(
    "Used by Morning brief",
  );
  await expect(panel.getByRole("button", { name: /^delegate-code/ })).toContainText(
    "When to start a job, and the brief.",
  );
  await expect(panel.locator("svg").first()).toHaveCSS("color", "rgb(163, 163, 168)");

  await panel.getByRole("button", { name: "New skill" }).click();
  const dialog = page.getByRole("dialog", { name: "New skill" });
  await expect(dialog.getByLabel("Name")).toHaveValue("");
  await expect(dialog.getByLabel("When to use it")).toHaveValue("");
  await expect(dialog.getByLabel("How to do it")).toHaveValue("");
  await expect(dialog).toContainText("0 / 8,000");
  await expect(dialog.getByRole("button", { name: "Delete" })).toHaveCount(0);
  await dialog.getByLabel("Name").fill("weekly-notes");
  await dialog.getByLabel("When to use it").fill("Writes the weekly notes.");
  await dialog.getByLabel("How to do it").fill("Short.");
  await expect(dialog).toContainText("6 / 8,000");
  await page.waitForTimeout(1000);
  expect(await skills()).toEqual(["delegate-code", "status-update"]);

  await dialog.getByRole("button", { name: "Create" }).click();
  await expect(dialog).toBeHidden();
  await expect(panel.getByRole("button", { name: /^weekly-notes/ })).toContainText(
    "Writes the weekly notes.",
  );
  await expect(panel.getByRole("heading", { name: "3 skills" })).toBeVisible();
  expect(await skills()).toContain("weekly-notes");

  // With none: one line and the one action.
  await makeBot(page, reef, { name: "Scout", look: "seal" });
  await page.goto(reef.api(`/bots/${await botId(page, reef, "Scout")}/profile`));
  await page.getByRole("tab", { name: "Skills" }).click();
  const empty = page.getByRole("tabpanel");
  await expect(empty.getByText("No skills yet")).toBeVisible();
  await expect(empty.getByRole("heading")).toHaveCount(0);
  await page.screenshot({ path: "test-results/profile-skills-empty.png" });
  await empty.getByRole("button", { name: "New skill" }).click();
  await expect(page.getByRole("dialog", { name: "New skill" })).toBeVisible();
});

test("profile.7 Memory lists the bot's files with neutral icons, each opening read-only; with none it says Scout writes them as it learns, with no New file", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const panel = await toProfile(page, "Reef", "Memory");
  await expect(panel.getByRole("heading", { name: "2 files" })).toBeVisible();
  await expect(panel.getByRole("button", { name: /^loops.md/ })).toContainText(
    "Loops: open promises and people waiting · 3 lines",
  );
  await expect(panel.locator("p")).toHaveCount(0);
  await expect(panel.getByRole("button", { name: /new file/i })).toHaveCount(0);
  const icon = panel
    .getByRole("button", { name: /^loops.md/ })
    .locator("svg")
    .first();
  await expect(icon).toHaveCSS("color", "rgb(163, 163, 168)");
  await expect(icon).toHaveCSS("stroke", "rgb(163, 163, 168)");

  await panel.getByRole("button", { name: /^done.md/ }).click();
  const dialog = page.getByRole("dialog", { name: "done.md" });
  await expect(dialog).toContainText("Reef · read-only");
  await expect(dialog.getByRole("textbox")).toHaveCount(0);
  await dialog.getByRole("button", { name: "Close", exact: true }).last().click();
  await expect(dialog).toBeHidden();
  await panel.getByRole("button", { name: /^loops.md/ }).click();
  const loops = page.getByRole("dialog", { name: "loops.md" });
  await expect(loops).toContainText("Reef · read-only");
  await expect(loops.getByRole("textbox")).toHaveCount(0);
  await loops.getByRole("button", { name: "Close", exact: true }).last().click();
  await expect(loops).toBeHidden();

  // A bot always has loops.md and done.md, so a bot with none is a snapshot made up here.
  const scout = await makeBot(page, reef, { name: "Scout", look: "seal" });
  await page.route(`**/api/bots/${scout}/stream`, (route) =>
    route.fulfill({
      contentType: "text/event-stream",
      body: `event: snapshot\ndata: ${JSON.stringify({ messages: [], notices: [], questions: [], cards: [], timers: [], jobs: [], skills: [], files: [] })}\n\n`,
    }),
  );
  await page.goto(reef.api(`/bots/${scout}/profile`));
  await page.getByRole("tab", { name: "Memory" }).click();
  const empty = page.getByRole("tabpanel");
  await expect(
    empty.getByText("No memory files yet. Scout writes them as it learns."),
  ).toBeVisible();
  await expect(empty.getByRole("button")).toHaveCount(0);
  await page.screenshot({ path: "test-results/profile-memory-empty.png" });
});

test("profile.8 Connections shows the Settings row with this bot's switch; one that isn't connected shows its state, at the same height, and a disabled switch", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const id = await botId(page, reef);
  const state = (status: string) =>
    page.route("**/api/connections", (route) =>
      route.fulfill({ json: [{ name: "slack", status }] }),
    );
  await page.request.patch(reef.api(`/api/bots/${id}`), { data: { connections: ["slack"] } });

  await state("needs-auth");
  const panel = await toProfile(page, "Reef", "Connections");
  const card = panel.getByRole("region", { name: "Slack" });
  await expect(card.locator("svg").first()).toBeVisible();
  await expect(card.getByText("Channels, DMs, threads")).toBeVisible();
  await expect(panel.getByRole("region")).toHaveCount(1);
  await expect(panel.getByRole("textbox", { name: "Search connections" })).toBeVisible();
  const slack = card.getByRole("switch", { name: "Slack" });
  await expect(slack).toBeDisabled();
  await expect(slack).toBeChecked();
  await expect(card.getByRole("button", { name: "Sign in again" })).toBeVisible();
  await page.screenshot({ path: "test-results/profile-connections-signed-out.png" });

  await card.getByRole("button", { name: "Sign in again" }).click();
  const settings = page.getByRole("dialog", { name: "Settings" });
  await expect(settings.getByRole("heading", { name: "Connections", level: 2 })).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(settings).toBeHidden();
  await expect(page).toHaveURL(profileUrl);
  await expect(panel.locator("p")).toHaveCount(0);

  // Not signed in, and can't check: the state in words, the switch still off the table.
  for (const [status, words] of [
    ["missing", "Not signed in"],
    ["failed", "Couldn't check Slack"],
  ]) {
    await page.unroute("**/api/connections");
    await state(status);
    await page.reload();
    await page.getByRole("tab", { name: "Connections" }).click();
    await expect(card.getByText(words)).toBeVisible();
    await expect(slack).toBeDisabled();
    expect((await card.boundingBox())?.height).toBe(64);
    await page.screenshot({ path: `test-results/profile-connections-${status}.png` });
    await card.getByRole("button", { name: "Open Settings" }).click();
    await expect(settings.getByRole("heading", { name: "Connections", level: 2 })).toBeVisible();
    await page.keyboard.press("Escape");
    await expect(settings).toBeHidden();
  }

  // GitHub's row has the way to Settings too, but not while its sign-in is under way there.
  const github = panel.getByRole("region", { name: "GitHub" });
  for (const [status, words, links] of [
    ["missing", "Not signed in", 1],
    ["signing-in", "Signing in…", 0],
    ["failed", "Couldn't check GitHub", 1],
  ] as const) {
    await page.unroute("**/api/connections");
    await page.route("**/api/connections", (route) =>
      route.fulfill({ json: [{ name: "github", status }] }),
    );
    await page.reload();
    await page.getByRole("tab", { name: "Connections" }).click();
    await expect(github.getByText(words)).toBeVisible();
    await expect(github.getByRole("button", { name: "Open Settings" })).toHaveCount(links);
  }

  // Connected: only the switch, and it works.
  await page.unroute("**/api/connections");
  await state("connected");
  await page.reload();
  await page.getByRole("tab", { name: "Connections" }).click();
  await expect(slack).toBeEnabled();
  await expect(card.getByText("Connected")).toHaveCount(0);
  await expect(card.getByRole("button", { name: "Open Settings" })).toHaveCount(0);
  expect((await card.boundingBox())?.height).toBe(64);
  await slack.click();
  await expect(slack).not.toBeChecked();
  await expect.poll(async () => (await bot(page, reef, id)).connections).toEqual([]);
  await page.screenshot({ path: "test-results/profile-connections.png" });

  // The search narrows the cards.
  await panel.getByRole("textbox", { name: "Search connections" }).fill("gmail");
  await expect(panel.getByRole("region")).toHaveCount(0);
});

test("profile.10 a long job and voice folds to four lines with Show more and Show less, its hard-wrapped lines read as one paragraph", async ({
  page,
  reef,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await open(page, reef);
  const reefBot = await botId(page, reef);
  const persona =
    "You keep Sam on top of Slack: what they missed, who is waiting on\nthem, and what they promised.\n\n" +
    "When they ask what they missed, read the channels first. Lead with what needs them, then\nwhat's useful to know.\n\n" +
    "Keep track of promises Sam made and people waiting on them, until each is done.\n\n" +
    "Your tone is a calm colleague: direct, no cheerleading.";
  const res = await page.request.patch(reef.api(`/api/bots/${reefBot}`), { data: { persona } });
  expect(res.status()).toBe(200);
  const panel = await toProfile(page);

  const text = panel.locator("p").filter({ hasText: "who is waiting on them" });
  await expect(text).toHaveText(
    "You keep Sam on top of Slack: what they missed, who is waiting on them, and what they promised.",
  );
  const body = text.locator("xpath=..");
  const line = 15 * 1.65;
  expect((await body.boundingBox())?.height ?? 0).toBeLessThanOrEqual(4 * line + 1);
  await expect(panel.getByText("Your tone is a calm colleague")).not.toBeInViewport({ ratio: 1 });

  await panel.getByRole("button", { name: "Show more" }).click();
  await expect(panel.getByRole("button", { name: "Show less" })).toHaveAttribute(
    "aria-expanded",
    "true",
  );
  expect((await body.boundingBox())?.height ?? 0).toBeGreaterThan(4 * line + 1);
  await expect(panel.getByText("Your tone is a calm colleague")).toBeVisible();

  await panel.getByRole("button", { name: "Show less" }).click();
  expect((await body.boundingBox())?.height ?? 0).toBeLessThanOrEqual(4 * line + 1);
  expect((await bot(page, reef, reefBot)).persona).toBe(persona);

  // A short one shows whole, with no Show more.
  await page.request.patch(reef.api(`/api/bots/${reefBot}`), {
    data: { persona: "Short and plain." },
  });
  await expect(panel.getByText("Short and plain.")).toBeVisible();
  await expect(panel.getByRole("button", { name: "Show more" })).toHaveCount(0);
});

test("profile.11 Rename turns the name into a field that saves as you type and on blur; a blank name is never sent", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const reefBot = await botId(page, reef);
  await toProfile(page);
  await page.getByRole("button", { name: "Rename" }).click();
  const field = page.getByRole("textbox", { name: "Name" });
  await expect(field).toBeFocused();

  await field.fill("Marlin");
  await expect.poll(async () => (await bot(page, reef, reefBot)).name).toBe("Marlin");
  const nav = page.getByRole("navigation", { name: "Bots" });
  await expect(nav.getByRole("link").filter({ hasText: "Marlin" })).toBeVisible();

  // Escape ends editing and stays on the profile.
  await page.keyboard.press("Escape");
  await expect(page).toHaveURL(profileUrl);
  await expect(page.getByRole("heading", { name: "Marlin", level: 1 })).toBeVisible();

  // The island on the chat shows the new name, with no reload.
  await page.getByRole("link", { name: "Back to chat" }).click();
  const island = page.getByRole("link", { name: "Open Marlin's profile" });
  await expect(island).toBeVisible();
  await island.click();
  await expect(page).toHaveURL(profileUrl);

  // A blank name is never sent; the field stays open and says why.
  await page.getByRole("button", { name: "Rename" }).click();
  await field.fill("   ");
  await page.keyboard.press("Enter");
  await expect(page.getByRole("alert")).toHaveText("A bot needs a name.");
  await expect(field).toBeVisible();
  await page.waitForTimeout(700);
  expect((await bot(page, reef, reefBot)).name).toBe("Marlin");

  // With time stopped the 500 ms save can't fire, so only the blur can save the name.
  await page.clock.install();
  await page.clock.pauseAt(new Date(Date.now() + 1000));
  await field.fill("Marlin Two");
  await field.blur();
  await expect(page.getByRole("heading", { name: "Marlin Two", level: 1 })).toBeVisible();
  await page.clock.resume();
  await page.reload();
  await expect(page.getByRole("heading", { name: "Marlin Two", level: 1 })).toBeVisible();
  await page.getByRole("link", { name: "Back to chat" }).click();
  await expect(page.getByRole("link", { name: "Open Marlin Two's profile" })).toBeVisible();
});

test("profile.11 Enter on a valid name saves it and ends the edit, staying on the profile", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const reefBot = await botId(page, reef);
  await toProfile(page);
  await page.getByRole("button", { name: "Rename" }).click();
  const field = page.getByRole("textbox", { name: "Name" });
  await expect(field).toBeFocused();

  // With time stopped the 500 ms save can't fire, so only Enter can save the name.
  await page.clock.install();
  await page.clock.pauseAt(new Date(Date.now() + 1000));
  await field.fill("Marlin");
  await field.press("Enter");
  await expect(field).toBeHidden();
  await expect(page).toHaveURL(profileUrl);
  await expect(page.getByRole("heading", { name: "Marlin", level: 1 })).toBeVisible();
  await expect.poll(async () => (await bot(page, reef, reefBot)).name).toBe("Marlin");
});

test("profile.13 the arrow keys, Home and End move between the tabs and open the one they reach", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await toProfile(page);
  const tab = (name: string) => page.getByRole("tab", { name });
  await tab("General").focus();
  for (const [key, name] of [
    ["ArrowRight", "Connections"],
    ["ArrowLeft", "General"],
    ["ArrowLeft", "Artifacts"],
    ["ArrowRight", "General"],
    ["End", "Artifacts"],
    ["Home", "General"],
  ]) {
    await page.keyboard.press(key);
    await expect(tab(name)).toBeFocused();
    await expect(tab(name)).toHaveAttribute("aria-selected", "true");
    await expect(page.getByRole("tabpanel", { name })).toBeVisible();
  }
  await pressTab(page);
  await expect(page.getByRole("tablist").locator(":focus")).toHaveCount(0);
});

test("profile.14 a tab whose list can't load says so, with Try again", async ({ page, reef }) => {
  await open(page, reef);
  await page.route("**/api/connections", (route) => route.abort());
  await page.route(/\/api\/bots\/\d+\/stream$/, (route) => route.abort());
  await page.reload();
  const panel = await toProfile(page, "Reef", "Connections");
  const problem = panel.getByRole("alert");
  await expect(problem).toContainText("Couldn't load the connections", { timeout: 15_000 });
  await expect(problem).toContainText("Reef lost its connection. Try again.");
  await page.unroute("**/api/connections");
  await problem.getByRole("button", { name: "Try again" }).click();
  await expect(panel.getByRole("region", { name: "GitHub" })).toBeVisible();

  for (const name of ["Memory", "Skills", "Artifacts"]) {
    await page.getByRole("tab", { name }).click();
    await expect(problem).toContainText(`Couldn't load the ${name.toLowerCase()}`);
  }
  await page.screenshot({ path: "test-results/profile-not-loaded.png" });
  await page.unroute(/\/api\/bots\/\d+\/stream$/);
  await problem.getByRole("button", { name: "Try again" }).click();
  await expect(panel.getByText("No artifacts yet")).toBeVisible();
});

test("profile.15 the name row and the tabs stay in place while a tab scrolls under them, each tab opens at its own top, and 300 artifacts load 50 at a time with frames only for those on screen", async ({
  reef,
  browser,
}) => {
  const withBars = await browser.browserType().launch({ ignoreDefaultArgs: ["--hide-scrollbars"] });
  const page = await withBars.newPage({ viewport: { width: 1000, height: 560 } });
  await open(page, reef);
  const id = await botId(page, reef);
  const persona = Array.from({ length: 60 }, (_, i) => `- Rule ${i}`).join("\n");
  await page.request.patch(reef.api(`/api/bots/${id}`), { data: { persona } });
  const general = await toProfile(page);
  await general.getByRole("button", { name: "Show more" }).click();
  const profile = page.getByRole("region", { name: "Reef's profile" });
  const box = profile.locator("[data-scrolls]");
  const tabs = profile.getByRole("tablist");
  const pinned = [
    profile.getByRole("link", { name: "Back to chat" }),
    profile.getByRole("button", { name: "Change look" }),
    tabs,
  ];
  const places = () => Promise.all(pinned.map((l) => l.boundingBox()));
  const scrolled = () => box.evaluate((el) => el.scrollTop);
  const before = await places();

  await box.hover();
  await page.mouse.wheel(0, 700);
  await expect.poll(scrolled).toBeGreaterThan(300);
  expect(await places()).toEqual(before);
  const bar = await tabs.boundingBox();
  expect((await box.boundingBox())?.y).toBeCloseTo((bar?.y ?? 0) + (bar?.height ?? 0), 0);
  const panel = await page.getByRole("tabpanel").evaluate((el) => {
    const { left, right } = el.getBoundingClientRect();
    const { paddingLeft, paddingRight } = getComputedStyle(el);
    return [left + Number.parseFloat(paddingLeft), right - Number.parseFloat(paddingRight)];
  });
  expect(panel[0]).toBeCloseTo((bar?.x ?? 0) + 20, 0);
  expect(panel[1]).toBeCloseTo((bar?.x ?? 0) + (bar?.width ?? 0) - 20, 0);

  await page.getByRole("tab", { name: "Artifacts" }).click();
  await expect(page.getByRole("heading", { name: "300 artifacts" })).toBeVisible();
  expect(await scrolled()).toBe(0);
  expect(await places()).toEqual(before);
  const cards = page.getByRole("tabpanel").getByRole("link");
  await expect(cards).toHaveCount(50);
  await expect(page.locator("iframe").first()).toBeAttached();
  for (let n = 100; n <= 300; n += 50) {
    await page.getByRole("button", { name: "Show more" }).click();
    await expect(cards).toHaveCount(n);
  }
  expect(await page.locator("iframe").count()).toBeLessThan(10);
  await box.evaluate((el) => el.scrollTo(0, el.scrollHeight));
  await expect(cards.last()).toBeInViewport();
  await expect(page.locator("iframe")).toHaveCount(0);
  expect(await places()).toEqual(before);
  await page.screenshot({ path: "test-results/profile-pinned.png" });
  await page.getByRole("tab", { name: "General" }).click();
  expect(await scrolled()).toBe(0);
  await withBars.close();
});
