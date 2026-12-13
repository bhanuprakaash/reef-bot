import type { Page } from "@playwright/test";
import { expect, type Reef, test } from "./fixtures";

// backend/e2e/ui_test.go names the owner Sam. avatar.3 starts with the stored
// avatar set to "kraken", which is not one of the 12.
const names = [
  "shell",
  "drop",
  "anchor",
  "lighthouse",
  "sailboat",
  "waves",
  "sun",
  "moon",
  "buoy",
  "compass",
  "gem",
  "island",
];

async function openGeneral(page: Page, reef: Reef) {
  await page.goto(reef.url);
  await page.getByRole("button", { name: "Settings" }).click();
  const dialog = page.getByRole("dialog", { name: "Settings" });
  await expect(dialog.getByRole("heading", { name: "General", level: 2 })).toBeVisible();
  return dialog;
}

const footer = (page: Page) =>
  page.getByRole("navigation", { name: "Bots" }).locator("[data-avatar]");

test("avatar.2 the picker shows the 12 in order, a pick saves at once, and the footer and Your name row update", async ({
  page,
  reef,
}) => {
  const dialog = await openGeneral(page, reef);
  const picker = dialog.getByRole("radiogroup", { name: "Avatar" });
  await expect(picker.getByRole("radio")).toHaveText(names.map(() => ""));
  expect(await picker.getByRole("radio").evaluateAll((els) => els.map((e) => e.ariaLabel))).toEqual(
    names,
  );
  const nameRow = dialog.getByRole("button", { name: "Edit" }).locator("xpath=..");
  const was = await picker.getByRole("radio", { checked: true }).getAttribute("aria-label");
  await expect(footer(page)).toHaveAttribute("data-avatar", was ?? "");
  await expect(nameRow.locator("[data-avatar]")).toHaveAttribute("data-avatar", was ?? "");

  const pick = names[(names.indexOf(was ?? "") + 5) % names.length];
  await picker.getByRole("radio", { name: pick }).click();
  await expect(picker.getByRole("radio", { name: pick })).toBeChecked();
  await expect(footer(page)).toHaveAttribute("data-avatar", pick);
  await expect(nameRow.locator("[data-avatar]")).toHaveAttribute("data-avatar", pick);

  const saved = await page.request.get(new URL("/api/owner", reef.url).href);
  expect((await saved.json()).avatar).toBe(pick);
  await page.reload();
  await expect(footer(page)).toHaveAttribute("data-avatar", pick);
});

test("avatar.3 a stored avatar that isn't one of the 12 shows as the shell", async ({
  page,
  reef,
}) => {
  const dialog = await openGeneral(page, reef);
  const stored = await page.request.get(new URL("/api/owner", reef.url).href);
  expect((await stored.json()).avatar).toBe("kraken");
  await expect(footer(page)).toHaveAttribute("data-avatar", "shell");
  await expect(dialog.getByRole("radio", { name: "shell" })).toBeChecked();
});

test("chat.70 a failed avatar pick shows its sentence under the picker", async ({ page, reef }) => {
  await page.route("**/api/owner/avatar", (route) =>
    route.fulfill({ status: 500, json: { error: "database is locked" } }),
  );
  const dialog = await openGeneral(page, reef);
  await dialog.getByRole("radio", { name: "moon" }).click();
  await expect(page.getByText("Something went wrong in Reef. Try again.")).toHaveCount(1);
  await expect(dialog.getByText("Something went wrong in Reef. Try again.")).toBeVisible();
});
