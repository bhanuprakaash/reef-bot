import { expect, type Page, test } from "@playwright/test";

// backend/e2e/ui_test.go sets REEF_URL and names the owner (Sam) first, so the app opens on the
// seeded bot. The flow needs the fake Slack connected, so GET /api/connections answers
// [{"name":"slack","status":"connected"}]; it calls no model.
const reefUrl = process.env.REEF_URL ?? "";
const api = (path: string) => new URL(path, reefUrl).href;

const bots = (page: Page) => page.getByRole("navigation", { name: "Bots" }).getByRole("link");

// openConnections opens Quill's profile on its Connections tab and gives the Slack card.
async function openConnections(page: Page) {
  await bots(page)
    .filter({ hasText: /^Quill/ })
    .click();
  await page.getByRole("link", { name: "Open Quill's profile" }).click();
  await page.getByRole("tab", { name: "Connections" }).click();
  return page.getByRole("region", { name: "Slack" });
}

test("slack.8 a new bot has Slack off; Profile turns it on and off, also after a reload", async ({
  page,
}) => {
  await page.goto(reefUrl);
  await expect(page.getByText("Sam")).toBeVisible();
  const res = await page.request.post(api("/api/bots"), { data: { name: "Quill" } });
  expect(res.status()).toBe(201);
  expect((await res.json()).connections).toEqual([]);

  const card = await openConnections(page);
  const slack = card.getByRole("switch", { name: "Slack" });
  await expect(slack).not.toBeChecked();
  await expect(slack).toBeEnabled();

  await slack.click();
  await expect(slack).toBeChecked();
  await page.reload();
  await page.getByRole("tab", { name: "Connections" }).click();
  await expect(slack).toBeChecked();

  await slack.click();
  await expect(slack).not.toBeChecked();
  await page.reload();
  await page.getByRole("tab", { name: "Connections" }).click();
  await expect(slack).not.toBeChecked();
});
