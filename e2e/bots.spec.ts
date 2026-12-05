import { expect, type Page, test } from "@playwright/test";

// The replies are scripted in backend/e2e/ui_test.go, which sets REEF_URL. Fetching REEF_RELEASE
// lets a held reply go on. A flow makes its bots through the API, with the page's own cookie,
// unless it tests the New bot modal.
const reefUrl = process.env.REEF_URL ?? "";
const release = () => fetch(process.env.REEF_RELEASE ?? "");
const api = (path: string) => new URL(path, reefUrl).href;

async function open(page: Page) {
  await page.goto(reefUrl);
  await expect(page.getByText("Sam")).toBeVisible();
}

async function makeBot(page: Page, name: string): Promise<number> {
  const res = await page.request.post(api("/api/bots"), { data: { name, look: "octopus" } });
  expect(res.status()).toBe(201);
  return (await res.json()).id;
}

async function saved(page: Page) {
  return (await (await page.request.get(api("/api/bots"))).json()).map(
    (b: { name: string; persona: string; model: string; effort: string }) => [
      b.name,
      b.persona,
      b.model,
      b.effort,
    ],
  );
}

async function tell(page: Page, id: number, text: string) {
  const res = await page.request.post(api(`/api/bots/${id}/messages`), {
    data: { id: crypto.randomUUID(), text },
  });
  expect(res.status()).toBe(202);
}

const bots = (page: Page) => page.getByRole("navigation", { name: "Bots" }).getByRole("link");
const pinned = (page: Page) => page.getByRole("region", { name: "Pinned" }).getByRole("link");
const named = (...names: string[]) => names.map((name) => new RegExp(`^${name}`));
const drawer = (page: Page) => page.getByRole("complementary", { name: "Bot", exact: true });
const modal = (page: Page) => page.getByRole("dialog", { name: "New bot" });

async function openDrawer(page: Page, name: string) {
  await page.getByRole("button", { name }).click();
  await expect(drawer(page)).toBeVisible();
}

async function pin(page: Page, name: string, pinned: boolean) {
  await bots(page)
    .filter({ hasText: new RegExp(`^${name}`) })
    .click();
  await expect(drawer(page).getByRole("textbox", { name: "Name" })).toHaveValue(name);
  await drawer(page).getByRole("switch", { name: "Pin" }).click();
  await expect(drawer(page).getByRole("switch", { name: "Pin" })).toBeChecked({ checked: pinned });
}

test("bots.8 pin moves a bot to the tiles in pin order, unpin moves it back", async ({ page }) => {
  await open(page);
  await makeBot(page, "Ada");
  await makeBot(page, "Bo");
  await makeBot(page, "Cy");
  await openDrawer(page, "Reef");

  await pin(page, "Bo", true);
  await pin(page, "Ada", true);
  await expect(pinned(page)).toHaveText(["Bo", "Ada"]);
  await expect(bots(page)).toHaveText(named("Bo", "Ada", "Cy", "Reef"));

  await pin(page, "Bo", false);
  await expect(pinned(page)).toHaveText(["Ada"]);
  await expect(bots(page)).toHaveText(named("Ada", "Cy", "Bo", "Reef"));
});

test("bots.9 rows are newest activity first", async ({ page }) => {
  await open(page);
  const ada = await makeBot(page, "Ada");
  await makeBot(page, "Bo");
  await expect(bots(page)).toHaveText(named("Bo", "Ada", "Reef"));

  await tell(page, ada, "hello Ada");
  await expect(bots(page).first()).toContainText("Ada here.");
  await expect(bots(page)).toHaveText(named("Ada", "Bo", "Reef"));

  await page.getByRole("textbox", { name: "Message" }).fill("hello Reef");
  await page.getByRole("button", { name: "Send" }).click();
  await expect(bots(page).first()).toContainText("Reef here.");
  await expect(bots(page)).toHaveText(named("Reef", "Ada", "Bo"));
});

test("bots.10 search filters the sidebar by bot name", async ({ page }) => {
  await open(page);
  for (const name of ["Marlin", "Orca", "Mariner"]) await makeBot(page, name);
  await expect(bots(page)).toHaveText(named("Mariner", "Orca", "Marlin", "Reef"));

  const search = page.getByRole("textbox", { name: "Search bots" });
  await search.fill("MAR");
  await expect(bots(page)).toHaveText(named("Mariner", "Marlin"));

  await search.fill("yet");
  await expect(bots(page)).toHaveCount(0);

  await search.fill("");
  await expect(bots(page)).toHaveText(named("Mariner", "Orca", "Marlin", "Reef"));
});

test("bots.13 a reply to a bot that is not open updates its row with no reload", async ({
  page,
}) => {
  await open(page);
  const opened = page.url();
  const quill = await makeBot(page, "Quill");
  const row = bots(page).filter({ hasText: "Quill" });
  await expect(row).toBeVisible();
  await expect(row.getByRole("img", { name: /working/ })).toBeHidden();

  await tell(page, quill, "ping Quill");
  await expect(row).toContainText("ping Quill");
  await expect(row.getByRole("img", { name: /working/ })).toBeVisible();
  await expect(row).not.toContainText("Pong");

  await release();
  await expect(row).toContainText("Pong from Quill.");
  await expect(row.getByRole("img", { name: /working/ })).toBeHidden();
  await expect(page).toHaveURL(opened);
});

test("bots.15 the header island opens and closes the drawer", async ({ page }) => {
  await open(page);
  const island = page.getByRole("button", { name: "Reef" });
  await expect(drawer(page)).toBeHidden();

  await island.click();
  await expect(drawer(page)).toBeVisible();
  await expect(drawer(page).getByRole("textbox", { name: "Name" })).toHaveValue("Reef");

  await island.click();
  await expect(drawer(page)).toBeHidden();
});

test("bots.3 New bot opens a modal with a creature and colour chosen, Sonnet and Medium", async ({
  page,
}) => {
  // 0.95 picks index 8 of the nine looks and of the nine colours: Seal and Pink.
  await page.addInitScript(() => {
    Math.random = () => 0.95;
  });
  await open(page);
  await openDrawer(page, "Reef");
  await page.getByRole("button", { name: "New bot" }).click();

  const picked = (group: string) =>
    modal(page).getByRole("radiogroup", { name: group }).getByRole("radio", { checked: true });
  await expect(picked("Creature")).toHaveAccessibleName("Seal");
  await expect(picked("Colour")).toHaveAccessibleName("Pink");
  await expect(modal(page).getByRole("radio", { name: "Sonnet" })).toBeChecked();
  await expect(modal(page).getByRole("radio", { name: "Medium" })).toBeChecked();
  await page.screenshot({ path: "test-results/bots.png" });
});

test("bots.4 Create makes the bot and opens its chat, with no name it makes nothing", async ({
  page,
}) => {
  await open(page);
  await page.getByRole("button", { name: "New bot" }).click();
  await modal(page).getByRole("button", { name: "Create" }).click();
  await expect(modal(page)).toBeVisible();
  await expect(bots(page)).toHaveText(named("Reef"));

  await modal(page).getByRole("textbox", { name: "Name" }).fill("Scout");
  await modal(page).getByRole("button", { name: "Create" }).click();
  await expect(modal(page)).toBeHidden();
  await expect(page.getByRole("button", { name: "Scout" })).toBeVisible();
  await expect(bots(page)).toHaveText(named("Scout", "Reef"));

  await page.getByRole("textbox", { name: "Message" }).fill("hello Scout");
  await page.getByRole("button", { name: "Send" }).click();
  await expect(page.getByRole("log", { name: "Messages" })).toContainText("Scout here.");
});

test("bots.6 a Profile change saves with no Save button and survives a reload", async ({
  page,
}) => {
  await open(page);
  await openDrawer(page, "Reef");
  await expect(page.getByRole("button", { name: /save/i })).toHaveCount(0);

  const profile = drawer(page);
  await profile.getByRole("textbox", { name: "Name" }).fill("Marlin");
  await profile.getByRole("textbox", { name: "Persona" }).fill("Keeps the tide table.");
  await makeBot(page, "Cy");
  await expect(bots(page).filter({ hasText: "Cy" })).toBeVisible();
  await expect(profile.getByRole("textbox", { name: "Persona" })).toHaveValue(
    "Keeps the tide table.",
  );
  await profile.getByRole("radio", { name: "Opus", exact: true }).click();
  await profile.getByRole("radio", { name: "High" }).click();
  await expect
    .poll(() => saved(page))
    .toContainEqual(["Marlin", "Keeps the tide table.", "opus", "high"]);

  await page.reload();
  await openDrawer(page, "Marlin");
  await expect(profile.getByRole("textbox", { name: "Name" })).toHaveValue("Marlin");
  await expect(profile.getByRole("textbox", { name: "Persona" })).toHaveValue(
    "Keeps the tide table.",
  );
  await expect(profile.getByRole("radio", { name: "Opus", exact: true })).toBeChecked();
  await expect(profile.getByRole("radio", { name: "High" })).toBeChecked();
});

test("bots.11 Delete asks to confirm, then the bot is gone, also after a reload", async ({
  page,
}) => {
  await open(page);
  await makeBot(page, "Scout");
  await bots(page).filter({ hasText: "Scout" }).click();
  await openDrawer(page, "Scout");

  await drawer(page).getByRole("button", { name: "Delete", exact: true }).click();
  await expect(drawer(page).getByText("Delete Scout?")).toBeVisible();
  await drawer(page).getByRole("button", { name: "Cancel" }).click();
  await expect(drawer(page).getByText("Delete Scout?")).toBeHidden();
  await expect(bots(page)).toHaveText(named("Scout", "Reef"));

  await drawer(page).getByRole("button", { name: "Delete", exact: true }).click();
  await drawer(page).getByRole("button", { name: "Delete", exact: true }).click();
  await expect(bots(page)).toHaveText(named("Reef"));
  await expect(page.getByRole("button", { name: "Reef" })).toBeVisible();

  await page.reload();
  await expect(bots(page)).toHaveText(named("Reef"));
});

test("bots.16 the Memory tab and Work's Coding jobs show Coming soon", async ({ page }) => {
  await open(page);
  await openDrawer(page, "Reef");

  await drawer(page).getByRole("tab", { name: "Work" }).click();
  await expect(drawer(page).getByRole("tabpanel")).toContainText("Coding jobsComing soon");
  await drawer(page).getByRole("tab", { name: "Memory" }).click();
  await expect(drawer(page).getByRole("tabpanel")).toHaveText("Coming soon");
});

test("bots.18 the drawer's Close button closes it", async ({ page }) => {
  await open(page);
  await openDrawer(page, "Reef");

  await drawer(page).getByRole("button", { name: "Close" }).click();
  await expect(drawer(page)).toBeHidden();
});

test("bots.19 deleting a bot clears its draft for the next bot with its id", async ({ page }) => {
  await open(page);
  const scout = await makeBot(page, "Scout");
  await bots(page).filter({ hasText: "Scout" }).click();
  await page.getByRole("textbox", { name: "Message" }).fill("half a thought");
  await openDrawer(page, "Scout");
  await drawer(page).getByRole("button", { name: "Delete", exact: true }).click();
  await drawer(page).getByRole("button", { name: "Delete", exact: true }).click();
  await expect(bots(page)).toHaveText(named("Reef"));

  expect(await makeBot(page, "Quill")).toBe(scout);
  await bots(page).filter({ hasText: "Quill" }).click();
  await expect(page.getByRole("textbox", { name: "Message Quill" })).toHaveValue("");
});

test("bots.20 the time zone defaults to this Mac's, saves at once, and survives a reload", async ({
  page,
}) => {
  await open(page);
  await openDrawer(page, "Reef");

  const zone = drawer(page).getByRole("combobox", { name: "Time zone" });
  await expect(zone).toHaveValue("Asia/Tokyo");
  await zone.selectOption("Pacific/Auckland");
  await expect
    .poll(async () => (await (await page.request.get(api("/api/bots"))).json())[0].timezone)
    .toBe("Pacific/Auckland");

  await page.reload();
  await openDrawer(page, "Reef");
  await expect(zone).toHaveValue("Pacific/Auckland");
});
