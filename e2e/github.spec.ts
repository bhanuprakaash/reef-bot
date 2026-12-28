import type { Page } from "@playwright/test";
import { expect, opened, type Reef, test } from "./fixtures";

// backend/e2e/ui_test.go names the owner (Sam) first, so the app opens on the
// seeded bot, with the fake GitHub as reefd's GitHub (its device code is WDJB-MJHT, its owner
// octocat). It calls no model. github.1's sign-in is approved only once the flow calls
// reef.release().
test.use({ viewport: { width: 1440, height: 900 } });

test("github.1 Connect GitHub shows the device code; once approved the row says Signed in as @octocat", async ({
  page,
  reef,
}) => {
  await page.goto(reef.url);
  await page.getByRole("button", { name: "Settings" }).click();
  const dialog = page.getByRole("dialog", { name: "Settings" });
  await opened(dialog);
  await dialog
    .getByRole("navigation", { name: "Settings sections" })
    .getByRole("button", { name: "Connections" })
    .click();
  const card = dialog.getByRole("region", { name: "GitHub" });
  await expect(card.getByText("Repos, PRs, issues, CI")).toBeVisible();

  await card.getByRole("button", { name: "Connect GitHub" }).click();
  await expect(card.getByText("WDJB-MJHT")).toBeVisible();
  await page.screenshot({ path: "test-results/github-code.png" });
  await reef.release();
  await expect(card.getByText("Signed in as @octocat")).toBeVisible();
  expect((await card.boundingBox())?.height).toBe(64);
  await card.getByRole("button", { name: "More for GitHub" }).click();
  await expect(card.getByRole("menuitem")).toHaveText(["Sign in again", "Sign out"]);
  await page.screenshot({ path: "test-results/github-connections.png" });
});

async function signedIn(page: Page, reef: Reef) {
  const res = await page.request.post(reef.api("/api/connections/github/sign-in"));
  expect(res.status()).toBe(200);
  await expect
    .poll(async () => {
      const all: { name: string; status: string }[] = await (
        await page.request.get(reef.api("/api/connections"))
      ).json();
      return all.find((c) => c.name === "github")?.status;
    })
    .toBe("connected");
}

test("github.10 Profile's GitHub row says how much the bot may use, and its menu turns the four groups on or off, all on for a bot that just turned GitHub on", async ({
  page,
  reef,
}) => {
  await page.goto(reef.url);
  await signedIn(page, reef);
  await page.getByRole("link", { name: "Open Reef's profile" }).click();
  await page.getByRole("tab", { name: "Connections" }).click();
  const card = page.getByRole("region", { name: "GitHub" });
  const github = card.getByRole("switch", { name: "GitHub", exact: true });
  const part = (name: string) => card.getByRole("menuitemcheckbox", { name, exact: true });
  const height = async () => (await card.boundingBox())?.height;
  await expect(github).not.toBeChecked();
  await expect(card.getByRole("button")).toHaveCount(0);
  expect(await height()).toBe(64);

  await github.click();
  await expect(github).toBeChecked();
  await card.getByRole("button", { name: "Full access" }).click();
  for (const name of ["Code", "Pull requests", "Issues", "CI"])
    await expect(part(name)).toBeChecked();
  await expect(card.getByRole("menuitemcheckbox")).toHaveCount(4);
  expect(await height()).toBe(64);
  await page.screenshot({ path: "test-results/github-profile.png" });

  await part("CI").click();
  await expect(part("CI")).not.toBeChecked();
  await expect(part("Code")).toBeChecked();
  await page.keyboard.press("Escape");
  await expect(card.getByRole("menu")).toHaveCount(0);
  await expect(card.getByRole("button", { name: "3 of 4" })).toBeVisible();

  // Signed out, a bot that has GitHub on can still turn it and its groups off.
  await page.getByRole("button", { name: "Settings", exact: true }).click();
  const dialog = page.getByRole("dialog", { name: "Settings" });
  await opened(dialog);
  await dialog.getByRole("button", { name: "Connections", exact: true }).click();
  const row = dialog.getByRole("region", { name: "GitHub" });
  await row.getByRole("button", { name: "More for GitHub" }).click();
  await row.getByRole("menuitem", { name: "Sign out" }).click();
  await expect(row.getByText("Not signed in")).toBeVisible();
  expect((await row.boundingBox())?.height).toBe(64);
  await page.goto(reef.url);
  await page.getByRole("link", { name: "Open Reef's profile" }).click();
  await page.getByRole("tab", { name: "Connections" }).click();
  await expect(card.getByText("Not signed in")).toBeVisible();
  expect(await height()).toBe(64);
  await card.getByRole("button", { name: "3 of 4" }).click();
  await expect(part("Code")).toBeEnabled();
  await expect(part("CI")).toBeDisabled();
  await page.keyboard.press("Escape");
  await expect(github).toBeEnabled();

  await github.click();
  await expect(card.getByRole("button")).toHaveText(["Open Settings"]);
  await expect(github).toBeDisabled();
  const bots: { name: string; connections: string[] }[] = await (
    await page.request.get(reef.api("/api/bots"))
  ).json();
  expect(bots.find((b) => b.name === "Reef")?.connections).toEqual([]);
});

test("setup.39 Turn on for GitHub on the job's card adds GitHub and only the groups the job uses; with GitHub signed out, each group that is off says to sign in first", async ({
  page,
  reef,
}) => {
  await page.goto(reef.url);
  await signedIn(page, reef);
  const res = await page.request.post(reef.api("/api/bots"), { data: { name: "Scout" } });
  const { id } = await res.json();
  await page.goto(reef.api(`/bots/${id}`));
  await page.getByRole("textbox", { name: "Message" }).fill("Tell me which PRs need me.");
  await page.getByRole("button", { name: "Send" }).click();
  const lacks = page.getByRole("list", { name: "What this job needs" });
  await expect(lacks).toContainText("GitHub is off");
  await page.getByRole("button", { name: "Turn on GitHub" }).click();
  await expect(lacks).toHaveCount(0);
  const bots = await (await page.request.get(reef.api("/api/bots"))).json();
  expect(bots.find((b: { id: number }) => b.id === id).connections).toEqual([
    "github",
    "github:ci",
    "github:pulls",
  ]);
  await page.request.patch(reef.api(`/api/bots/${id}`), {
    data: { connections: ["github", "github:pulls"] },
  });
  await expect(lacks.getByRole("listitem")).toHaveText([/^GitHub CI is off/]);
  await page.getByRole("button", { name: "Turn on GitHub CI" }).click();
  await expect(lacks).toHaveCount(0);

  await page.request.delete(reef.api("/api/connections/github"));
  await page.request.patch(reef.api(`/api/bots/${id}`), { data: { connections: ["github"] } });
  await page.reload();
  await expect(lacks.getByRole("listitem").locator("span")).toHaveText([
    "GitHub pull requests are off. Sign in first, then turn them on here.",
    "GitHub CI is off. Sign in first, then turn it on here.",
  ]);
});
