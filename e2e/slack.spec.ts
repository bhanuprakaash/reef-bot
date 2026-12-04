import { expect, type Page, test } from "@playwright/test";

// backend/e2e/ui_test.go sets REEF_URL. Both flows need the fake Slack connected, so
// GET /api/connections answers [{"name":"slack","status":"connected"}]; neither calls the model.
// slack.8 names the owner (Sam) first, so the app opens on the seeded bot; slack.9 leaves the name
// unset, as bots.1 does.
const reefUrl = process.env.REEF_URL ?? "";
const api = (path: string) => new URL(path, reefUrl).href;

const bots = (page: Page) => page.getByRole("navigation", { name: "Bots" }).getByRole("link");
const drawer = (page: Page) => page.getByRole("complementary", { name: "Bot", exact: true });

async function openDrawer(page: Page) {
  await bots(page)
    .filter({ hasText: /^Quill/ })
    .click();
  await page.getByRole("button", { name: "Quill" }).click();
  await expect(drawer(page)).toBeVisible();
}

test("slack.8 a new bot has Slack off; Profile turns it on and off, also after a reload", async ({
  page,
}) => {
  await page.goto(reefUrl);
  await expect(page.getByText("Sam")).toBeVisible();
  const res = await page.request.post(api("/api/bots"), { data: { name: "Quill" } });
  expect(res.status()).toBe(201);
  expect((await res.json()).connections).toEqual([]);

  await openDrawer(page);
  const slack = drawer(page).getByRole("switch", { name: "Slack" });
  await expect(slack).not.toBeChecked();
  await expect(drawer(page).getByText("Connected", { exact: true })).toBeVisible();

  await slack.click();
  await expect(slack).toBeChecked();
  await page.reload();
  await openDrawer(page);
  await expect(slack).toBeChecked();

  await slack.click();
  await expect(slack).not.toBeChecked();
  await page.reload();
  await openDrawer(page);
  await expect(slack).not.toBeChecked();
});

test("slack.9 first run, after the name, connects Slack and makes the catch-up bot", async ({
  page,
}) => {
  await page.goto(reefUrl);
  await page.getByRole("textbox", { name: "What should your bots call you?" }).fill("Sam");
  await page.getByRole("button", { name: "Continue" }).click();

  await expect(page.getByRole("heading", { name: "Connect Slack" })).toBeVisible();
  await expect(page.getByText("Connected", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Check again" }).click();
  await expect(page.getByText("Connected", { exact: true })).toBeVisible();
  await page.getByRole("button", { name: "Continue" }).click();

  await expect(page.getByRole("heading", { name: "Your first bot" })).toBeVisible();
  await page.getByRole("button", { name: "Create" }).click();

  const sidebar = page.getByRole("navigation", { name: "Bots" });
  await expect(sidebar.getByText("Sam", { exact: true })).toBeVisible();
  await expect(page.getByRole("textbox", { name: /^Message/ })).toBeVisible();
  await expect(bots(page)).toHaveCount(1);
  await expect(bots(page).filter({ hasText: /^Reef/ })).toHaveCount(0);
  expect(page.url()).toMatch(/\/bots\/\d+$/);
});
