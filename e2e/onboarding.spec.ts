import { expect, type Page, test } from "@playwright/test";

// backend/e2e/ui_test.go sets REEF_URL and leaves the owner's name unset for these flows. bots.1,
// firstrun.1 and firstrun.4 run the real claude, which works; firstrun.2 and firstrun.3 have a fake
// one that REEF_HOOK?state=… makes missing, signed out, too old, unchecked or working; firstrun.5
// starts it missing.
const reefUrl = process.env.REEF_URL ?? "";

async function claudeIs(page: Page, state: string) {
  const res = await page.request.get(`${process.env.REEF_HOOK}?state=${state}`);
  expect(res.ok()).toBe(true);
}

async function toClaudeStep(page: Page) {
  await page.goto(reefUrl);
  await page.getByRole("textbox", { name: "Your name" }).fill("Sam");
  await page.getByRole("button", { name: "Continue" }).click();
  await expect(page.getByRole("heading", { name: "Connect Claude" })).toBeVisible();
}

test("bots.1 a home with no owner name opens on the first-run name step; finishing the steps opens the app", async ({
  page,
}) => {
  await page.goto(reefUrl);
  const name = page.getByRole("textbox", { name: "Your name" });
  const next = page.getByRole("button", { name: "Continue" });
  await expect(page.getByRole("heading", { name: "Welcome to Reef Bot" })).toBeVisible();
  await expect(page.getByRole("navigation", { name: "Bots" })).toBeHidden();
  await expect(next).toBeDisabled();

  await name.fill("   ");
  await expect(next).toBeDisabled();
  await name.fill("Sam");
  await next.click();
  await expect(name).toBeHidden();
  await expect(page.getByRole("heading", { name: "Connect Claude" })).toBeVisible();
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

test("firstrun.1 first run is three steps: your name, Claude, your first bot, with no Connect Slack step", async ({
  page,
}) => {
  await toClaudeStep(page);
  await expect(page.getByRole("list", { name: "Steps" }).getByRole("listitem")).toHaveCount(3);
  await expect(page.getByRole("listitem", { name: "Step 2, current" })).toBeVisible();
  await expect(page.getByText(/^Claude Code \d+\.\d+\.\d+ is ready/)).toBeVisible();
  await page.getByRole("button", { name: "Continue" }).click();
  await expect(page.getByRole("listitem", { name: "Step 3, current" })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Your first bot" })).toBeVisible();
  await expect(page.getByText("Connect Slack")).toHaveCount(0);
  await page.getByRole("button", { name: "Create" }).click();
  await expect(page.getByRole("textbox", { name: /^Message/ })).toBeVisible();
});

test("firstrun.2 the Claude step says when claude is missing, signed out, too old or couldn't be checked, with the fix, and Continue stays off", async ({
  page,
}) => {
  await toClaudeStep(page);
  const next = page.getByRole("button", { name: "Continue" });
  const check = page.getByRole("button", { name: "Check again" });
  const problem = page.getByRole("alert");

  await expect(problem).toContainText("Claude Code isn't installed on this Mac.");
  await expect(problem.getByText("curl -fsSL https://claude.ai/install.sh | bash")).toBeVisible();
  await expect(next).toBeDisabled();

  await claudeIs(page, "signed-out");
  await check.click();
  await expect(problem).toContainText("Claude Code isn't signed in.");
  await expect(problem.getByText("claude auth login")).toBeVisible();
  await expect(next).toBeDisabled();

  await claudeIs(page, "old");
  await check.click();
  await expect(problem).toContainText(
    "Claude Code 2.1.300 is too old: Reef needs 2.1.332 or newer. Until then your bots can't run.",
  );
  await expect(problem.getByText("claude update", { exact: true })).toBeVisible();
  await expect(next).toBeDisabled();

  await claudeIs(page, "unchecked");
  await check.click();
  await expect(problem).toContainText("Reef couldn't check Claude Code (exit status 1).");
  await expect(problem.getByText("claude --version", { exact: true })).toBeVisible();
  await expect(page.getByText(/is ready/)).toHaveCount(0);
  await expect(next).toBeDisabled();
});

test("firstrun.3 Check again after the fix turns Continue on with no reload", async ({ page }) => {
  await toClaudeStep(page);
  const next = page.getByRole("button", { name: "Continue" });
  await expect(page.getByRole("alert")).toContainText("is too old");
  await expect(next).toBeDisabled();

  await claudeIs(page, "working");
  await page.getByRole("button", { name: "Check again" }).click();
  await expect(page.getByText("Claude Code 2.1.340 is ready · API key.")).toBeVisible();
  await expect(page.getByRole("alert")).toHaveCount(0);
  await next.click();
  await expect(page.getByRole("heading", { name: "Your first bot" })).toBeVisible();
});

test("firstrun.4 the first bot is Catch-up with Slack on; unconnected, its Slack line points to Settings › Connections", async ({
  page,
}) => {
  await toClaudeStep(page);
  await page.getByRole("button", { name: "Continue" }).click();
  await page.getByRole("button", { name: "Create" }).click();
  await page.getByRole("link", { name: "Open Catch-up's profile" }).click();
  await page.getByRole("tab", { name: "Connections" }).click();
  const panel = page.getByRole("tabpanel");
  const card = panel.getByRole("region", { name: "Slack" });
  await expect(card.getByRole("switch", { name: "Slack" })).toBeChecked();
  await expect(card.getByRole("switch", { name: "Slack" })).toBeDisabled();
  await expect(card.getByText("Not set up in Claude Code")).toBeVisible();
  await panel.getByRole("button", { name: "Settings › Connections" }).click();
  await expect(
    page.getByRole("dialog", { name: "Settings" }).getByRole("heading", {
      name: "Connections",
      level: 2,
    }),
  ).toBeVisible();
});

test("firstrun.5 the Claude step's row says Ready, Not installed, Signed out, Too old or Couldn't check, each with its fix command, and Check again", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto(reefUrl);
  await expect(page.getByRole("listitem", { name: "Step 1, current" })).toBeVisible();
  const settled = () => expect(page.getByRole("heading").locator("..")).toHaveCSS("opacity", "1");
  await settled();
  await settled();
  await page.screenshot({ path: "test-results/firstrun-name.png" });
  await page.getByRole("textbox", { name: "Your name" }).fill("Sam");
  await page.getByRole("button", { name: "Continue" }).click();
  await expect(page.getByRole("heading", { name: "Connect Claude" })).toBeVisible();
  const row = page.getByText("Claude Code", { exact: true });
  const check = page.getByRole("button", { name: "Check again" });
  const next = page.getByRole("button", { name: "Continue" });
  const steps = [
    [
      "missing",
      "Not installed",
      "rgb(241, 154, 157)",
      "curl -fsSL https://claude.ai/install.sh | bash",
    ],
    ["signed-out", "Signed out", "rgb(245, 199, 106)", "claude auth login"],
    ["old", "Too old", "rgb(245, 199, 106)", "claude update"],
    ["unchecked", "Couldn't check", "rgb(245, 199, 106)", "claude --version"],
  ];
  for (const [state, word, colour, fix] of steps) {
    if (state !== "missing") {
      await claudeIs(page, state);
      await check.click();
    }
    const pill = page.getByText(word, { exact: true });
    await expect(pill).toBeVisible();
    await expect(pill).toHaveCSS("color", colour);
    await expect(page.getByRole("alert").getByText(fix, { exact: true })).toBeVisible();
    await expect(page.getByText("Continue turns on when Claude Code works.")).toBeVisible();
    await expect(row).toBeVisible();
    await expect(check).toBeEnabled();
    await expect(next).toBeDisabled();
    await expect(page.getByText("Ready", { exact: true })).toHaveCount(0);
    await settled();
    await page.screenshot({ path: `test-results/firstrun-${state}.png` });
  }

  await claudeIs(page, "working");
  await check.click();
  const ready = page.getByText("Ready", { exact: true });
  await expect(ready).toBeVisible();
  await expect(ready).toHaveCSS("color", "rgb(126, 224, 164)");
  await expect(page.getByRole("alert")).toHaveCount(0);
  await expect(page.getByText("Terminal")).toHaveCount(0);
  await expect(check).toBeEnabled();
  await expect(next).toBeEnabled();
  await settled();
  await page.screenshot({ path: "test-results/firstrun-ready.png" });
  await next.click();
  await expect(page.getByRole("listitem", { name: "Step 3, current" })).toBeVisible();
  await settled();
  await page.screenshot({ path: "test-results/firstrun-bot.png" });
});
