import type { Locator, Page } from "@playwright/test";
import { expect, type Reef, test } from "./fixtures";

// backend/e2e/ui_test.go scripts each flow (owner named Sam, the seeded Reef bot
// open). The flows that run a routine (timers.28, briefs.26, briefs.6) have a fake Slack signed
// in, Slack on for Reef, and this model script, which a flow lets go on by calling
// reef.release():
//   call 1: a tool call mcp__owner__notify_owner, input {"text":"Sam is waiting on the on-call swap.","items":[]}
//   call 2: the text "Done.", held until reef.release() is called
// briefs.6 runs the routine a second time, whose first model call (call 3) fails with a 403.
// A flow makes its routines and bots through the API, with the page's own cookie, unless it tests
// the side panel's own controls.
const brief = "Sam is waiting on the on-call swap.";

// Shoot a dialog once its open motion and the chips' colour transitions have ended.
const settled = (el: Locator) =>
  el.evaluate((node) => Promise.all(node.getAnimations({ subtree: true }).map((a) => a.finished)));

async function open(page: Page, reef: Reef) {
  await page.goto(reef.url);
  await expect(page.getByRole("textbox", { name: "Message" })).toBeVisible();
}

async function botId(page: Page, reef: Reef, name: string): Promise<number> {
  const bots: { id: number; name: string }[] = await (
    await page.request.get(reef.api("/api/bots"))
  ).json();
  return bots.filter((b) => b.name === name)[0].id;
}

async function makeBot(page: Page, reef: Reef, name: string): Promise<number> {
  const res = await page.request.post(reef.api("/api/bots"), { data: { name, look: "octopus" } });
  expect(res.status()).toBe(201);
  return (await res.json()).id;
}

async function makeRoutine(
  page: Page,
  reef: Reef,
  bot: number,
  name = "Morning brief",
  schedule = "weekdays 08:30",
  paused = false,
): Promise<number> {
  const res = await page.request.post(reef.api(`/api/bots/${bot}/timers`), {
    data: {
      name,
      schedule,
      prompt: "Read #eng since the last brief.",
      paused,
    },
  });
  expect(res.status()).toBe(201);
  return (await res.json()).id;
}

async function expectNotWritten(page: Page, bot: number, timer: number) {
  await page.waitForTimeout(1000);
  const saved = await page.evaluate(
    (id) =>
      new Promise<{ id: number; name: string; schedule: string }[]>((resolve) => {
        const events = new EventSource(`/api/bots/${id}/stream`);
        events.addEventListener("snapshot", (e) => {
          events.close();
          resolve(JSON.parse(e.data).timers);
        });
      }),
    bot,
  );
  expect(saved.filter((t) => t.id === timer)[0]).toMatchObject({
    name: "Morning brief",
    schedule: "weekdays 08:30",
  });
}

async function runNow(page: Page, reef: Reef, bot: number, timer: number) {
  const res = await page.request.post(reef.api(`/api/bots/${bot}/timers/${timer}/run`));
  expect(res.status()).toBe(202);
}

const panel = (page: Page) => page.getByRole("complementary", { name: "Reef's work" });
const editor = (page: Page) => page.getByRole("dialog");
const log = (page: Page) => page.getByRole("log", { name: "Messages" });
const bots = (page: Page) => page.getByRole("navigation", { name: "Bots" }).getByRole("link");
const row = (page: Page, name: string | RegExp) => panel(page).getByRole("button", { name });
const unread = (page: Page, name: string) =>
  bots(page)
    .filter({ hasText: new RegExp(`^${name}`) })
    .getByRole("img", { name: "Unread" });

async function openPanel(page: Page) {
  await page.getByRole("button", { name: "Show side panel" }).click();
  await expect(panel(page)).toBeVisible();
}

test("panel.4 Routines lists each routine's name on its own line over its schedule or Paused and its last outcome once it has fired, a row opens its dialog, and none says No routines yet", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const reefBot = await botId(page, reef, "Reef");
  await openPanel(page);
  await expect(panel(page).getByText("No routines yet")).toBeVisible();
  await expect(panel(page).getByRole("button", { name: "+ New routine" })).toBeVisible();

  await makeRoutine(page, reef, reefBot);
  await makeRoutine(page, reef, reefBot, "Weekly review", "fridays 17:00");
  await makeRoutine(page, reef, reefBot, "Evening wrap-up", "daily 18:00", true);
  await expect(panel(page).getByText("No routines yet")).toBeHidden();
  await expect(row(page, /^Morning brief/)).toHaveText("Morning briefWeekdays 8:30");
  await expect(row(page, /^Weekly review/)).toHaveText("Weekly reviewFridays 17:00");
  await expect(row(page, /^Evening wrap-up/)).toHaveText("Evening wrap-upPaused");

  await reef.hook(); // Morning brief told Nov 3 9:02 in the bot's zone, Weekly review failed 9:01
  await expect(row(page, /^Morning brief/)).toHaveText(
    "Morning briefWeekdays 8:30·Told Nov 3 9:02",
  );
  await expect(row(page, /^Weekly review/)).toHaveText("Weekly reviewFridays 17:00·Failed 9:01");
  await expect(row(page, /^Weekly review/).getByText("Failed 9:01")).toHaveCSS(
    "color",
    "rgb(241, 154, 157)",
  );
  await expect(row(page, /^Evening wrap-up/)).toHaveText("Evening wrap-upPaused");
  expect((await row(page, /^Morning brief/).boundingBox())?.height).toBe(48);
  await expect(row(page, /^Morning brief/).locator("svg")).toHaveCSS("color", "rgb(242, 107, 46)");
  await expect(row(page, /^Evening wrap-up/).locator("svg")).toHaveCSS(
    "color",
    "rgb(139, 139, 145)",
  );

  await row(page, /^Evening wrap-up/).click();
  await expect(editor(page)).toHaveAccessibleName("Edit routine");
  await expect(editor(page).getByRole("textbox", { name: "Name" })).toHaveValue("Evening wrap-up");
});

test("timers.26 + New routine opens Weekdays 9:00 and writes nothing until Create", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await openPanel(page);
  await panel(page).getByRole("button", { name: "+ New routine" }).click();

  await expect(editor(page)).toHaveAccessibleName("New routine");
  await expect(editor(page).getByRole("radio", { name: "Weekdays" })).toBeChecked();
  await expect(editor(page).getByRole("status", { name: "At" })).toHaveText("9:00");
  await expect(editor(page).getByRole("textbox", { name: "Name" })).toHaveValue("");
  await expect(editor(page).getByRole("button", { name: "Run now" })).toHaveCount(0);
  await expect(editor(page).getByRole("switch", { name: "Active" })).toHaveCount(0);

  await editor(page).getByRole("textbox", { name: "Name" }).fill("Morning brief");
  await editor(page).getByRole("button", { name: "Cancel" }).click();
  await expect(editor(page)).toHaveCount(0);
  await page.waitForTimeout(1000);
  await expect(panel(page).getByText("No routines yet")).toBeVisible();

  await panel(page).getByRole("button", { name: "+ New routine" }).click();
  await editor(page).getByRole("textbox", { name: "Name" }).fill("Morning brief");
  await editor(page).getByRole("radio", { name: ":30" }).click();
  await editor(page)
    .getByRole("textbox", { name: "What to do" })
    .fill("Read #eng since the last brief.");
  await expect(
    editor(page).getByText(/^Runs Mon to Fri at 9:30 · next (today|Mon|Tue|Wed|Thu|Fri) 9:30$/),
  ).toBeVisible();
  await editor(page).getByRole("button", { name: "Create" }).click();

  await expect(editor(page)).toHaveCount(0);
  await expect(row(page, /Morning brief/)).toContainText("Weekdays 9:30");
});

test("timers.27 a routine edits in a dialog over the list: Save writes, Cancel and Escape write nothing, a refused save shows why", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const reefBot = await botId(page, reef, "Reef");
  const morning = await makeRoutine(page, reef, reefBot);
  await openPanel(page);
  await row(page, /Morning brief/).click();
  await expect(editor(page)).toHaveAccessibleName("Edit routine");
  await expect(panel(page).getByRole("button", { name: "New routine", exact: true })).toBeVisible();
  await expect(editor(page).getByRole("status", { name: "At" })).toHaveText("8:30");
  await expect(editor(page).getByText(/^Runs Mon to Fri at 8:30 · next /)).toBeVisible();

  await editor(page).getByRole("textbox", { name: "Name" }).fill("Dawn brief");
  await editor(page).getByRole("button", { name: "Cancel" }).click();
  await expect(editor(page)).toHaveCount(0);
  await expectNotWritten(page, reefBot, morning);
  await expect(row(page, /Morning brief/)).toBeVisible();

  await row(page, /Morning brief/).click();
  await editor(page).getByRole("textbox", { name: "Name" }).fill("Dawn brief");
  await page.keyboard.press("Escape");
  await expect(editor(page)).toHaveCount(0);
  await expectNotWritten(page, reefBot, morning);
  await expect(row(page, /Morning brief/)).toBeVisible();

  await row(page, /Morning brief/).click();
  await editor(page).getByRole("textbox", { name: "Name" }).fill("Dawn brief");
  await editor(page).getByRole("radio", { name: "Every" }).click();
  await editor(page).getByRole("radio", { name: "30m" }).click();
  await editor(page).getByRole("button", { name: "Save" }).click();
  await expect(editor(page)).toHaveCount(0);
  await expect(row(page, /Dawn brief/)).toContainText("Every 30 min");

  await row(page, /Dawn brief/).click();
  await editor(page).getByRole("radio", { name: "Daily" }).click();
  await editor(page).getByRole("button", { name: "Hour earlier" }).click();
  await editor(page).getByRole("radio", { name: ":15" }).click();
  await expect(editor(page).getByRole("status", { name: "At" })).toHaveText("8:15");
  await expect(
    editor(page).getByText(/^Runs every day at 8:15 · next (today|\w{3}) 8:15$/),
  ).toBeVisible();
  await editor(page).getByRole("radio", { name: "Every" }).click();
  await expect(editor(page).getByText("Runs every 30 min · next in 30 min")).toBeVisible();
  await editor(page).getByRole("radio", { name: "Daily" }).click();
  await editor(page).getByRole("switch", { name: "Active" }).click();
  await expect(editor(page).getByText("Runs every day at 8:15", { exact: true })).toBeVisible();
  await editor(page).getByRole("switch", { name: "Active" }).click();
  await editor(page).getByRole("button", { name: "Save" }).click();
  await expect(row(page, /Dawn brief/)).toContainText("Daily 8:15");

  await row(page, /Dawn brief/).click();
  await editor(page).getByRole("textbox", { name: "Name" }).fill(" ");
  await editor(page).getByRole("button", { name: "Save" }).click();
  await expect(editor(page).getByRole("alert")).toBeVisible();
  await expect(editor(page)).toBeVisible();
  await editor(page).getByRole("button", { name: "Cancel" }).click();
  await expect(row(page, /Dawn brief/)).toContainText("Daily 8:15");
});

test("timers.45 a save sends only what the owner changed, so an edit made elsewhere while the dialog was open stays", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const bot = await botId(page, reef, "Reef");
  const timer = await makeRoutine(page, reef, bot, "Standup");
  await openPanel(page);
  await row(page, /Standup/).click();
  await expect(editor(page)).toHaveAccessibleName("Edit routine");

  const res = await page.request.patch(reef.api(`/api/bots/${bot}/timers/${timer}`), {
    data: { prompt: "Read #ops since the last standup.", schedule: "daily 10:00" },
  });
  expect(res.status()).toBe(200);
  await expect(row(page, /Standup/)).toContainText("Daily 10:00");

  await editor(page).getByRole("textbox", { name: "Name" }).fill("Huddle");
  await editor(page).getByRole("button", { name: "Save" }).click();
  await expect(editor(page)).toHaveCount(0);
  await expect(row(page, /Huddle/)).toContainText("Daily 10:00");

  await row(page, /Huddle/).click();
  await expect(editor(page).getByRole("textbox", { name: "What to do" })).toHaveValue(
    "Read #ops since the last standup.",
  );
});

test("timers.46 in a 700 px high window the dialog's fields scroll, and Save, Cancel and Delete stay in view", async ({
  page,
  reef,
}) => {
  await page.setViewportSize({ width: 1280, height: 700 });
  await open(page, reef);
  const reefBot = await botId(page, reef, "Reef");
  await makeRoutine(page, reef, reefBot);
  // Skills to follow fill the dialog past a 700 px window once the owner opens the list.
  for (const skill of Array.from({ length: 12 }, (_, i) => `release-checklist-${i + 1}`)) {
    const res = await page.request.post(reef.api(`/api/bots/${reefBot}/skills`), {
      data: { name: skill, description: `The ${skill} skill.`, text: "Three bullets." },
    });
    expect(res.status()).toBe(201);
  }
  await openPanel(page);
  await row(page, /Morning brief/).click();
  await expect(editor(page)).toHaveAccessibleName("Edit routine");
  await editor(page).getByRole("button", { name: "+ skill" }).click();
  const name = editor(page).getByRole("textbox", { name: "Name" });
  const scrolled = (to: "end" | "keep") =>
    name.evaluate((el, to) => {
      let box = el.parentElement;
      while (box && getComputedStyle(box).overflowY !== "auto") box = box.parentElement;
      if (!box) return -1;
      if (to === "end") box.scrollTop = box.scrollHeight;
      return to === "end" ? box.scrollTop : box.scrollHeight - box.clientHeight;
    }, to);
  await expect.poll(() => scrolled("keep")).toBeGreaterThan(0);
  expect(await scrolled("end")).toBeGreaterThan(0);
  await expect(editor(page).getByRole("button", { name: "Save" })).toBeInViewport();
  await expect(editor(page).getByRole("button", { name: "Cancel" })).toBeInViewport();
  await expect(editor(page).getByRole("button", { name: "Delete" })).toBeInViewport();
});

test("timers.28 Run now starts one run and the brief lands in the chat", async ({ page, reef }) => {
  await open(page, reef);
  const reefBot = await botId(page, reef, "Reef");
  await makeRoutine(page, reef, reefBot);
  await openPanel(page);
  await row(page, /Morning brief/).click();

  await editor(page).getByRole("button", { name: "Run now" }).click();
  await reef.release();
  await expect(log(page).getByRole("button", { name: "Open Morning brief routine" })).toBeVisible();
  await expect(log(page)).toContainText(brief);

  await editor(page).getByRole("button", { name: "Cancel" }).click();
});

test("timers.58 after Run now the dialog and the side panel say Running, then the dialog says how it ended", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await makeRoutine(page, reef, await botId(page, reef, "Reef"));
  await openPanel(page);
  await row(page, /Morning brief/).click();

  await editor(page).getByRole("button", { name: "Run now" }).click();
  await expect(editor(page).getByRole("button", { name: "Running…" })).toBeDisabled();
  await expect(editor(page).getByText("Running now. You can close this.")).toBeVisible();
  await expect(
    panel(page).getByRole("button", { name: /Morning brief.*Running/, includeHidden: true }),
  ).toHaveCount(1);
  await page.screenshot({ path: "test-results/routine-dialog-running.png" });

  await reef.release();
  await expect(editor(page).getByText("Done. Its message is in the chat.")).toBeVisible();
  await expect(editor(page).getByRole("button", { name: "Run now" })).toBeEnabled();
  await editor(page).getByRole("button", { name: "Cancel" }).click();
  await expect(row(page, /Morning brief/)).toContainText("Told");
});

test("timers.29 Delete asks in place and removes the routine", async ({ page, reef }) => {
  await open(page, reef);
  await makeRoutine(page, reef, await botId(page, reef, "Reef"));
  await openPanel(page);
  await row(page, /Morning brief/).click();

  await editor(page).getByRole("button", { name: "Delete" }).click();
  await expect(editor(page).getByText("Delete Morning brief? It stops running.")).toBeVisible();
  await settled(editor(page));
  await page.screenshot({ path: "test-results/routine-dialog-delete.png" });
  await editor(page).getByRole("button", { name: "Cancel" }).click();
  await expect(editor(page).getByRole("button", { name: "Save" })).toBeVisible();

  await editor(page).getByRole("button", { name: "Delete" }).click();
  await editor(page).getByRole("button", { name: "Delete", exact: true }).click();
  await expect(editor(page)).toHaveCount(0);
  await expect(panel(page).getByRole("button", { name: "+ New routine" })).toBeVisible();
  await expect(row(page, /Morning brief/)).toHaveCount(0);
  await expect(panel(page).getByText("No routines yet")).toBeVisible();
});

async function timers(page: Page, bot: number) {
  return page.evaluate(
    (id) =>
      new Promise<{ name: string; schedule: string; paused: boolean }[]>((resolve) => {
        const events = new EventSource(`/api/bots/${id}/stream`);
        events.addEventListener("snapshot", (e) => {
          events.close();
          resolve(JSON.parse(e.data).timers);
        });
      }),
    bot,
  );
}

test("timers.39 the Active switch is the pause: off and Save pauses the routine, on and Save resumes it", async ({
  page,
  reef,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await open(page, reef);
  const reefBot = await botId(page, reef, "Reef");
  await makeRoutine(page, reef, reefBot);
  await openPanel(page);
  await row(page, /Morning brief/).click();

  const active = editor(page).getByRole("switch", { name: "Active" });
  await expect(
    editor(page).getByText("Off pauses it; nothing runs until you turn it back on."),
  ).toBeVisible();
  await expect(active).toBeChecked();
  await active.click();
  await expect(active).not.toBeChecked();
  await settled(editor(page));
  await page.screenshot({ path: "test-results/routine-dialog-paused.png" });
  await expect(row(page, /Morning brief/)).toContainText("Weekdays 8:30");
  expect((await timers(page, reefBot))[0].paused).toBe(false);

  await editor(page).getByRole("button", { name: "Save" }).click();
  await expect(editor(page)).toHaveCount(0);
  await expect(row(page, /Morning brief/)).toContainText("Paused");
  await expect(row(page, /Morning brief/)).not.toContainText("Weekdays 8:30");
  expect((await timers(page, reefBot))[0].paused).toBe(true);

  await row(page, /Morning brief/).click();
  await expect(active).not.toBeChecked();
  await active.click();
  await editor(page).getByRole("button", { name: "Save" }).click();
  await expect(editor(page)).toHaveCount(0);
  await expect(row(page, /Morning brief/)).toContainText("Weekdays 8:30");
  expect((await timers(page, reefBot))[0].paused).toBe(false);
});

test("timers.40 When picks an hour and :00 to :45, Repeat picks Daily, Weekdays, Weekly with its day or Every 15m to 4h, and the Runs line says what Save sets", async ({
  page,
  reef,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await open(page, reef);
  const reefBot = await botId(page, reef, "Reef");
  await openPanel(page);
  await panel(page).getByRole("button", { name: "+ New routine" }).click();
  const dialog = editor(page);
  await expect(dialog.getByRole("radio", { name: /^(Daily|Weekdays|Weekly|Every)$/ })).toHaveCount(
    4,
  );
  await expect(dialog.getByRole("radio", { name: /^:(00|15|30|45)$/ })).toHaveCount(4);

  await dialog.getByRole("textbox", { name: "Name" }).fill("Weekly review");
  await dialog.getByRole("textbox", { name: "What to do" }).fill("Review the week.");
  await dialog.getByRole("radio", { name: "Weekly" }).click();
  await expect(
    dialog.getByRole("radio", { name: /^(Mon|Tues|Wednes|Thurs|Fri|Satur|Sun)day$/ }),
  ).toHaveCount(7);
  await dialog.getByRole("radio", { name: "Wednesday" }).click();
  await dialog.getByRole("button", { name: "Hour later" }).click();
  await dialog.getByRole("radio", { name: ":45" }).click();
  await expect(dialog.getByRole("status", { name: "At" })).toHaveText("10:45");
  await expect(
    dialog.getByText(
      /^Runs every Wednesday at 10:45 · next (today|Wed(, [A-Z][a-z]{2} \d{1,2})?) 10:45$/,
    ),
  ).toBeVisible();
  await settled(editor(page));
  await page.screenshot({ path: "test-results/routine-dialog-weekly.png" });
  await dialog.getByRole("button", { name: "Create" }).click();
  await expect(dialog).toHaveCount(0);
  await expect(row(page, /Weekly review/)).toContainText("Wednesdays 10:45");
  expect((await timers(page, reefBot)).map((t) => t.schedule)).toEqual(["wednesdays 10:45"]);

  await row(page, /Weekly review/).click();
  await expect(dialog.getByRole("radio", { name: "Wednesday" })).toBeChecked();
  await settled(dialog);
  const height = (await dialog.boundingBox())?.height;
  await dialog.getByRole("radio", { name: "Every" }).click();
  expect((await dialog.boundingBox())?.height).toBe(height);
  await expect(dialog.getByRole("radio", { name: /^(15m|30m|1h|2h|4h)$/ })).toHaveCount(5);
  await expect(dialog.getByRole("button", { name: "Hour later" })).toHaveCount(0);
  await dialog.getByRole("radio", { name: "4h" }).click();
  await expect(dialog.getByText("Runs every 4 h · next in 4 h")).toBeVisible();
  await settled(editor(page));
  await page.screenshot({ path: "test-results/routine-dialog-every.png" });
  await dialog.getByRole("button", { name: "Save" }).click();
  await expect(dialog).toHaveCount(0);
  await expect(row(page, /Weekly review/)).toContainText("Every 240 min");
  expect((await timers(page, reefBot)).map((t) => t.schedule)).toEqual(["every 240m"]);
});

test("timers.38 a routine set to Weekly on Friday at 16:00 saves as fridays 16:00 and reopens as set", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const reefBot = await botId(page, reef, "Reef");
  await makeRoutine(page, reef, reefBot);
  await openPanel(page);
  await row(page, /Morning brief/).click();

  await editor(page).getByRole("radio", { name: "Weekly" }).click();
  await expect(editor(page).getByRole("radio", { name: "Friday" })).toBeChecked();
  for (let i = 0; i < 8; i++)
    await editor(page).getByRole("button", { name: "Hour later" }).click();
  await editor(page).getByRole("radio", { name: ":00" }).click();
  await expect(editor(page).getByRole("status", { name: "At" })).toHaveText("16:00");
  await expect(
    editor(page).getByText(
      /^Runs every Friday at 16:00 · next (today|Fri(, [A-Z][a-z]{2} \d{1,2})?) 16:00$/,
    ),
  ).toBeVisible();
  await editor(page).getByRole("button", { name: "Save" }).click();
  await expect(editor(page)).toHaveCount(0);
  await expect(row(page, /Morning brief/)).toContainText("Fridays 16:00");

  const saved = await page.evaluate(
    (id) =>
      new Promise<{ schedule: string }[]>((resolve) => {
        const events = new EventSource(`/api/bots/${id}/stream`);
        events.addEventListener("snapshot", (e) => {
          events.close();
          resolve(JSON.parse(e.data).timers);
        });
      }),
    reefBot,
  );
  expect(saved.map((t) => t.schedule)).toEqual(["fridays 16:00"]);

  await row(page, /Morning brief/).click();
  await expect(editor(page).getByRole("radio", { name: "Weekly" })).toBeChecked();
  await expect(editor(page).getByRole("radio", { name: "Friday" })).toBeChecked();
  await expect(editor(page).getByRole("status", { name: "At" })).toHaveText("16:00");
});

test("briefs.26 a brief sits under a centred line in the bot's colour, and the line opens its routine's dialog", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const reefBot = await botId(page, reef, "Reef");
  await runNow(page, reef, reefBot, await makeRoutine(page, reef, reefBot));
  await reef.release();

  const badge = log(page).getByRole("button", { name: "Open Morning brief routine" });
  await expect(badge).toBeVisible();
  await expect(badge).toHaveText(/^Morning brief · (1?\d|2[0-3]):[0-5]\d$/);
  await expect(badge).toHaveAttribute("style", /--bot: var\(--color-bot-\w+\)/);
  await expect(badge).toHaveCSS("color", "rgb(242, 107, 46)");
  await expect(log(page).locator('[data-from="bot"]').filter({ hasText: brief })).toBeVisible();
  await expect(panel(page)).toBeHidden();

  await badge.click();
  await expect(editor(page)).toHaveAccessibleName("Edit routine");
  await expect(editor(page).getByRole("textbox", { name: "Name" })).toHaveValue("Morning brief");
  await expect(panel(page)).toBeHidden();
});

test("briefs.6 a brief in a bot that is not open marks it unread until its chat is opened", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const reefBot = await botId(page, reef, "Reef");
  await makeBot(page, reef, "Ada");
  const morning = await makeRoutine(page, reef, reefBot);
  await runNow(page, reef, reefBot, morning);
  await bots(page).filter({ hasText: /^Ada/ }).click();
  await expect(page.getByRole("link", { name: "Open Ada's profile" })).toBeVisible();
  await expect(unread(page, "Reef")).toHaveCount(0);

  await reef.release();
  await expect(unread(page, "Reef")).toHaveCSS("background-color", "rgb(237, 237, 237)");
  await page.screenshot({ path: "test-results/briefs-unread.png" });
  await expect(unread(page, "Ada")).toHaveCount(0);

  await bots(page).filter({ hasText: /^Reef/ }).click();
  await expect(log(page)).toContainText(brief);
  await expect(unread(page, "Reef")).toHaveCount(0);
  await bots(page).filter({ hasText: /^Ada/ }).click();
  await expect(page.getByRole("link", { name: "Open Ada's profile" })).toBeVisible();
  await expect(unread(page, "Reef")).toHaveCount(0);

  await runNow(page, reef, reefBot, morning);
  await expect(unread(page, "Reef")).toBeVisible();
  await expect(unread(page, "Ada")).toHaveCount(0);

  await bots(page).filter({ hasText: /^Reef/ }).click();
  await expect(log(page)).toContainText("Couldn't run");
  await expect(unread(page, "Reef")).toHaveCount(0);
});

test("timers.59 a time or interval that isn't one of the choices leaves them all off", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const bot = await botId(page, reef, "Reef");
  for (const [name, schedule] of [
    ["Evening wrap-up", "daily 18:07"],
    ["Release watch", "every 45m"],
  ]) {
    const res = await page.request.post(reef.api(`/api/bots/${bot}/timers`), {
      data: { name, schedule, prompt: "Look.", paused: false, skills: [] },
    });
    expect(res.ok()).toBe(true);
  }
  await openPanel(page);
  for (const [name, group, choice, runs] of [
    [/Evening wrap-up/, "Minute", ":15", "Runs every day at 18:07"],
    [/Release watch/, "Every", "30m", "Runs every 45 min"],
  ] as const) {
    await row(page, name).click();
    const choices = editor(page).getByRole("radiogroup", { name: group });
    await expect(editor(page).getByText(runs)).toBeVisible();
    await expect(choices.getByRole("radio", { checked: true })).toHaveCount(0);
    await choices.getByRole("radio", { name: choice, exact: true }).click();
    await expect(choices.getByRole("radio", { checked: true })).toHaveText(choice);
    await page.keyboard.press("Escape");
    await expect(editor(page)).toHaveCount(0);
  }
});

test("timers.60 the routine dialog keeps its size when it says why it couldn't save", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await openPanel(page);
  await panel(page).getByRole("button", { name: "+ New routine" }).click();
  await settled(editor(page));
  const before = await editor(page).boundingBox();
  await editor(page).getByRole("button", { name: "Create" }).click();
  await expect(editor(page).getByRole("alert")).toBeVisible();
  expect(await editor(page).boundingBox()).toEqual(before);
  await page.screenshot({ path: "test-results/routine-dialog-error.png" });
});

test("timers.61 a routine name the bot already has is refused with what to change", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await openPanel(page);
  for (const name of ["Standup", "standup"]) {
    await panel(page).getByRole("button", { name: "New routine", exact: true }).click();
    await editor(page).getByRole("textbox", { name: "Name" }).fill(name);
    await editor(page).getByRole("textbox", { name: "What to do" }).fill("Look.");
    await editor(page).getByRole("button", { name: "Create" }).click();
    if (name === "Standup") await expect(editor(page)).toBeHidden();
  }
  await expect(editor(page).getByRole("alert")).toHaveText(
    "This bot already has a routine of that name. Choose another name.",
  );
  await page.screenshot({ path: "test-results/routine-name-taken.png" });
});

test("timers.62 after a Claude server error the dialog says when the routine tries again, not that it runs", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await makeRoutine(page, reef, await botId(page, reef, "Reef"));
  await openPanel(page);
  await row(page, /Morning brief/).click();
  await editor(page).getByRole("button", { name: "Run now" }).click();
  const status = editor(page).getByRole("status").filter({ hasText: /\S/ }).last();
  await expect(status).toHaveText(/^Claude can't run it yet\. It tries again today \d{2}:\d{2}\.$/);
  await expect(editor(page).getByRole("button", { name: "Run now" })).toBeEnabled();
  await page.screenshot({ path: "test-results/routine-dialog-retry.png" });
  await expect(status).toHaveText("Running now. You can close this.");
  await reef.release();
  await expect(status).toHaveText("Done. Its message is in the chat.");
});

test("timers.64 while a rate limit holds one routine back, Run now on another says when it tries again, not that it runs", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const bot = await botId(page, reef, "Reef");
  await makeRoutine(page, reef, bot);
  await makeRoutine(page, reef, bot, "Evening wrap-up");
  await openPanel(page);
  await row(page, /Morning brief/).click();
  const status = editor(page).getByRole("status").filter({ hasText: /\S/ }).last();
  await editor(page).getByRole("button", { name: "Run now" }).click();
  await expect(status).toHaveText("Claude's limit is reached. It runs when the limit is over.");
  await page.keyboard.press("Escape");
  await row(page, /Evening wrap-up/).click();
  await editor(page).getByRole("button", { name: "Run now" }).click();
  await expect(status).toHaveText(/^Claude can't run it yet\. It tries again today \d{2}:\d{2}\.$/);
  await expect(row(page, /Evening wrap-up/)).not.toContainText("Running");
  await page.screenshot({ path: "test-results/routine-dialog-limit.png" });
});

test("briefs.40 the badge over a deleted routine's brief is no button", async ({ page, reef }) => {
  await open(page, reef);
  const reefBot = await botId(page, reef, "Reef");
  await runNow(page, reef, reefBot, await makeRoutine(page, reef, reefBot));
  await reef.release();
  const badge = log(page).getByRole("button", { name: "Open Morning brief routine" });
  await badge.click();
  await editor(page).getByRole("button", { name: "Delete" }).click();
  await editor(page).getByRole("button", { name: "Delete" }).click();
  await expect(badge).toHaveCount(0);
  await expect(log(page).getByText(/^Morning brief · /)).toBeVisible();
});
