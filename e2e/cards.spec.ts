import { expect, type Page, test } from "@playwright/test";

// backend/e2e/ui_test.go sets REEF_URL and scripts each flow (owner named Sam, fake Slack
// connected, the seeded Reef bot open). Both flows need the same model script:
//   call 1: a tool call mcp__send__send_message, input {"channel":"eng","to":"Eng team","text":"Shipping 4.2 today"}
//   call 2: the text "Card's up."
// The message the flow sends ("Tell eng we ship 4.2") is what triggers it.
//
// cards.3 also scripts the send run that Send starts, which must carry the edited text: call 3
// sends "Shipping 4.2 today, 10am" through Slack's send tool, then call 4 is any closing text.
// cards.11 only discards, so it needs no call 3.
const reefUrl = process.env.REEF_URL ?? "";

async function open(page: Page) {
  await page.goto(reefUrl);
  await expect(page.getByRole("textbox", { name: "Message" })).toBeVisible();
}

async function ask(page: Page) {
  await page.getByRole("textbox", { name: "Message" }).fill("Tell eng we ship 4.2");
  await page.getByRole("button", { name: "Send" }).click();
}

const card = (page: Page) => page.locator("[data-card]");

test("cards.3 Edit first sends the edited text, and the card shows Edited and sent", async ({
  page,
}) => {
  await open(page);
  await ask(page);
  await expect(card(page)).toContainText("Shipping 4.2 today");
  await expect(card(page)).toContainText("Eng team (eng)");
  await expect(card(page).getByRole("button", { name: "Send" })).toBeVisible();
  await expect(card(page).getByRole("button", { name: "Discard" })).toBeVisible();

  await card(page).getByRole("button", { name: "Edit" }).click();
  await card(page).getByRole("textbox", { name: "Card text" }).fill("Shipping 4.2 today, 10am");
  await card(page).getByRole("button", { name: "Send" }).click();

  await expect(card(page)).toContainText("Edited and sent");
  await expect(card(page)).toContainText("Shipping 4.2 today, 10am");
  await expect(card(page).getByRole("button")).toHaveCount(0);
});

test("cards.11 a card answered in one tab shows its outcome in the other with no reload", async ({
  page,
}) => {
  await open(page);
  const other = await page.context().newPage();
  await other.goto(page.url());
  await expect(other.getByRole("textbox", { name: "Message" })).toBeVisible();

  await ask(page);
  await expect(card(page)).toContainText("Shipping 4.2 today");
  await expect(card(other)).toContainText("Shipping 4.2 today");
  await expect(card(other).getByRole("button", { name: "Discard" })).toBeVisible();

  await card(page).getByRole("button", { name: "Discard" }).click();
  await expect(card(page)).toContainText("Discarded");
  await expect(card(other)).toContainText("Discarded");
  await expect(card(other).getByRole("button")).toHaveCount(0);
});
