import { expect, type Page, test } from "@playwright/test";

// The replies are scripted in backend/e2e/ui_test.go, which sets REEF_URL. Fetching REEF_RELEASE
// lets a held reply go on.
const reefUrl = process.env.REEF_URL ?? "";
const release = () => fetch(process.env.REEF_RELEASE ?? "");

async function open(page: Page) {
  await page.goto(reefUrl);
  await expect(page.getByRole("textbox", { name: "Message" })).toBeVisible();
}

async function send(page: Page, text: string) {
  await page.getByRole("textbox", { name: "Message" }).fill(text);
  await page.getByRole("button", { name: "Send" }).click();
}

const owner = (page: Page, text: string) =>
  page.locator('[data-from="owner"]').filter({ hasText: text });
const bot = (page: Page, text: string) =>
  page.locator('[data-from="bot"]').filter({ hasText: text });

test("chat.8 a reply streams in and stays", async ({ page }) => {
  await open(page);
  await send(page, "anything urgent?");
  await expect(owner(page, "anything urgent?")).toBeVisible();

  await expect(bot(page, "Morning")).toBeVisible();
  await expect(page.getByRole("button", { name: "Stop" })).toBeVisible();
  await expect(bot(page, "Nothing urgent today.")).toBeHidden();
  await release();

  await expect(bot(page, "Morning. Nothing urgent today.")).toBeVisible();
  await expect(page.getByRole("button", { name: "Stop" })).toBeHidden();
  await page.screenshot({ path: "test-results/chat.png" });
});

test("chat.12 reload keeps the history", async ({ page }) => {
  await open(page);
  await send(page, "hi");
  await expect(bot(page, "Kept.")).toBeVisible();

  await page.reload();
  await expect(owner(page, "hi")).toBeVisible();
  await expect(bot(page, "Kept.")).toBeVisible();
});

test("chat.15 Stop ends the run", async ({ page }) => {
  await open(page);
  await send(page, "talk");
  await expect(bot(page, "This go")).toBeVisible();

  await page.getByRole("button", { name: "Stop" }).click();
  await expect(bot(page, "This go")).toBeHidden();
  await expect(owner(page, "talk")).toContainText("stopped");
  await expect(page.getByRole("button", { name: "Stop" })).toBeHidden();
  await expect(page.getByRole("button", { name: "Send" })).toBeEnabled();
});
