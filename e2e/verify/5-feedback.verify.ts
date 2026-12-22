import { botId, expect, origin, test, withScrollbars } from "./kit";

// What the owner found by using the app, 2026-12-22. Playwright hides scrollbars unless it is told not
// to, which is why the other checks never saw the white one.
test.use({ launchOptions: withScrollbars });

test("scrollbar: the browser draws its own parts dark", async ({ page, app }) => {
  await app();
  expect(await page.evaluate(() => getComputedStyle(document.documentElement).colorScheme)).toBe(
    "dark",
  );
});

// A file opens in a dialog over the place it was opened from; Close and Escape each leave it in one step.
for (const [from, path, open] of [
  ["chat's side panel", "", "Show side panel"],
  ["Artifacts tab", "/profile?tab=Artifacts", null],
] as const)
  for (const how of ["Close", "Escape"] as const)
    test(`artifactBack: ${how} on a file opened in the ${from} returns there in one step`, async ({
      page,
      app,
    }) => {
      await app();
      const place = `/bots/${await botId(page, "Catch-up")}${path}`;
      await page.goto(origin + place);
      if (open) await page.getByRole("button", { name: open }).click();
      await page
        .getByRole("link", { name: /dashboard\.html/ })
        .first()
        .click();
      const d = page.getByRole("dialog", { name: "dashboard.html" });
      await expect(d).toBeVisible();
      if (how === "Close") await d.getByRole("button", { name: "Close" }).click();
      else await page.keyboard.press("Escape");
      await expect(d).toHaveCount(0);
      await expect(page).toHaveURL(origin + place);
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
