import { expect, type Page, test } from "@playwright/test";

// backend/e2e/ui_test.go sets REEF_URL and scripts each flow (owner named Sam, the seeded Reef bot
// open). timers.30's model script: call 1 is a tool call mcp__timers__schedule_followup, input
// {"name":"check-ravi","at":<48 hours ahead>,"prompt":"Did Ravi reply?"}; call 2 is the text
// "Follow-up's set.". The flows that run a routine (timers.28, briefs.4, briefs.6) have fake Slack as Claude
// Code's connector, Slack on for Reef, and this model script, which a flow lets go on by fetching
// REEF_RELEASE:
//   call 1: a tool call mcp__owner__notify_owner, input {"text":"Sam is waiting on the on-call swap.","items":[]}
//   call 2: the text "Done.", held until REEF_RELEASE is fetched
// A flow makes its routines and bots through the API, with the page's own cookie, unless it tests
// the Work tab's own controls.
const reefUrl = process.env.REEF_URL ?? "";
const release = () => fetch(process.env.REEF_RELEASE ?? "");
const api = (path: string) => new URL(path, reefUrl).href;
const brief = "Sam is waiting on the on-call swap.";
const nextRun = /next (today|Mon|Tue|Wed|Thu|Fri|Sat|Sun) \d{1,2}:\d{2}$/;

async function open(page: Page) {
  await page.goto(reefUrl);
  await expect(page.getByRole("textbox", { name: "Message" })).toBeVisible();
}

async function botId(page: Page, name: string): Promise<number> {
  const bots: { id: number; name: string }[] = await (
    await page.request.get(api("/api/bots"))
  ).json();
  return bots.filter((b) => b.name === name)[0].id;
}

async function makeBot(page: Page, name: string): Promise<number> {
  const res = await page.request.post(api("/api/bots"), { data: { name, look: "octopus" } });
  expect(res.status()).toBe(201);
  return (await res.json()).id;
}

async function makeRoutine(page: Page, bot: number, name = "Morning brief"): Promise<number> {
  const res = await page.request.post(api(`/api/bots/${bot}/timers`), {
    data: {
      name,
      schedule: "weekdays 08:30",
      prompt: "Read #eng since the last brief.",
      paused: false,
    },
  });
  expect(res.status()).toBe(201);
  return (await res.json()).id;
}

async function runNow(page: Page, bot: number, timer: number) {
  const res = await page.request.post(api(`/api/bots/${bot}/timers/${timer}/run`));
  expect(res.status()).toBe(202);
}

const drawer = (page: Page) => page.getByRole("complementary", { name: "Bot", exact: true });
const editor = (page: Page) => page.getByRole("dialog", { name: "Routine" });
const log = (page: Page) => page.getByRole("log", { name: "Messages" });
const bots = (page: Page) => page.getByRole("navigation", { name: "Bots" }).getByRole("link");
const row = (page: Page, name: string | RegExp) => drawer(page).getByRole("button", { name });
const unread = (page: Page, name: string) =>
  bots(page)
    .filter({ hasText: new RegExp(`^${name}`) })
    .getByRole("img", { name: "Unread" });

async function openWork(page: Page) {
  await page.getByRole("button", { name: "Reef" }).click();
  await drawer(page).getByRole("tab", { name: "Work" }).click();
}

test("timers.25 Work lists each routine with its schedule and next run, and a switch pauses it", async ({
  page,
}) => {
  await open(page);
  await makeRoutine(page, await botId(page, "Reef"));
  await openWork(page);

  const morning = row(page, /Morning brief/);
  await expect(morning).toContainText("Weekdays 8:30");
  await expect(morning).toContainText(nextRun);
  const pause = drawer(page).getByRole("switch", { name: "Morning brief on" });
  await expect(pause).toBeChecked();

  await pause.click();
  await expect(pause).not.toBeChecked();
  await expect(morning).toContainText("Weekdays 8:30 · paused");
  await expect(morning).not.toContainText("next");

  await pause.click();
  await expect(pause).toBeChecked();
  await expect(morning).toContainText(nextRun);
});

test("timers.26 + New routine opens Weekdays 9:00 and writes nothing until Create routine", async ({
  page,
}) => {
  await open(page);
  await openWork(page);
  await drawer(page).getByRole("button", { name: "+ New routine" }).click();

  await expect(editor(page).getByRole("radio", { name: "Weekdays" })).toBeChecked();
  await expect(editor(page).getByRole("textbox", { name: "At", exact: true })).toHaveValue("09:00");
  await expect(editor(page).getByRole("textbox", { name: "Name" })).toHaveValue("");
  await expect(editor(page).getByText("Saved")).toHaveCount(0);
  await expect(editor(page).getByText(/^Next:/)).toHaveCount(0);
  await expect(editor(page).getByRole("button", { name: "Run now" })).toHaveCount(0);

  await editor(page).getByRole("textbox", { name: "Name" }).fill("Morning brief");
  await editor(page).getByRole("button", { name: "Close" }).click();
  await expect(drawer(page).getByRole("switch")).toHaveCount(0);
  await page.waitForTimeout(1000);
  await expect(drawer(page).getByRole("switch")).toHaveCount(0);

  await drawer(page).getByRole("button", { name: "+ New routine" }).click();
  await editor(page).getByRole("textbox", { name: "Name" }).fill("Morning brief");
  await editor(page)
    .getByRole("textbox", { name: "What to do" })
    .fill("Read #eng since the last brief.");
  await editor(page).getByRole("button", { name: "Create routine" }).click();

  await expect(editor(page).getByRole("button", { name: "Run now" })).toBeVisible();
  await expect(editor(page).getByRole("button", { name: "Delete routine" })).toBeVisible();
  await expect(editor(page).getByRole("button", { name: "Create routine" })).toHaveCount(0);
  await expect(editor(page).getByRole("heading", { name: "Morning brief" })).toBeVisible();
  await expect(editor(page).getByText(/^Next:/)).toBeVisible();

  await editor(page).getByRole("button", { name: "Close" }).click();
  await expect(row(page, /Morning brief/)).toContainText("Weekdays 9:00");
});

test("timers.27 the editor opens as a modal over the list; an edit saves on change, a bad schedule shows the server's error and keeps what was typed", async ({
  page,
}) => {
  await open(page);
  await makeRoutine(page, await botId(page, "Reef"));
  await openWork(page);
  await row(page, /Morning brief/).click();
  await expect(editor(page)).toBeVisible();
  await expect(drawer(page).getByRole("button", { name: "+ New routine" })).toBeVisible();
  await expect(editor(page).getByText("Saved")).toHaveCount(0);

  await editor(page).getByRole("textbox", { name: "Name" }).fill("Dawn brief");
  await expect(editor(page).getByText("Saved")).toBeVisible();
  await expect(editor(page).getByRole("heading", { name: "Dawn brief" })).toBeVisible();

  await editor(page).getByRole("radio", { name: "Every" }).click();
  await expect(editor(page).getByRole("radio", { name: "Every" })).toBeChecked();
  await editor(page).getByRole("textbox", { name: "Every", exact: true }).fill("30");
  await editor(page).getByRole("button", { name: "Close" }).click();
  await expect(editor(page)).toHaveCount(0);
  await expect(row(page, /Dawn brief/)).toContainText("Every 30 min");

  await row(page, /Dawn brief/).click();
  await page.keyboard.press("Escape");
  await expect(editor(page)).toHaveCount(0);

  await row(page, /Dawn brief/).click();
  await editor(page).getByRole("radio", { name: "Daily" }).click();
  const at = editor(page).getByRole("textbox", { name: "At", exact: true });
  await at.fill("25:99");
  await expect(editor(page).getByRole("alert")).toBeVisible();
  await expect(at).toHaveValue("25:99");

  await at.fill("07:15");
  await expect(editor(page).getByRole("alert")).toHaveCount(0);
  await editor(page).getByRole("button", { name: "Close" }).click();
  await expect(row(page, /Dawn brief/)).toContainText("Daily 7:15");
});

test("timers.28 Run now starts one run and the brief lands in the chat, the next slot unchanged", async ({
  page,
}) => {
  await open(page);
  await makeRoutine(page, await botId(page, "Reef"));
  await openWork(page);
  const before = await row(page, /Morning brief/).textContent();
  await row(page, /Morning brief/).click();

  await editor(page).getByRole("button", { name: "Run now" }).click();
  await release();
  await expect(log(page).getByRole("button", { name: "Open Morning brief routine" })).toBeVisible();
  await expect(log(page)).toContainText(brief);

  await editor(page).getByRole("button", { name: "Close" }).click();
  expect(await row(page, /Morning brief/).textContent()).toBe(before);
});

test("timers.29 Delete routine asks in place and removes the routine", async ({ page }) => {
  await open(page);
  await makeRoutine(page, await botId(page, "Reef"));
  await openWork(page);
  await row(page, /Morning brief/).click();

  await editor(page).getByRole("button", { name: "Delete routine" }).click();
  await editor(page).getByRole("button", { name: "Cancel" }).click();
  await expect(editor(page).getByRole("button", { name: "Delete routine" })).toBeVisible();

  await editor(page).getByRole("button", { name: "Delete routine" }).click();
  await editor(page).getByRole("button", { name: "Delete", exact: true }).click();
  await expect(drawer(page).getByRole("button", { name: "+ New routine" })).toBeVisible();
  await expect(row(page, /Morning brief/)).toHaveCount(0);
  await expect(drawer(page).getByRole("switch")).toHaveCount(0);
});

test("timers.30 Work lists a follow-up with when it runs, and Cancel removes it with no card", async ({
  page,
}) => {
  await open(page);
  await page.getByRole("textbox", { name: "Message" }).fill("Check on Ravi in two days");
  await page.getByRole("button", { name: "Send" }).click();
  await expect(log(page)).toContainText("Follow-up's set.");
  await openWork(page);

  const followup = drawer(page).getByText("check-ravi", { exact: true });
  await expect(followup).toBeVisible();
  await expect(
    drawer(page).getByText(/^(today|Mon|Tue|Wed|Thu|Fri|Sat|Sun) \d{1,2}:\d{2} · once$/),
  ).toBeVisible();

  await drawer(page).getByRole("button", { name: "Cancel check-ravi" }).click();
  await expect(followup).toHaveCount(0);
  await expect(drawer(page).getByText("None yet")).toBeVisible();
  await expect(page.locator("[data-card]")).toHaveCount(0);
});

test("briefs.4 a brief sits under a badge in the bot's colour, and the badge opens its routine in Work", async ({
  page,
}) => {
  await open(page);
  const reef = await botId(page, "Reef");
  await runNow(page, reef, await makeRoutine(page, reef));
  await release();

  const badge = log(page).getByRole("button", { name: "Open Morning brief routine" });
  await expect(badge).toBeVisible();
  await expect(badge).toHaveText(/^Morning brief · (1?\d|2[0-3]):[0-5]\d$/);
  await expect(badge).toHaveAttribute("style", /--bot: var\(--color-bot-\w+\)/);
  await expect(log(page).locator('[data-from="bot"]').filter({ hasText: brief })).toBeVisible();
  await expect(drawer(page)).toBeHidden();

  await badge.click();
  await expect(drawer(page)).toBeVisible();
  await expect(drawer(page).getByRole("tab", { name: "Work", selected: true })).toBeVisible();
  await expect(editor(page).getByRole("heading", { name: "Morning brief" })).toBeVisible();
});

test("briefs.6 a brief in a bot that is not open marks it unread until its chat is opened", async ({
  page,
}) => {
  await open(page);
  const reef = await botId(page, "Reef");
  await makeBot(page, "Ada");
  await runNow(page, reef, await makeRoutine(page, reef));
  await bots(page).filter({ hasText: /^Ada/ }).click();
  await expect(page.getByRole("button", { name: "Ada" })).toBeVisible();
  await expect(unread(page, "Reef")).toHaveCount(0);

  await release();
  await expect(unread(page, "Reef")).toBeVisible();
  await expect(unread(page, "Ada")).toHaveCount(0);

  await bots(page).filter({ hasText: /^Reef/ }).click();
  await expect(log(page)).toContainText(brief);
  await expect(unread(page, "Reef")).toHaveCount(0);
  await bots(page).filter({ hasText: /^Ada/ }).click();
  await expect(page.getByRole("button", { name: "Ada" })).toBeVisible();
  await expect(unread(page, "Reef")).toHaveCount(0);
});
