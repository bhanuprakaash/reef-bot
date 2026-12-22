import { botId, expect, origin, test } from "./kit";

// What the owner found by using the app, 2026-12-22. Playwright hides scrollbars unless it is told not
// to, which is why the other checks never saw the white one.
test.use({ launchOptions: { ignoreDefaultArgs: ["--hide-scrollbars"] } });

test("scrollbar: the browser draws its own parts dark", async ({ page, app }) => {
  await app();
  expect(await page.evaluate(() => getComputedStyle(document.documentElement).colorScheme)).toBe(
    "dark",
  );
});

test("artifactBack: Back from a file opened in the chat's side panel returns to the chat", async ({
  page,
  app,
}) => {
  await app();
  const chat = `/bots/${await botId(page, "Catch-up")}`;
  await page.goto(origin + chat);
  await page.getByRole("button", { name: "Show side panel" }).click();
  await page
    .getByRole("complementary")
    .getByRole("link", { name: /dashboard\.html/ })
    .click();
  await page.getByRole("heading", { name: "dashboard.html" }).waitFor();
  await page.getByRole("link", { name: /^Back/ }).click();
  await expect(page).toHaveURL(origin + chat);
});

test("artifactBack: Back from a file opened in the Artifacts tab returns to the tab", async ({
  page,
  app,
}) => {
  await app();
  const tab = `/bots/${await botId(page, "Catch-up")}/profile?tab=Artifacts`;
  await page.goto(origin + tab);
  await page.getByRole("link", { name: /dashboard\.html/ }).click();
  await page.getByRole("heading", { name: "dashboard.html" }).waitFor();
  await page.getByRole("link", { name: /^Back/ }).click();
  await expect(page).toHaveURL(origin + tab);
});

test("runNow: Run now says at once that the routine is running", async ({ page, app }) => {
  await app();
  await page.goto(`${origin}/bots/${await botId(page, "Catch-up")}`);
  await page.getByRole("button", { name: "Show side panel" }).click();
  await page
    .getByRole("complementary")
    .getByRole("button", { name: /Morning brief/ })
    .click();
  await page.getByRole("dialog").getByRole("button", { name: "Run now" }).click();
  // In the dialog or, if it closes, in the side panel.
  await expect(page.getByText(/^(Running|Started|Ran)\b/).first()).toBeVisible({ timeout: 2000 });
});
