import type { Locator, Page } from "@playwright/test";
import { expect, type Reef, test } from "./fixtures";

// backend/e2e/ui_test.go scripts each flow (owner named Sam, the seeded Reef bot open). The message
// the flow sends starts the model script, and every call in it but cards.76's applies at once:
//   cards.74: remember "Likes oat milk" on me.md, edit_memory that removes "- Reviews PRs at 9",
//     set_persona, set_routine "Morning brief", schedule_followup "check-ravi", set_skill
//     "status-update" (the spec makes it first), then "All done.".
//   cards.75: remember "Likes oat milk" on me.md, then "All done.".
//   cards.76: a read of #eng, so the remember after it waits on a card, then "All done.".
//   cards.77: set_routine "Eng brief" whose instruction names #eng, with the bot's Slack off.

const persona = "You keep Sam on top of Slack.";
const steps = "1. Read loops.md.\n2. Shipped, Blocked, Next.";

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

async function send(page: Page) {
  await page.getByRole("textbox", { name: "Message" }).fill("Sort these out");
  await page.getByRole("button", { name: "Send" }).click();
}

async function writeMe(page: Page, reef: Reef, change: (text: string) => string) {
  const file = await (await page.request.get(reef.api("/api/shared-memory/me.md"))).json();
  const res = await page.request.put(reef.api("/api/shared-memory/me.md"), {
    data: { name: "me.md", text: change(file.text), hash: file.hash },
  });
  expect(res.ok()).toBe(true);
}

const cards = (page: Page) => page.locator("[data-card]");
const button = (card: Locator, name: string) => card.getByRole("button", { name, exact: true });
const words = (card: Locator, text: string | RegExp) => card.getByText(text, { exact: true });
const panel = (page: Page) => page.getByRole("complementary", { name: "Reef's work" });

test("cards.74 each change applied at once shows its line, Show and Undo, and Undo puts it back, also after a reload", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const id = await botId(page, reef);
  await writeMe(page, reef, (text) => `${text}- Reviews PRs at 9\n`);
  const made = await page.request.post(reef.api(`/api/bots/${id}/skills`), {
    data: { name: "status-update", description: "Writes the status update.", text: steps },
  });
  expect(made.status()).toBe(201);
  const set = await page.request.patch(reef.api(`/api/bots/${id}`), { data: { persona } });
  expect(set.ok()).toBe(true);
  await page.reload();
  await send(page);
  await expect(page.getByRole("log").getByText("All done.")).toBeVisible();
  await expect(cards(page)).toHaveCount(6);
  const [added, forgot, job, routine, followup, skill] = [0, 1, 2, 3, 4, 5].map((n) =>
    cards(page).nth(n),
  );
  const lines: [Locator, string | RegExp][] = [
    [added, "Remembered: Likes oat milk"],
    [forgot, "Forgot: - Reviews PRs at 9"],
    [job, "Job and voice set"],
    [routine, "Routine set: Morning brief · weekdays 8:30"],
    [followup, /^Follow-up set: .+ 9:00$/],
    [skill, "Saved skill status-update"],
  ];
  for (const [card, line] of lines) {
    await expect(words(card, line)).toBeVisible();
    await expect(button(card, "Show")).toHaveAttribute("aria-expanded", "false");
    await expect(button(card, "Undo")).toBeEnabled();
  }

  await button(added, "Show").click();
  await expect(button(added, "Hide")).toHaveAttribute("aria-expanded", "true");
  await expect(words(added, "Likes oat milk")).toBeVisible();
  await expect(added).not.toContainText("Replaces:");
  await expect(added.getByRole("textbox")).toHaveCount(0);
  await button(added, "Hide").click();
  await expect(words(added, "Likes oat milk")).toHaveCount(0);
  await button(forgot, "Show").click();
  await expect(forgot.getByText("Replaces: - Reviews PRs at 9")).toBeVisible();
  await button(job, "Show").click();
  await expect(job.locator("mark")).toHaveText("You also track #releases.");
  await button(routine, "Show").click();
  await expect(routine).toContainText("Weekdays 8:30");
  await expect(routine).toContainText("“Say good morning.”");
  await button(followup, "Show").click();
  await expect(followup).toContainText("· once");
  await expect(followup).toContainText("“Did Ravi reply?”");
  // The last card of a chat taller than the window: its box must not open below the fold.
  await button(skill, "Show").click();
  await expect(skill.locator("ins")).toBeInViewport();
  await expect(skill.locator("del")).toHaveText("2. Shipped, Blocked, Next.");
  await expect(skill.locator("ins")).toHaveText("2. Blocked first, then Shipped.");

  await page.getByRole("button", { name: "Show side panel" }).click();
  const routines = panel(page).getByRole("region", { name: "Routines", exact: true });
  const next = panel(page).getByRole("region", { name: "Up next", exact: true });
  await expect(routines).toContainText("Morning brief");
  await expect(next).toContainText("check-ravi");
  // Newest first: a removed line goes back between its two neighbours, and one of them is the line
  // the older me.md card added.
  for (const [card, line] of [...lines].reverse()) {
    await button(card, "Undo").click();
    const undone = typeof line === "string" ? `Undone: ${line}` : /^Undone: Follow-up set: /;
    await expect(words(card, undone)).toBeVisible();
    await expect(button(card, "Undo")).toHaveCount(0);
    await expect(card.getByRole("button", { name: /^(Show|Hide)$/ })).toBeVisible();
  }
  await expect(panel(page).getByText("No routines yet")).toBeVisible();
  await expect(next).not.toContainText("check-ravi");

  await page.getByRole("link", { name: "Open Reef's profile" }).click();
  await expect(page.getByRole("tabpanel").locator("p")).toHaveText([persona]);
  await page.getByRole("tab", { name: "Skills" }).click();
  await page
    .getByRole("tabpanel")
    .getByRole("button", { name: /status-update/ })
    .click();
  await expect(page.getByRole("dialog").getByLabel("How to do it")).toHaveValue(steps);
  await page.keyboard.press("Escape");
  await page.goBack();

  await page.getByRole("button", { name: "Settings" }).click();
  const settings = page.getByRole("dialog", { name: "Settings" });
  await settings.getByRole("button", { name: "Shared memory" }).click();
  await settings.getByRole("button", { name: "Edit me.md" }).click();
  const me = page.getByRole("dialog", { name: "me.md" }).getByRole("textbox", { name: "me.md" });
  await expect(me).toHaveValue(/\n- Reviews PRs at 9\n$/);
  await expect(me).not.toHaveValue(/oat milk/);

  await page.reload();
  await expect(cards(page)).toHaveCount(6);
  await expect(words(cards(page).nth(0), "Undone: Remembered: Likes oat milk")).toBeVisible();
  await expect(words(cards(page).nth(2), "Undone: Job and voice set")).toBeVisible();
  await expect(cards(page).getByRole("button", { name: "Show" })).toHaveCount(6);
  await expect(cards(page).getByRole("button", { name: "Undo" })).toHaveCount(0);
});

test("cards.75 a refused Undo says why, with the three texts, and can be tried again", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await send(page);
  const card = cards(page);
  await expect(words(card, "Remembered: Likes oat milk")).toBeVisible();
  const more = Array.from({ length: 40 }, (_, i) => `- Fact ${i}\n`).join("");
  await writeMe(page, reef, (text) => text.replace("oat milk", "soy milk") + more);

  await button(card, "Undo").click();
  await expect(card.getByRole("alert")).toHaveText("Couldn't undo: it was changed since.");
  const text = (label: string) => card.getByRole("region", { name: label }).locator("p");
  await expect(text("Before")).toHaveText("None");
  await expect(text("What the bot saved")).toContainText("Likes oat milk");
  await expect(text("Now")).toContainText("Likes soy milk");
  await expect(text("Now")).toContainText("Fact 39");
  const [shown, all] = await text("Now").evaluate((el) => [el.clientHeight, el.scrollHeight]);
  expect(shown).toBeLessThanOrEqual(160);
  expect(all).toBeGreaterThan(shown);
  await expect(card.getByRole("alert")).toBeInViewport();
  await expect(button(card, "Undo")).toBeEnabled();

  let answer = () => {};
  const held = new Promise<void>((resolve) => {
    answer = resolve;
  });
  await page.route("**/undo", async (route) => {
    await held;
    await route.abort();
  });
  await button(card, "Undo").click();
  await expect(button(card, "Undo")).toBeDisabled();
  answer();
  await expect(card.getByRole("alert")).toHaveText(
    "Couldn't undo: Reef lost its connection. Try again.",
  );
  await page.unroute("**/undo");

  await writeMe(page, reef, (text) => text.replace("soy milk", "oat milk"));
  await button(card, "Undo").click();
  await expect(words(card, "Undone: Remembered: Likes oat milk")).toBeVisible();
  await expect(card.getByRole("alert")).toHaveCount(0);
  await expect(card.getByRole("region")).toHaveCount(0);
});

test("cards.76 a card the owner clicked has no Show and no Undo", async ({ page, reef }) => {
  await open(page, reef);
  await send(page);
  await button(cards(page), "Approve").click();
  await expect(cards(page)).toHaveText("Remembered");
  await expect(cards(page).getByRole("button")).toHaveCount(0);
  await page.reload();
  await expect(cards(page)).toHaveText("Remembered");
  await expect(cards(page).getByRole("button")).toHaveCount(0);
});

test("cards.77 a routine set with no click offers Turn on for a source that is off, until it is undone", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await send(page);
  const card = cards(page);
  await expect(words(card, "Routine set: Eng brief · daily 9:00")).toBeVisible();
  await expect(card).toContainText("Slack is off");
  await expect(card.getByRole("button", { name: "Turn on Slack" })).toBeEnabled();
  await button(card, "Undo").click();
  await expect(words(card, "Undone: Routine set: Eng brief · daily 9:00")).toBeVisible();
  await expect(card).not.toContainText("Slack is off");
});
