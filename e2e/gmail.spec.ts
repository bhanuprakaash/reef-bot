import { expect, type Page, test } from "@playwright/test";

// backend/e2e/ui_test.go sets REEF_URL and names the owner (Sam) first, so the app opens on the
// seeded bot. gmail.1 and gmail.12 run with the fake Google as reefd's Google and a Google client
// (its owner is sam@example.com); gmail.3 runs with none. No flow calls a model.
test.use({ viewport: { width: 1440, height: 900 } });

const reefUrl = process.env.REEF_URL ?? "";
const api = (path: string) => new URL(path, reefUrl).href;

async function connections(page: Page) {
  await page.goto(reefUrl);
  await page.getByRole("button", { name: "Settings" }).click();
  const dialog = page.getByRole("dialog", { name: "Settings" });
  await dialog
    .getByRole("navigation", { name: "Settings sections" })
    .getByRole("button", { name: "Connections" })
    .click();
  return dialog.getByRole("region", { name: "Gmail" });
}

test("gmail.1 Connect Gmail opens Google's sign-in in the browser; once it comes back to this Mac the card says Signed in as sam@example.com and when the sign-in expires", async ({
  page,
  context,
}) => {
  const card = await connections(page);
  await expect(card.getByText("Email: search and read")).toBeVisible();
  await expect(card.getByText("Provided by Reef")).toBeVisible();

  await card.getByRole("button", { name: "Connect Gmail" }).click();
  const opened = context.waitForEvent("page");
  await card.getByRole("link", { name: "Open the sign-in page" }).click();
  const google = await opened;
  await google.waitForLoadState();
  expect(google.url().startsWith(api("/oauth/google?"))).toBe(true);
  await expect(google.getByText("Gmail is connected. You can close this tab.")).toBeVisible();

  await expect(card.getByText("Signed in as sam@example.com")).toBeVisible();
  await expect(card.getByText(/^Sign-in expires [A-Z][a-z]{2} \d{1,2}$/)).toBeVisible();
  await expect(card.getByRole("button", { name: "Sign in again" })).toBeVisible();
  await expect(card.getByRole("button", { name: "Sign out" })).toBeVisible();
  await page.screenshot({ path: "test-results/gmail-connections.png" });
});

test("gmail.3 With no Google client in the build the card says Gmail isn't set up in this build and offers no Connect", async ({
  page,
}) => {
  const card = await connections(page);
  await expect(card.getByText("Gmail isn't set up in this build.")).toBeVisible();
  await expect(card.getByRole("button")).toHaveCount(0);
  await page.screenshot({ path: "test-results/gmail-unavailable.png" });
});

test("gmail.12 Profile's Gmail card turns Gmail on and off for a bot and says when the sign-in expires", async ({
  page,
}) => {
  await page.goto(reefUrl);
  // The browser's part of the sign-in: Google's page sends it straight back to reefd.
  const started = await page.request.post(api("/api/connections/gmail/sign-in"));
  expect(started.status()).toBe(200);
  const google = await page.request.get((await started.json()).url);
  expect(google.status()).toBe(200);

  await page.getByRole("link", { name: "Open Reef's profile" }).click();
  await page.getByRole("tab", { name: "Connections" }).click();
  const card = page.getByRole("region", { name: "Gmail" });
  const gmail = card.getByRole("switch", { name: "Gmail" });
  await expect(gmail).toBeEnabled();
  await expect(gmail).not.toBeChecked();
  await expect(card.getByText(/^Sign-in expires [A-Z][a-z]{2} \d{1,2}$/)).toBeVisible();

  await gmail.click();
  await expect(gmail).toBeChecked();
  await page.screenshot({ path: "test-results/gmail-profile.png" });
  const connectionsOf = async () => {
    const bots: { name: string; connections: string[] }[] = await (
      await page.request.get(api("/api/bots"))
    ).json();
    return bots.find((b) => b.name === "Reef")?.connections;
  };
  await expect.poll(connectionsOf).toEqual(["gmail"]);

  // Signed out, a bot that has Gmail on can still turn it off.
  await page.request.delete(api("/api/connections/gmail"));
  await page.goto(reefUrl);
  await page.getByRole("link", { name: "Open Reef's profile" }).click();
  await page.getByRole("tab", { name: "Connections" }).click();
  await expect(gmail).toBeEnabled();

  await gmail.click();
  await expect(gmail).not.toBeChecked();
  await expect(gmail).toBeDisabled();
  await expect.poll(connectionsOf).toEqual([]);
});
