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
//
// chat.31 only reads the card. cards.18 sends two messages: the first card is sent unedited (call 3
// sends "Shipping 4.2 today" through Slack's send tool, call 4 is any closing text), and the
// second card, made by calls 5 and 6, is discarded.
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
  await expect(card(page)).toContainText("Eng team · eng");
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

test("chat.31 a Slack send card shows the Slack logo before Slack message", async ({ page }) => {
  await open(page);
  await ask(page);

  const title = card(page).getByText("Slack message", { exact: true });
  await expect(title).toBeVisible();
  const logo = card(page).locator('svg[viewBox="0 0 54 54"]');
  await expect(logo).toBeVisible();
  const [at, over] = [await logo.boundingBox(), await title.boundingBox()];
  expect(at && over && at.x + at.width <= over.x).toBe(true);
  await expect(logo.locator("path").first()).toHaveAttribute("fill", "var(--color-slack-pink)");
  await expect(card(page).getByText("Needs your OK", { exact: true })).toBeVisible();
  await page.screenshot({ path: "test-results/cards-send.png" });
});

test("cards.18 an ended card shows one outcome line in place of its buttons", async ({ page }) => {
  await open(page);
  await ask(page);
  const sent = card(page).first();
  await sent.getByRole("button", { name: "Send" }).click();
  await expect(sent).toContainText(/Sent to Eng team · \d{1,2}:\d{2}$/);
  await expect(sent.getByRole("button")).toHaveCount(0);
  await expect(sent.locator("p").last()).toHaveCSS("color", "rgb(126, 224, 164)");

  await ask(page);
  await expect(card(page)).toHaveCount(2);
  const dropped = card(page).last();
  await dropped.getByRole("button", { name: "Discard" }).click();
  await expect(dropped).toContainText("Discarded");
  await expect(dropped.getByRole("button")).toHaveCount(0);
  await expect(dropped.locator("p").last()).toHaveCSS("color", "rgb(155, 155, 155)");
  await page.screenshot({ path: "test-results/cards-outcomes.png" });
});
