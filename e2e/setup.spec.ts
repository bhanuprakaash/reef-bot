import { expect, type Page, test } from "@playwright/test";

// The replies are scripted in backend/e2e/ui_test.go, which sets REEF_URL.
const reefUrl = process.env.REEF_URL ?? "";
const api = (path: string) => new URL(path, reefUrl).href;
const chips = ["Writing", "Engineering", "Catch-up", "Planning", "Something else"];

// openNewBot makes Scout, a bot with no persona, and opens its chat.
async function openNewBot(page: Page) {
  await page.goto(reefUrl);
  await expect(page.getByText("Sam")).toBeVisible();
  const res = await page.request.post(api("/api/bots"), { data: { name: "Scout" } });
  expect(res.status()).toBe(201);
  await page.goto(api(`/bots/${(await res.json()).id}`));
}

const log = (page: Page) => page.getByRole("log", { name: "Messages" });

test("setup.1 a new bot's chat opens with the greeting and category chips", async ({ page }) => {
  await openNewBot(page);
  await expect(log(page)).toHaveText("Hi, I'm Scout. What should I do for you?");
  for (const name of chips) {
    await expect(page.getByRole("button", { name, exact: true })).toBeVisible();
  }
});

test("setup.2 a chip sends its word as the owner's message", async ({ page }) => {
  await openNewBot(page);
  await page.getByRole("button", { name: "Writing", exact: true }).click();
  await expect(log(page).locator('[data-from="owner"]')).toHaveText("Writing");
  await expect(log(page)).toContainText("What do you write most?");
  for (const name of chips) {
    await expect(page.getByRole("button", { name, exact: true })).toHaveCount(0);
  }
});
