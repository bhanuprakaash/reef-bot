import { expect, type Page, test } from "@playwright/test";

// backend/e2e/ui_test.go sets REEF_URL and names the owner (Sam) first, so the app opens on the
// seeded bot, with the fake GitHub as reefd's GitHub (its device code is WDJB-MJHT, its owner
// octocat). It calls no model. github.1's sign-in is approved only once the flow fetches
// REEF_RELEASE.
test.use({ viewport: { width: 1440, height: 900 } });

const reefUrl = process.env.REEF_URL ?? "";
const api = (path: string) => new URL(path, reefUrl).href;
const release = () => fetch(process.env.REEF_RELEASE ?? "");

test("github.1 Connect GitHub shows the device code; once approved the card says Signed in as @octocat", async ({
  page,
}) => {
  await page.goto(reefUrl);
  await page.getByRole("button", { name: "Settings" }).click();
  const dialog = page.getByRole("dialog", { name: "Settings" });
  await dialog
    .getByRole("navigation", { name: "Settings sections" })
    .getByRole("button", { name: "Connections" })
    .click();
  const card = dialog.getByRole("region", { name: "GitHub" });
  await expect(card.getByText("Repos, PRs, issues, CI")).toBeVisible();
  await expect(card.getByText("Provided by Reef")).toBeVisible();

  await card.getByRole("button", { name: "Connect GitHub" }).click();
  await expect(card.getByText("WDJB-MJHT")).toBeVisible();
  await release();
  await expect(card.getByText("Signed in as @octocat")).toBeVisible();
  await expect(card.getByRole("button", { name: "Sign in again" })).toBeVisible();
  await expect(card.getByRole("button", { name: "Sign out" })).toBeVisible();
  await page.screenshot({ path: "test-results/github-connections.png" });
});

async function signedIn(page: Page) {
  const res = await page.request.post(api("/api/connections/github/sign-in"));
  expect(res.status()).toBe(200);
  await expect
    .poll(async () => {
      const all: { name: string; status: string }[] = await (
        await page.request.get(api("/api/connections"))
      ).json();
      return all.find((c) => c.name === "github")?.status;
    })
    .toBe("connected");
}

test("github.10 Profile's GitHub card shows four group switches, all on for a bot that just turned GitHub on", async ({
  page,
}) => {
  await page.goto(reefUrl);
  await signedIn(page);
  await page.getByRole("link", { name: "Open Reef's profile" }).click();
  await page.getByRole("tab", { name: "Connections" }).click();
  const card = page.getByRole("region", { name: "GitHub" });
  const github = card.getByRole("switch", { name: "GitHub", exact: true });
  await expect(github).not.toBeChecked();
  await expect(card.getByRole("switch", { name: "Code" })).toHaveCount(0);

  await github.click();
  await expect(github).toBeChecked();
  for (const name of ["Code", "Pull requests", "Issues", "CI"]) {
    await expect(card.getByRole("switch", { name, exact: true })).toBeChecked();
  }
  await expect(card.getByRole("switch")).toHaveCount(5);
  await page.screenshot({ path: "test-results/github-profile.png" });

  await card.getByRole("switch", { name: "CI", exact: true }).click();
  await expect(card.getByRole("switch", { name: "CI", exact: true })).not.toBeChecked();
  await expect(card.getByRole("switch", { name: "Code", exact: true })).toBeChecked();

  // Signed out, a bot that has GitHub on can still turn it and its groups off.
  await page.request.delete(api("/api/connections/github"));
  await page.goto(reefUrl);
  await page.getByRole("link", { name: "Open Reef's profile" }).click();
  await page.getByRole("tab", { name: "Connections" }).click();
  await expect(card.getByRole("switch", { name: "Code", exact: true })).toBeEnabled();
  await expect(card.getByRole("switch", { name: "CI", exact: true })).toBeDisabled();
  await expect(github).toBeEnabled();

  await github.click();
  await expect(card.getByRole("switch")).toHaveCount(1);
  await expect(github).toBeDisabled();
  const bots: { name: string; connections: string[] }[] = await (
    await page.request.get(api("/api/bots"))
  ).json();
  expect(bots.find((b) => b.name === "Reef")?.connections).toEqual([]);
});
