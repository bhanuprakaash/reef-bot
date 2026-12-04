import { expect, test } from "@playwright/test";

// backend/e2e/ui_test.go sets REEF_URL, and leaves the owner's name unset for this flow. Its fake
// Slack may be in any state: the Connect Slack step lets the owner go on whatever it is.
test("bots.1 a home with no owner name opens on the first-run name step; finishing the steps opens the app", async ({
  page,
}) => {
  await page.goto(process.env.REEF_URL ?? "");
  const name = page.getByRole("textbox", { name: "What should your bots call you?" });
  const next = page.getByRole("button", { name: "Continue" });
  await expect(page.getByRole("heading", { name: "Welcome to Reef Bot" })).toBeVisible();
  await expect(page.getByRole("navigation", { name: "Bots" })).toBeHidden();
  await expect(next).toBeDisabled();

  await name.fill("   ");
  await expect(next).toBeDisabled();
  await name.fill("Sam");
  await next.click();
  await expect(name).toBeHidden();
  await expect(page.getByRole("heading", { name: "Connect Slack" })).toBeVisible();
  await expect(page.getByRole("navigation", { name: "Bots" })).toBeHidden();

  await next.click();
  await expect(page.getByRole("heading", { name: "Your first bot" })).toBeVisible();
  await expect(page.getByRole("navigation", { name: "Bots" })).toBeHidden();
  await page.getByRole("button", { name: "Create" }).click();
  const sidebar = page.getByRole("navigation", { name: "Bots" });
  await expect(sidebar.getByText("Sam", { exact: true })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Your first bot" })).toBeHidden();

  await page.reload();
  await expect(sidebar.getByText("Sam", { exact: true })).toBeVisible();
  await expect(name).toBeHidden();
});
