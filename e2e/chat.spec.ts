import { expect, type Page, test } from "@playwright/test";

// The replies are scripted in backend/e2e/ui_test.go, which sets REEF_URL. Fetching REEF_RELEASE
// lets a held reply go on; REEF_ANSWERING waits until model call n has begun its reply.
const reefUrl = process.env.REEF_URL ?? "";
const release = () => fetch(process.env.REEF_RELEASE ?? "");
const answering = (call: number) => fetch(`${process.env.REEF_ANSWERING}?call=${call}`);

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

test("chat.28 while a run works only its status shows, then the whole reply once", async ({
  page,
}) => {
  await open(page);
  await send(page, "anything urgent?");
  await expect(owner(page, "anything urgent?")).toBeVisible();

  await expect(bot(page, "Checking your notes…")).toBeVisible();
  await expect(page.getByRole("button", { name: "Stop" })).toBeVisible();
  await answering(2);
  await expect(bot(page, "Let me look")).toBeHidden();
  await expect(bot(page, "Morning")).toBeHidden();
  await release();

  await expect(bot(page, "Morning. Nothing urgent today.")).toBeVisible();
  await expect(page.getByRole("button", { name: "Stop" })).toBeHidden();
  await expect(bot(page, "Let me look")).toBeHidden();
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
  await answering(1);

  await page.getByRole("button", { name: "Stop" }).click();
  await expect(bot(page, "This go")).toBeHidden();
  await expect(owner(page, "talk")).toContainText("stopped");
  await expect(page.getByRole("button", { name: "Stop" })).toBeHidden();
  await page.getByRole("textbox", { name: "Message" }).fill("again");
  await expect(page.getByRole("button", { name: "Send" })).toBeEnabled();
});

test("chat.22 Enter sends, Shift+Enter adds a line, Send needs text, Stop while working", async ({
  page,
}) => {
  await open(page);
  const box = page.getByRole("textbox", { name: "Message" });
  const sendButton = page.getByRole("button", { name: "Send" });
  const stop = page.getByRole("button", { name: "Stop" });
  await expect(box).toHaveAttribute("placeholder", "Message Reef");
  await expect(sendButton).toBeDisabled();

  await box.fill("first line");
  await expect(sendButton).toBeEnabled();
  await box.press("Shift+Enter");
  await box.pressSequentially("second line");
  await expect(box).toHaveValue("first line\nsecond line");
  await expect(stop).toBeHidden();

  await box.press("Enter");
  await expect(box).toHaveValue("");
  await expect
    .poll(() => owner(page, "first line").locator("p").textContent())
    .toBe("first line\nsecond line");
  await expect(stop).toBeVisible();
  await expect(box).toHaveAttribute("placeholder", "Working…");

  await release();
  await expect(bot(page, "Got both lines.")).toBeVisible();
  await expect(stop).toBeHidden();
});

test("chat.26 a waiting message says when it is tried again, then the reply comes", async ({
  page,
}) => {
  await open(page);
  await send(page, "hello");
  const waiting = owner(page, "hello").getByText(/^Waiting to try again at /);
  await expect(waiting).toBeVisible();
  await expect(bot(page, "Back.")).toBeVisible();
  await expect(waiting).toBeHidden();
});

test("memory.9 each save shows as a notice, also after a reload", async ({ page }) => {
  await open(page);
  await send(page, "Tomas Ruiz leads infra");
  const notice = page.locator("[data-notice]").filter({ hasText: "✎ people.md" });
  await expect(notice).toBeVisible();
  await expect(page.getByRole("button", { name: "Stop" })).toBeVisible();
  await release();
  await expect(bot(page, "Noted.")).toBeVisible();
  await expect(notice).toHaveCount(1);

  await page.reload();
  await expect(bot(page, "Noted.")).toBeVisible();
  await expect(notice).toHaveCount(1);
});
