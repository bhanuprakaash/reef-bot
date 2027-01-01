import type { Page } from "@playwright/test";
import { expect, opened, test } from "./fixtures";

// backend/e2e/ui_test.go names the owner Sam. settings.40 has a copy from yesterday with one
// exchange, "Question 001", and one from before a restore two hours ago; the reply to its first
// message is held. settings.41 has a home too big to copy and one copy that can't be opened, and its
// reefd has quit, so it starts one with reef.restarted().
test.use({ viewport: { width: 1440, height: 900 } });

const shot = (page: Page, name: string) =>
  page.screenshot({ path: `test-results/backups-${name}.png`, animations: "disabled" });

async function backups(page: Page) {
  await page.getByRole("button", { name: "Settings" }).click();
  const dialog = page.getByRole("dialog", { name: "Settings" });
  await opened(dialog);
  await dialog
    .getByRole("navigation", { name: "Settings sections" })
    .getByRole("button", { name: "Backups" })
    .click();
  await expect(dialog.getByRole("heading", { name: "Backups", level: 2 })).toBeVisible();
  return dialog;
}

const owner = (page: Page, text: string) =>
  page.locator('[data-from="owner"]').filter({ hasText: text });

test("settings.40 Backups restores a copy after asking, and the chat shows the restored state", async ({
  page,
  reef,
}) => {
  await page.goto(reef.url);
  await expect(owner(page, "Question 001")).toBeVisible();
  await page.getByRole("textbox", { name: "Message" }).fill("Something new");
  await page.getByRole("button", { name: "Send" }).click();
  await reef.answering(1);

  let dialog = await backups(page);
  await expect(
    dialog.getByText("Reef copies everything it keeps once a day, and keeps the last 7."),
  ).toBeVisible();
  const buttons = dialog.getByRole("button", { name: "Restore" });
  await expect(buttons).toHaveCount(3);
  await expect(dialog.getByText("Before restoring")).toHaveCount(1);
  await expect(dialog.getByText(/^today \d{1,2}:\d\d$/).first()).toBeVisible();
  // Newest first: today's, the one from before a restore, yesterday's.
  await expect(dialog.getByText("Before restoring").locator("xpath=../..")).toContainText(
    /\d:\d\dBefore restoringRestore/,
  );
  await expect(dialog.getByRole("alert")).toHaveCount(0);
  await shot(page, "page");

  const ask = page.getByRole("dialog", { name: "Restore backup" });
  await buttons.last().click();
  await opened(ask);
  await expect(ask).toContainText(
    "Chats, memory, skills, artifacts and settings go back to how they were then.",
  );
  await expect(ask).toContainText("What you have now is set aside and listed here for 30 days.");
  await expect(ask).toContainText(
    "Cards that waited then wait again, also ones you dealt with since.",
  );
  await expect(ask).toContainText("Reminders and routines that came due since then run once more.");
  await expect(ask).toContainText("1 run will stop.");
  await expect(ask).toContainText("Reef restarts by itself.");
  await shot(page, "modal");
  await ask.getByRole("button", { name: "Cancel" }).click();
  await expect(ask).toBeHidden();
  await expect(buttons).toHaveCount(3);

  await buttons.last().click();
  // While the copy is staged, nothing closes the dialog.
  let stage = () => {};
  const held = new Promise<void>((resolve) => {
    stage = resolve;
  });
  await page.route("**/restore", async (route) => {
    await held;
    await route.continue();
  });
  await ask.getByRole("button", { name: "Restore" }).click();
  await expect(ask.getByRole("button", { name: "Cancel" })).toBeDisabled();
  await page.keyboard.press("Escape");
  await page.keyboard.press("Escape");
  await page.mouse.click(5, 5);
  await ask.getByRole("button", { name: "Close" }).click();
  await expect(ask).toBeVisible();
  stage();
  await expect(ask.getByRole("status")).toHaveText("Reef is restarting…");
  await expect(ask.getByRole("button", { name: "Restore" })).toHaveCount(0);

  await page.goto(await reef.restarted());
  await expect(owner(page, "Question 001")).toBeVisible();
  await expect(owner(page, "Something new")).toHaveCount(0);
  dialog = await backups(page);
  await expect(dialog.getByText("Before restoring")).toHaveCount(2);
  await expect(dialog.getByRole("button", { name: "Restore" })).toHaveCount(4);
});

test("settings.41 a failed daily copy and a failed restore show their sentences", async ({
  page,
  reef,
}) => {
  await page.goto(await reef.restarted());
  let dialog = await backups(page);
  await expect(dialog.getByRole("alert")).toHaveText(
    /^Not enough free disk space to copy your data: \d+\.\d GB must be free\.$/,
  );
  await shot(page, "failure");

  await dialog.getByRole("button", { name: "Restore" }).click();
  const ask = page.getByRole("dialog", { name: "Restore backup" });
  await ask.getByRole("button", { name: "Restore" }).click();
  await expect(ask.getByRole("alert")).toHaveText(
    "Reef couldn't restore that backup. Its log says why.",
  );
  await ask.getByRole("button", { name: "Cancel" }).click();

  await page.route("**/api/backups", (route) => route.fulfill({ status: 404 }));
  await dialog.getByRole("button", { name: "Close settings" }).click();
  dialog = await backups(page);
  await expect(dialog.getByText("Couldn't load backups")).toBeVisible();
  await page.unroute("**/api/backups");
  await dialog.getByRole("button", { name: "Try again" }).click();
  await expect(dialog.getByRole("button", { name: "Restore" })).toHaveCount(1);
});
