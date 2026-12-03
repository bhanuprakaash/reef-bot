import { expect, type Page, test } from "@playwright/test";

// The replies are scripted in backend/e2e/ui_test.go, which sets REEF_URL. Fetching REEF_RELEASE
// lets a held reply go on. The New bot modal and the drawer's pin control are not built yet, so a
// flow makes bots and pins them through the API, with the page's own cookie.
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

async function pin(page: Page, id: number, pinned: boolean) {
  const res = await page.request.patch(api(`/api/bots/${id}`), { data: { pinned } });
  expect(res.status()).toBe(200);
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

test("bots.8 pin moves a bot to the tiles in pin order, unpin moves it back", async ({ page }) => {
  await open(page);
  const ada = await makeBot(page, "Ada");
  const bo = await makeBot(page, "Bo");
  await makeBot(page, "Cy");

  await pin(page, bo, true);
  await pin(page, ada, true);
  await expect(pinned(page)).toHaveText(["Bo", "Ada"]);
  await expect(bots(page)).toHaveText(named("Bo", "Ada", "Cy", "Reef"));

  await pin(page, bo, false);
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
  const drawer = page.getByRole("complementary", { name: "Bot", exact: true });
  const island = page.getByRole("button", { name: "Reef" });
  await expect(drawer).toBeHidden();

  await island.click();
  await expect(drawer).toBeVisible();
  await expect(drawer.getByRole("heading", { name: "Reef" })).toBeVisible();

  await island.click();
  await expect(drawer).toBeHidden();
});
