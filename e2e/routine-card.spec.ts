import { expect, test } from "./fixtures";

// backend/e2e/ui_test.go scripts the flow (owner named Sam, the seeded Reef bot
// open). The model script, started by the message the flow sends:
//   call 1: a tool call that reads #eng, so what follows waits on a card
//   call 2: a tool call mcp__routines__set_routine, input
//           {"name":"Morning brief","schedule":"weekdays 08:30","prompt":"Read #eng since the last brief."}
//   call 3: the text "Card's up."
// Four more messages each get a set_routine call for Morning brief and "Card's up.": daily 09:15 with
// the same instruction (calls 4, 5); the same, with "paused":true (6, 7); with "rename_to":"Dawn brief"
// (8, 9); "Dawn brief" with "remove":true (10, 11).

test("timers.67 set_routine makes a routine card, Set it ends it and the routine shows in the side panel", async ({
  page,
  reef,
}) => {
  await page.goto(reef.url);
  await page.getByRole("textbox", { name: "Message" }).fill("Brief me every weekday at 8:30");
  await page.getByRole("button", { name: "Send" }).click();

  const cards = page.locator("[data-card]");
  const card = cards.last();
  await expect(card).toContainText("Not set yet");
  await expect(card).toContainText("New routine");
  await expect(card).toContainText("Morning brief");
  await expect(card).toContainText(
    /Weekdays 8:30 · first run (today|Mon|Tue|Wed|Thu|Fri|Sat|Sun) 8:30/,
  );
  await expect(card).toContainText("“Read #eng since the last brief.”");
  await expect(card.getByRole("button", { name: "Edit first" })).toBeVisible();
  await expect(card.getByRole("button", { name: "Discard" })).toBeVisible();

  await card.getByRole("button", { name: "Set it" }).click();
  await expect(card).toContainText("Routine set: Morning brief · weekdays 8:30");
  await expect(card.getByRole("button")).toHaveCount(0);

  await page.getByRole("button", { name: "Show side panel" }).click();
  const panel = page.getByRole("complementary", { name: "Reef's work" });
  await expect(panel.getByRole("button", { name: /Morning brief/ })).toContainText("Weekdays 8:30");

  const ask = async (text: string, count: number) => {
    await page.getByRole("textbox", { name: "Message" }).fill(text);
    await page.getByRole("button", { name: "Send" }).click();
    await expect(cards).toHaveCount(count);
    return cards.last();
  };

  const change = await ask("Make it daily", 2);
  await expect(change).toContainText("Change routine");
  await expect(change.locator("s")).toHaveText("Weekdays 8:30");
  await expect(change).toContainText("Daily 9:15");
  await expect(change).toContainText("Instruction unchanged.");
  await change.getByRole("button", { name: "Set it" }).click();
  await expect(change).toContainText("Routine set: Morning brief · daily 9:15");

  const pause = await ask("Pause it", 3);
  await expect(pause).toContainText("Pause routine");
  await expect(pause).toContainText("Daily 9:15 · paused");
  await expect(pause.locator("s")).toHaveCount(0);
  await pause.getByRole("button", { name: "Set it" }).click();
  await expect(pause).toContainText("Routine set: Morning brief · daily 9:15 · paused");
  await expect(panel.getByRole("button", { name: /Morning brief/ })).toContainText("Paused");

  const rename = await ask("Call it Dawn brief", 4);
  await expect(rename).toContainText("Change routine");
  await expect(rename.locator("s")).toHaveText("Morning brief");
  await expect(rename).toContainText("→ Dawn brief");
  await rename.getByRole("button", { name: "Set it" }).click();
  await expect(rename).toContainText("Routine set: Dawn brief · daily 9:15");
  await expect(panel.getByRole("button", { name: /Dawn brief/ })).toContainText("Daily 9:15");

  const remove = await ask("Drop it", 5);
  await expect(remove).toContainText("Remove routine");
  await expect(remove).toContainText("Not removed yet");
  await expect(remove).toContainText("Dawn brief");
  await expect(remove).not.toContainText("Daily 9:15");
  await expect(remove).not.toContainText("When");
  await expect(remove).not.toContainText("Does");
  await remove.getByRole("button", { name: "Set it" }).click();
  await expect(remove).toContainText("Routine removed: Dawn brief");
  await expect(panel.getByText("No routines yet")).toBeVisible();
});

test("cards.60 a pending routine card says its instruction's source is off and offers Turn on", async ({
  page,
  reef,
}) => {
  await page.goto(reef.url);
  await page.getByRole("textbox", { name: "Message" }).fill("Brief me on eng");
  await page.getByRole("button", { name: "Send" }).click();

  const card = page.locator("[data-card]");
  await expect(card).toContainText("New routine");
  await expect(card).toContainText("Slack is off");
  const turnOn = card.getByRole("button", { name: "Turn on Slack" });
  await expect(turnOn).toBeEnabled();
  await page.screenshot({ path: "test-results/cards-routine-needs.png" });
  await turnOn.click();
  await expect(card).not.toContainText("Slack is off");
  await expect(card.getByRole("button", { name: "Set it" })).toBeVisible();
});
