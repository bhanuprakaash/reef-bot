import type { Locator, Page } from "@playwright/test";
import { expect, type Reef, test } from "./fixtures";

// backend/e2e/ui_test.go scripts each flow (owner named Sam, the seeded Reef bot
// open). The model scripts, started by the message the flow sends:
//   skills.11, skills.12, skills.24 (fake Slack on): call 1 a tool call mcp__slack__slack_read_channel,
//     call 2 mcp__skills__set_skill for status-update with line 3 changed, call 3 the text "Card's up."
//   skills.18 (fake Slack on): call 1 reads #eng, so what follows waits on a card; call 2
//     mcp__routines__set_routine {"name":"Weekly status","schedule":"weekdays 16:00",
//     "prompt":"Write my weekly status update.","skills":["status-update"]}, call 3 "Card's up."; then
//     the same routine with "skills":[] (call 4, call 5 "Card's up.") and with "skills":["weekly-notes"]
//     (call 6, call 7 "Card's up.").
// memory.25 finds loops.md, done.md, restaurants.md, progress/dm-sam.md and done/2026-10.md written
// in the bot's memory folder. A flow makes its skills and routines through the API, with the page's own cookie,
// unless it tests the profile's own controls.
const described = "Writes Sam's weekly status update.";
const lines = [
  "1. Read loops.md and done.md for this week.",
  "2. Shipped, Blocked, Next, in that order.",
  "3. One line per item, numbers first.",
  "4. Name who is blocked on whom.",
];
const rule =
  "name must be 1-64 lowercase letters, digits and hyphens, with no hyphen at either end or two in a row, e.g. writing-status-updates";

type Snap = {
  skills: { name: string; description: string; text: string; usedBy: string[] }[];
  brokenSkills: { name: string; reason: string }[];
  timers: { name: string; skills: string[] }[];
};

// Shoot a dialog once its open motion and the chips' colour transitions have ended.
const settled = (el: Locator) =>
  el.evaluate((node) => Promise.all(node.getAnimations({ subtree: true }).map((a) => a.finished)));

async function open(page: Page, reef: Reef) {
  await page.goto(reef.url);
  await expect(page.getByRole("textbox", { name: "Message" })).toBeVisible();
}

async function botId(page: Page, reef: Reef): Promise<number> {
  const bots: { id: number; name: string }[] = await (
    await page.request.get(reef.api("/api/bots"))
  ).json();
  return bots.filter((b) => b.name === "Reef")[0].id;
}

async function makeSkill(
  page: Page,
  reef: Reef,
  bot: number,
  name: string,
  description = described,
  text = "Three bullets.",
) {
  const res = await page.request.post(reef.api(`/api/bots/${bot}/skills`), {
    data: { name, description, text },
  });
  expect(res.status()).toBe(201);
}

async function makeRoutine(page: Page, reef: Reef, bot: number, skills: string[]) {
  const res = await page.request.post(reef.api(`/api/bots/${bot}/timers`), {
    data: {
      name: "Morning brief",
      schedule: "weekdays 08:30",
      prompt: "Read #eng since the last brief.",
      paused: false,
      skills,
    },
  });
  expect(res.status()).toBe(201);
}

function snapshot(page: Page, bot: number): Promise<Snap> {
  return page.evaluate(
    (id) =>
      new Promise<Snap>((resolve) => {
        const events = new EventSource(`/api/bots/${id}/stream`);
        events.addEventListener("snapshot", (e) => {
          events.close();
          resolve(JSON.parse(e.data));
        });
      }),
    bot,
  );
}

// profile opens Reef's profile on a tab and gives the tab's panel.
async function profile(page: Page, tab: string): Promise<Locator> {
  await page.getByRole("link", { name: "Open Reef's profile" }).click();
  await page.getByRole("tab", { name: tab }).click();
  return page.getByRole("tabpanel");
}

async function ask(page: Page, text: string): Promise<Locator> {
  await page.getByRole("textbox", { name: "Message" }).fill(text);
  await page.getByRole("button", { name: "Send" }).click();
  return page.locator("[data-card]");
}

test("skills.11 a skill card shows the whole text and marks the lines it removes and adds", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await makeSkill(
    page,
    reef,
    await botId(page, reef),
    "status-update",
    described,
    lines.join("\n"),
  );
  const card = await ask(page, "Fold Priya's note into my status skill");

  await expect(card).toContainText("Not saved yet");
  await expect(card).toContainText("Change skill · status-update");
  for (const line of [lines[0], lines[1], lines[3]]) await expect(card).toContainText(line);
  await expect(card.locator("s")).toHaveText(described);
  await expect(card).toContainText("Writes Sam's weekly status update, with PR links.");
  await expect(card.locator("del, ins")).toHaveCount(2);
  await expect(card.locator("del")).toHaveText(lines[2]);
  await expect(card.locator("ins")).toHaveText(
    "3. One line per item, numbers first, with a link to its PR.",
  );
  for (const name of ["Save it", "Edit first", "Discard"]) {
    await expect(card.getByRole("button", { name })).toBeVisible();
  }
});

test("skills.12 Edit first saves the skill as edited", async ({ page, reef }) => {
  await open(page, reef);
  const bot = await botId(page, reef);
  await makeSkill(page, reef, bot, "status-update", described, lines.join("\n"));
  const card = await ask(page, "Fold Priya's note into my status skill");

  await card.getByRole("button", { name: "Edit first" }).click();
  await card.getByRole("textbox", { name: "Card text" }).fill("Numbers first. Under 150 words.");
  await card.getByRole("button", { name: "Save it" }).click();
  await expect(card).toContainText("Edited and saved");
  await expect(card.getByRole("button")).toHaveCount(0);

  const panel = await profile(page, "Skills");
  await panel.getByRole("button", { name: /^status-update/ }).click();
  await expect(
    page.getByRole("dialog", { name: "Edit skill" }).getByLabel("How to do it"),
  ).toHaveValue("Numbers first. Under 150 words.");
  expect((await snapshot(page, bot)).skills[0].text).toBe("Numbers first. Under 150 words.");
});

test("skills.18 a routine card shows its skills, Set it keeps them and the dialog's picker saves them", async ({
  page,
  reef,
}) => {
  test.setTimeout(90_000); // three chat runs, each slow to start on a busy machine
  await open(page, reef);
  const bot = await botId(page, reef);
  await makeSkill(page, reef, bot, "status-update");
  await makeSkill(page, reef, bot, "delegate-code");
  await makeSkill(page, reef, bot, "weekly-notes");
  const card = await ask(page, "Brief me every weekday at 4 with my status update");
  await reef.answering(1);

  await expect(card).toContainText("New routine");
  await expect(card).toContainText("Weekly status");
  await expect(card).toContainText("Follows");
  await expect(card.getByText("status-update", { exact: true })).toBeVisible();
  await expect(card.getByText("delegate-code")).toHaveCount(0);
  await card.getByRole("button", { name: "Set it" }).click();
  await expect(card).toContainText("Routine set: Weekly status");

  await page.getByRole("button", { name: "Show side panel" }).click();
  const panel = page.getByRole("complementary", { name: "Reef's work" });
  await panel.getByRole("button", { name: /Weekly status/ }).click();
  const dialog = page.getByRole("dialog", { name: "Edit routine" });
  const picked = (name: string, pressed: boolean) =>
    dialog.getByRole("button", { name, exact: true, pressed });
  await expect(picked("status-update", true)).toBeVisible();
  await dialog.getByRole("button", { name: "+ skill" }).click();
  await expect(picked("delegate-code", false)).toBeVisible();
  await picked("delegate-code", false).click();
  await dialog.getByRole("button", { name: "Save" }).click();
  await expect(dialog).toBeHidden();

  await panel.getByRole("button", { name: /Weekly status/ }).click();
  await expect(picked("status-update", true)).toBeVisible();
  await expect(picked("delegate-code", true)).toBeVisible();
  expect((await snapshot(page, bot)).timers[0].skills).toEqual(["status-update", "delegate-code"]);
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(dialog).toBeHidden();

  const cards = page.locator("[data-card]");
  await ask(page, "Weekly status needs no skills now");
  await reef.answering(4);
  await expect(cards).toHaveCount(2);
  const drop = cards.last();
  await expect(drop).toContainText("Change routine");
  await expect(drop).toContainText("Weekly status");
  await expect(drop.locator("s")).toHaveText(["status-update", "delegate-code"]);
  await expect(drop.getByText("weekly-notes")).toHaveCount(0);

  await ask(page, "Weekly status should follow my weekly notes");
  await reef.answering(6);
  await expect(cards).toHaveCount(3);
  const swap = cards.last();
  await expect(swap.locator("s")).toHaveText(["status-update", "delegate-code"]);
  await expect(swap.getByText("weekly-notes", { exact: true })).toBeVisible();
});

test("skills.21 Save writes at once, Cancel and Escape write nothing and a refusal shows its rule in place", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const bot = await botId(page, reef);
  await makeSkill(page, reef, bot, "status-update", described, "Three bullets.");
  const panel = await profile(page, "Skills");
  const dialog = page.getByRole("dialog", { name: "Edit skill" });
  const skill = async () => (await snapshot(page, bot)).skills[0];

  await panel.getByRole("button", { name: /^status-update/ }).click();
  await dialog.getByLabel("When to use it").fill("Edited.");
  await dialog.getByRole("button", { name: "Save" }).click();
  await expect(dialog).toBeHidden();
  expect((await skill()).description).toBe("Edited.");

  await panel.getByRole("button", { name: /^status-update/ }).click();
  await dialog.getByLabel("When to use it").fill("Not by Cancel.");
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(dialog).toBeHidden();
  await panel.getByRole("button", { name: /^status-update/ }).click();
  await dialog.getByLabel("When to use it").fill("Not by Escape.");
  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
  await page.waitForTimeout(1000);
  expect((await skill()).description).toBe("Edited.");

  await panel.getByRole("button", { name: /^status-update/ }).click();
  await dialog.getByLabel("Name").fill("Bad_Name");
  await dialog.getByRole("button", { name: "Save" }).click();
  await expect(dialog.getByRole("alert")).toHaveText(rule);
  await expect(dialog).toBeVisible();
  expect((await snapshot(page, bot)).skills.map((s) => s.name)).toEqual(["status-update"]);

  await dialog.getByLabel("Name").fill("weekly-update");
  await dialog.getByRole("button", { name: "Save" }).click();
  await expect(dialog).toBeHidden();
  await expect(panel.getByRole("button", { name: /^weekly-update/ })).toBeVisible();
  expect((await snapshot(page, bot)).skills.map((s) => s.name)).toEqual(["weekly-update"]);
});

test("skills.22 Delete asks in place, names the routines that use the skill and then removes it", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const bot = await botId(page, reef);
  await makeSkill(page, reef, bot, "status-update");
  await makeRoutine(page, reef, bot, ["status-update"]);
  const panel = await profile(page, "Skills");

  await panel.getByRole("button", { name: /^status-update/ }).click();
  const dialog = page.getByRole("dialog", { name: "Edit skill" });
  await expect(dialog).toContainText("Used by");
  await expect(dialog.getByText("Morning brief", { exact: true })).toBeVisible();
  await dialog.getByRole("button", { name: "Delete" }).click();
  await expect(dialog).toContainText(
    "Delete status-update? Morning brief uses it; it will run without it.",
  );
  await dialog.getByRole("button", { name: "Keep it" }).click();
  await expect(dialog).not.toContainText("Delete status-update?");
  expect((await snapshot(page, bot)).skills.length).toBe(1);

  await dialog.getByLabel("Name").fill("weekly-status");
  await dialog.getByRole("button", { name: "Save" }).click();
  await expect(dialog).toContainText(
    "Rename status-update to weekly-status? Morning brief will follow the new name.",
  );
  await dialog.getByRole("button", { name: "Keep it" }).click();
  expect((await snapshot(page, bot)).skills[0].name).toBe("status-update");
  await dialog.getByRole("button", { name: "Save" }).click();
  await dialog.getByRole("button", { name: "Rename" }).click();
  await expect(dialog).toBeHidden();
  const renamed = await snapshot(page, bot);
  expect(renamed.skills.map((s) => s.name)).toEqual(["weekly-status"]);
  expect(renamed.timers[0].skills).toEqual(["weekly-status"]);

  await panel.getByRole("button", { name: /^weekly-status/ }).click();
  await dialog.getByRole("button", { name: "Delete" }).click();
  await dialog.getByRole("button", { name: "Delete" }).click();
  await expect(dialog).toBeHidden();
  await expect(panel.getByRole("button", { name: /^weekly-status/ })).toHaveCount(0);
  const snap = await snapshot(page, bot);
  expect(snap.skills).toEqual([]);
  expect(snap.timers[0].skills).toEqual([]);
});

test("skills.24 a skill changed in one tab shows in another open tab", async ({ page, reef }) => {
  await open(page, reef);
  const bot = await botId(page, reef);
  await makeSkill(page, reef, bot, "status-update");
  const other = await page.context().newPage();
  await open(other, reef);
  const here = await profile(page, "Skills");
  const there = await profile(other, "Skills");
  const row = (panel: Locator, name: string) =>
    panel.getByRole("button", { name: new RegExp(`^${name}`) });
  await expect(row(there, "status-update")).toBeVisible();

  await here.getByRole("button", { name: "New skill" }).click();
  const dialog = page.getByRole("dialog", { name: "New skill" });
  await dialog.getByLabel("Name").fill("weekly-notes");
  await dialog.getByLabel("When to use it").fill("Writes the weekly notes.");
  await dialog.getByLabel("How to do it").fill("Short.");
  await dialog.getByRole("button", { name: "Create" }).click();
  await expect(row(there, "weekly-notes")).toContainText("Writes the weekly notes.");

  await row(here, "weekly-notes").click();
  const edit = page.getByRole("dialog", { name: "Edit skill" });
  await edit.getByLabel("When to use it").fill("Writes the notes.");
  await edit.getByRole("button", { name: "Save" }).click();
  await expect(row(there, "weekly-notes")).toContainText("Writes the notes.");

  await row(here, "weekly-notes").click();
  await edit.getByRole("button", { name: "Delete" }).click();
  await edit.getByRole("button", { name: "Delete" }).click();
  await expect(row(there, "weekly-notes")).toHaveCount(0);
  await expect(row(there, "status-update")).toBeVisible();

  await open(page, reef);
  const card = await ask(page, "Fold Priya's note into my status skill");
  await card.getByRole("button", { name: "Save it" }).click();
  await expect(row(there, "status-update")).toContainText("with PR links");
  await expect(card).toContainText("Saved skill status-update");
});

test("skills.26 the skill dialog is 1040x760 with the name in mono, a chip per routine, Name beside When to use it and the count under How to do it", async ({
  page,
  reef,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await open(page, reef);
  const bot = await botId(page, reef);
  await makeSkill(page, reef, bot, "status-update", described, lines.join("\n"));
  await makeRoutine(page, reef, bot, ["status-update"]);
  const panel = await profile(page, "Skills");

  await panel.getByRole("button", { name: /^status-update/ }).click();
  const dialog = page.getByRole("dialog", { name: "Edit skill" });
  // The dialog opens from a scale of .98; measure it once open.
  await dialog.evaluate((el) => Promise.all(el.getAnimations().map((a) => a.finished)));
  const size = await dialog.boundingBox();
  expect(Math.round(size?.width ?? 0)).toBe(1040);
  expect(Math.round(size?.height ?? 0)).toBe(760);

  const title = dialog.getByRole("heading", { name: "status-update" });
  const mono = (el: Locator) => el.evaluate((n) => getComputedStyle(n).fontFamily);
  expect(await mono(title)).toBe(await mono(dialog.getByLabel("Name")));
  expect(await mono(title)).not.toBe(await mono(dialog.getByLabel("When to use it")));
  await expect(dialog).toContainText("Reef's skill");
  await expect(dialog.getByRole("button", { name: "Morning brief" })).toBeVisible();

  const name = await dialog.getByLabel("Name").boundingBox();
  const when = await dialog.getByLabel("When to use it").boundingBox();
  const how = await dialog.getByLabel("How to do it").boundingBox();
  expect(Math.round(name?.width ?? 0)).toBe(260);
  expect(when?.y).toBe(name?.y);
  expect(when?.x ?? 0).toBeGreaterThan((name?.x ?? 0) + (name?.width ?? 0));
  expect(how?.y ?? 0).toBeGreaterThan((name?.y ?? 0) + (name?.height ?? 0));
  expect(how?.height ?? 0).toBeGreaterThan(300);
  await expect(dialog).toContainText(`${[...lines.join("\n")].length} / 8,000`);
  await dialog.getByLabel("How to do it").fill("Short.");
  await expect(dialog).toContainText("6 / 8,000");
});

test("skills.27 a routine chip in the skill dialog opens that routine's dialog", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const bot = await botId(page, reef);
  await makeSkill(page, reef, bot, "status-update");
  await makeRoutine(page, reef, bot, ["status-update"]);
  const panel = await profile(page, "Skills");

  await panel.getByRole("button", { name: /^status-update/ }).click();
  const skill = page.getByRole("dialog", { name: "Edit skill" });
  await skill.getByRole("button", { name: "Morning brief" }).click();
  await expect(skill).toBeHidden();
  const routine = page.getByRole("dialog", { name: "Edit routine" });
  await expect(routine).toBeVisible();
  await expect(routine.getByLabel("Name")).toHaveValue("Morning brief");
});

// skills.36 finds the folders Bad_Name and standup#old (names that break the rule) and no-skill-md
// (with no SKILL.md, and named by the routine Morning brief) in the bot's skills folder, beside the skill
// standup.
test("skills.36 a skill folder Reef can't load shows as Broken with only Delete, which asks in place and removes it", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const bot = await botId(page, reef);
  await makeSkill(page, reef, bot, "status-update");
  const panel = await profile(page, "Skills");

  await expect(panel.getByRole("heading", { name: "2 skills" })).toBeVisible();
  const bad = panel.getByRole("group", { name: "Bad_Name" });
  await expect(bad).toContainText(`Broken: ${rule}`);
  const empty = panel.getByRole("group", { name: "no-skill-md" });
  await expect(empty).toContainText("Broken: no SKILL.md in the folder");
  const hashed = panel.getByRole("group", { name: "standup#old" });
  await expect(hashed).toContainText(`Broken: ${rule}`);
  await expect(bad.getByRole("button")).toHaveCount(1);
  await expect(empty.getByRole("button")).toHaveCount(1);
  await expect(panel.getByRole("button", { name: /^Bad_Name/ })).toHaveCount(0);

  await bad.getByRole("button", { name: "Delete" }).click();
  await expect(bad).toContainText("Delete Bad_Name?");
  await bad.getByRole("button", { name: "Keep it" }).click();
  await expect(bad).not.toContainText("Delete Bad_Name?");
  expect((await snapshot(page, bot)).brokenSkills.map((b) => b.name)).toEqual([
    "Bad_Name",
    "no-skill-md",
    "standup#old",
  ]);

  await bad.getByRole("button", { name: "Delete" }).click();
  await bad.getByRole("button", { name: "Delete" }).click();
  await expect(bad).toHaveCount(0);

  await hashed.getByRole("button", { name: "Delete" }).click();
  await hashed.getByRole("button", { name: "Delete" }).click();
  await expect(hashed).toHaveCount(0);
  const kept = await snapshot(page, bot);
  expect(kept.brokenSkills.map((b) => b.name)).toEqual(["no-skill-md"]);
  expect(kept.skills.map((s) => s.name)).toEqual(["standup", "status-update"]);

  await empty.getByRole("button", { name: "Delete" }).click();
  await expect(empty).toContainText(
    "Delete no-skill-md? Morning brief uses it; it will run without it.",
  );
  await empty.getByRole("button", { name: "Delete" }).click();
  await expect(empty).toHaveCount(0);
  const left = await snapshot(page, bot);
  expect(left.brokenSkills).toEqual([]);
  expect(left.timers[0].skills).toEqual([]);
  await expect(panel.getByRole("button", { name: /^standup/ })).toBeVisible();
  await expect(panel.getByRole("button", { name: /^status-update/ })).toBeVisible();
});

test("memory.25 the Memory tab lists the bot's files and opens each read-only", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const panel = await profile(page, "Memory");
  const files = [
    [
      "loops.md",
      "Loops: open promises and people waiting · 3 lines",
      "Sam Kumar waits on the on-call swap",
    ],
    ["done.md", "Done: closed loops and how they closed · 4 lines", "Sent Priya the Q4 numbers"],
    ["restaurants.md", "restaurants · 3 lines", "Bar Tartine"],
    ["progress/dm-sam.md", "Draft DM to Sam Kumar · 3 lines", "the on-call swap is on for Monday"],
    ["done/2026-10.md", "Done in 2026-10 · 3 lines", "Booked the offsite"],
  ];
  for (const [name, about] of files) {
    await expect(panel.getByRole("button", { name: new RegExp(`^${name}`) })).toContainText(about);
  }

  for (const [name, , text] of files) {
    await panel.getByRole("button", { name: new RegExp(`^${name}`) }).click();
    const dialog = page.getByRole("dialog", { name });
    await expect(dialog).toContainText(text);
    await expect(dialog).toContainText("read-only");
    await expect(dialog).toContainText("The bot keeps this file. Ask it in the chat to change it.");
    await expect(dialog.getByRole("textbox")).toHaveCount(0);
    await dialog.getByRole("button", { name: "Close", exact: true }).last().click();
    await expect(dialog).toBeHidden();
  }
});

test("memory.26 a bot's own file opens read-only with its bot named; one that can't load says so", async ({
  page,
  reef,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await open(page, reef);
  const panel = await profile(page, "Memory");

  await panel.getByRole("button", { name: /^loops.md/ }).click();
  const dialog = page.getByRole("dialog", { name: "loops.md" });
  await expect(dialog).toContainText("Reef · read-only");
  await expect(dialog).toContainText("Sam Kumar waits on the on-call swap");
  await expect(
    dialog.getByText("The bot keeps this file. Ask it in the chat to change it."),
  ).toBeVisible();
  await expect(dialog.getByRole("button", { name: "Save" })).toHaveCount(0);
  await settled(dialog);
  await page.screenshot({ path: "test-results/memory-file-readonly.png" });
  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();

  await page.route("**/api/bots/*/memory?file=*", (route) => route.fulfill({ status: 500 }));
  await panel.getByRole("button", { name: /^done.md/ }).click();
  const failed = page.getByRole("dialog", { name: "done.md" });
  await expect(failed.getByRole("alert")).toHaveText("Couldn't open done.md.");
  await expect(failed.getByRole("textbox")).toHaveCount(0);
  await settled(failed);
  await page.screenshot({ path: "test-results/memory-file-error.png" });
  await page.unroute("**/api/bots/*/memory?file=*");
  await failed.getByRole("button", { name: "Try again" }).click();
  await expect(failed).toContainText("read-only");
  await expect(failed.getByRole("alert")).toHaveCount(0);
});
