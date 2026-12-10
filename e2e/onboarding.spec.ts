import type { Page } from "@playwright/test";
import { expect, type Reef, test } from "./fixtures";

// backend/e2e/ui_test.go leaves the owner's name unset for these flows. bots.1,
// firstrun.1 and firstrun.4 run the real claude, which works; firstrun.2 and firstrun.3 have a fake
// one that reef.hook(state) makes missing, signed out, too old, unchecked or working; firstrun.2
// starts it missing and firstrun.3 too old.

const settled = (page: Page) =>
  expect(page.getByRole("heading").locator("..")).toHaveCSS("opacity", "1");

async function toClaudeStep(page: Page, reef: Reef) {
  await page.goto(reef.url);
  await page.getByRole("textbox", { name: "Your name" }).fill("Sam");
  await page.getByRole("button", { name: "Continue" }).click();
  await expect(page.getByRole("heading", { name: "Connect Claude" })).toBeVisible();
}

test("bots.1 a home with no owner name opens on the first-run name step; finishing the steps opens the app", async ({
  page,
  reef,
}) => {
  await page.goto(reef.url);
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
  reef,
}) => {
  await toClaudeStep(page, reef);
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

test("firstrun.2 the Claude step's row says Not installed, Signed out, Too old or Couldn't check, the step says why with the fix command and offers Check again, and Continue stays off", async ({
  page,
  reef,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto(reef.url);
  await expect(page.getByRole("listitem", { name: "Step 1, current" })).toBeVisible();
  await settled(page);
  await settled(page);
  await page.screenshot({ path: "test-results/firstrun-name.png" });
  await page.getByRole("textbox", { name: "Your name" }).fill("Sam");
  await page.getByRole("button", { name: "Continue" }).click();
  await expect(page.getByRole("heading", { name: "Connect Claude" })).toBeVisible();
  const row = page.getByText("Claude Code", { exact: true });
  const check = page.getByRole("button", { name: "Check again" });
  const next = page.getByRole("button", { name: "Continue" });
  const problem = page.getByRole("alert");
  const steps = [
    [
      "missing",
      "Not installed",
      "rgb(241, 154, 157)",
      "Claude Code isn't installed on this Mac.",
      "curl -fsSL https://claude.ai/install.sh | bash",
    ],
    [
      "signed-out",
      "Signed out",
      "rgb(245, 199, 106)",
      "Claude Code isn't signed in.",
      "claude auth login",
    ],
    [
      "old",
      "Too old",
      "rgb(245, 199, 106)",
      "Claude Code 2.1.300 is too old: Reef needs 2.1.332 or newer. Until then your bots can't run.",
      "claude update",
    ],
    [
      "unchecked",
      "Couldn't check",
      "rgb(245, 199, 106)",
      "Reef couldn't check Claude Code (exit status 1).",
      "claude --version",
    ],
  ];
  for (const [state, word, colour, sentence, fix] of steps) {
    if (state !== "missing") {
      await reef.hook(state);
      await check.click();
    }
    const pill = page.getByText(word, { exact: true });
    await expect(pill).toBeVisible();
    await expect(pill).toHaveCSS("color", colour);
    await expect(problem).toContainText(sentence);
    await expect(problem.getByText(fix, { exact: true })).toBeVisible();
    await expect(page.getByText("Continue turns on when Claude Code works.")).toBeVisible();
    await expect(row).toBeVisible();
    await expect(check).toBeEnabled();
    await expect(next).toBeDisabled();
    await expect(page.getByText("Ready", { exact: true })).toHaveCount(0);
    await expect(page.getByText(/is ready/)).toHaveCount(0);
    await settled(page);
    await page.screenshot({ path: `test-results/firstrun-${state}.png` });
  }
});

test("firstrun.3 Check again after the fix turns Continue on with no reload, and the row says Ready", async ({
  page,
  reef,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await toClaudeStep(page, reef);
  const next = page.getByRole("button", { name: "Continue" });
  const check = page.getByRole("button", { name: "Check again" });
  await expect(page.getByRole("alert")).toContainText("is too old");
  await expect(next).toBeDisabled();

  await reef.hook("working");
  await check.click();
  await expect(page.getByText("Claude Code 2.1.340 is ready · API key.")).toBeVisible();
  const ready = page.getByText("Ready", { exact: true });
  await expect(ready).toBeVisible();
  await expect(ready).toHaveCSS("color", "rgb(126, 224, 164)");
  await expect(page.getByRole("alert")).toHaveCount(0);
  await expect(page.getByText("Terminal")).toHaveCount(0);
  await expect(check).toBeEnabled();
  await expect(next).toBeEnabled();
  await settled(page);
  await page.screenshot({ path: "test-results/firstrun-ready.png" });
  await next.click();
  await expect(page.getByRole("listitem", { name: "Step 3, current" })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Your first bot" })).toBeVisible();
  await settled(page);
  await page.screenshot({ path: "test-results/firstrun-bot.png" });
});

test("firstrun.4 the first bot is Catch-up with Slack on; unconnected, its Slack line points to Settings › Connections", async ({
  page,
  reef,
}) => {
  await toClaudeStep(page, reef);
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
