import { expect, test } from "@playwright/test";

// backend/e2e/ui_test.go sets REEF_URL and scripts the flow (owner named Sam, the seeded Reef bot
// open). The model script, started by the message the flow sends:
//   call 1: a tool call mcp__routines__set_routine, input
//           {"name":"Morning brief","schedule":"weekdays 08:30","prompt":"Read #eng since the last brief."}
//   call 2: the text "Card's up."
const reefUrl = process.env.REEF_URL ?? "";

test("timers.19 set_routine makes a routine card, Set it ends it and the routine shows in Work", async ({
  page,
}) => {
  await page.goto(reefUrl);
  await page.getByRole("textbox", { name: "Message" }).fill("Brief me every weekday at 8:30");
  await page.getByRole("button", { name: "Send" }).click();

  const card = page.locator("[data-card]");
  await expect(card).toContainText("Needs your OK");
  await expect(card).toContainText("New routine · Morning brief");
  await expect(card).toContainText(
    /Weekdays 8:30 · first run (today|Mon|Tue|Wed|Thu|Fri|Sat|Sun) 8:30/,
  );
  await expect(card).toContainText("“Read #eng since the last brief.”");
  await expect(card.getByRole("button", { name: "Edit first" })).toBeVisible();
  await expect(card.getByRole("button", { name: "Discard" })).toBeVisible();

  await card.getByRole("button", { name: "Set it" }).click();
  await expect(card).toContainText("Routine set: Morning brief, weekdays 8:30");
  await expect(card.getByRole("button")).toHaveCount(0);

  await page.getByRole("button", { name: "Reef" }).click();
  const drawer = page.getByRole("complementary", { name: "Bot", exact: true });
  await drawer.getByRole("tab", { name: "Work" }).click();
  await expect(drawer.getByRole("button", { name: /Morning brief/ })).toContainText(
    "Weekdays 8:30",
  );
});
