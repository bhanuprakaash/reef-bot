import type { Locator, Page } from "@playwright/test";
import { expect, pressTab, type Reef, test } from "./fixtures";

// The replies are scripted in backend/e2e/ui_test.go. reef.release()
// lets a held reply go on. A flow makes its bots through the API, with the page's own cookie,
// unless it tests the New bot modal.

// Shoot a dialog once its open motion and the chips' colour transitions have ended.
const settled = (el: Locator) =>
  el.evaluate((node) => Promise.all(node.getAnimations({ subtree: true }).map((a) => a.finished)));

async function open(page: Page, reef: Reef) {
  await page.goto(reef.url);
  await expect(page.getByText("Sam")).toBeVisible();
}

async function makeBot(page: Page, reef: Reef, name: string): Promise<number> {
  const res = await page.request.post(reef.api("/api/bots"), { data: { name, look: "octopus" } });
  expect(res.status()).toBe(201);
  return (await res.json()).id;
}

async function saved(page: Page, reef: Reef) {
  return (await (await page.request.get(reef.api("/api/bots"))).json()).map(
    (b: { name: string; persona: string; model: string; effort: string }) => [
      b.name,
      b.persona,
      b.model,
      b.effort,
    ],
  );
}

async function tell(page: Page, reef: Reef, id: number, text: string) {
  const res = await page.request.post(reef.api(`/api/bots/${id}/messages`), {
    data: { id: crypto.randomUUID(), text },
  });
  expect(res.status()).toBe(202);
}

const bots = (page: Page) => page.getByRole("navigation", { name: "Bots" }).getByRole("link");
const named = (...names: string[]) => names.map((name) => new RegExp(`^${name}`));
const modal = (page: Page) => page.getByRole("dialog", { name: "New bot" });

// toProfile opens a bot's profile through its island and gives the General panel.
async function toProfile(page: Page, name: string): Promise<Locator> {
  await page.getByRole("link", { name: `Open ${name}'s profile` }).click();
  await expect(page).toHaveURL(profileUrl);
  return page.getByRole("tabpanel");
}

const row = (page: Page, name: string) => bots(page).filter({ hasText: new RegExp(`^${name}`) });
const island = (page: Page, name: string) =>
  page.getByRole("link", { name: `Open ${name}'s profile` });
const panelButton = (page: Page) => page.getByRole("button", { name: /^(Show|Hide) side panel$/ });
const profileUrl = /\/bots\/\d+\/profile$/;

async function rowMenu(page: Page, name: string) {
  await row(page, name).hover();
  await page.getByRole("button", { name: `More for ${name}`, exact: true }).click();
  return page.getByRole("menu");
}

test("bots.23 a bot's menu in the sidebar pins it to the top in pin order, and unpins it", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await makeBot(page, reef, "Ada");
  await makeBot(page, reef, "Bo");
  await makeBot(page, reef, "Cy");

  let menu = await rowMenu(page, "Bo");
  await expect(menu.getByRole("menuitem")).toHaveText([
    "Pin to the top",
    "Open profile",
    "Change look",
  ]);
  await page.screenshot({ path: "test-results/bots-row-menu.png" });
  await menu.getByRole("menuitem", { name: "Pin to the top" }).click();
  await expect(menu).toBeHidden();
  menu = await rowMenu(page, "Ada");
  await menu.getByRole("menuitem", { name: "Pin to the top" }).click();
  await expect(bots(page)).toHaveText(named("Bo", "Ada", "Cy", "Reef"));

  menu = await rowMenu(page, "Bo");
  await expect(menu.getByRole("menuitem", { name: "Unpin" })).toBeVisible();
  await menu.getByRole("menuitem", { name: "Unpin" }).click();
  await expect(bots(page)).toHaveText(named("Ada", "Cy", "Bo", "Reef"));

  await row(page, "Cy").click({ button: "right" });
  await expect(page.getByRole("menu")).toBeVisible();
  await page.getByRole("menuitem", { name: "Change look" }).click();
  const look = page.getByRole("dialog", { name: "Change look" });
  await expect(look.getByText("Cy", { exact: true })).toBeVisible();
  await expect(page).not.toHaveURL(profileUrl);
  await page.keyboard.press("Escape");
  await expect(look).toBeHidden();
  await row(page, "Cy").click({ button: "right" });
  await page.getByRole("menuitem", { name: "Open profile" }).click();
  await expect(page).toHaveURL(profileUrl);
  await row(page, "Cy").click({ button: "right" });
  await page.keyboard.press("Escape");
  await expect(page.getByRole("menu")).toBeHidden();
});

test("bots.9 rows are newest activity first", async ({ page, reef }) => {
  await open(page, reef);
  const ada = await makeBot(page, reef, "Ada");
  await makeBot(page, reef, "Bo");
  await expect(bots(page)).toHaveText(named("Bo", "Ada", "Reef"));

  await tell(page, reef, ada, "hello Ada");
  await expect(bots(page).first()).toContainText("Ada here.");
  await expect(bots(page)).toHaveText(named("Ada", "Bo", "Reef"));

  await page.getByRole("textbox", { name: "Message" }).fill("hello Reef");
  await page.getByRole("button", { name: "Send" }).click();
  await expect(bots(page).first()).toContainText("Reef here.");
  await expect(bots(page)).toHaveText(named("Reef", "Ada", "Bo"));
});

test("bots.10 search filters the sidebar by bot name", async ({ page, reef }) => {
  await open(page, reef);
  for (const name of ["Marlin", "Orca", "Mariner"]) await makeBot(page, reef, name);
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
  reef,
}) => {
  await open(page, reef);
  await expect(page).toHaveURL(/\/bots\/\d+$/); // "/" goes on to the first bot
  const opened = page.url();
  const quill = await makeBot(page, reef, "Quill");
  const row = bots(page).filter({ hasText: "Quill" });
  await expect(row).toBeVisible();
  await expect(row.getByRole("img", { name: /working/ })).toBeHidden();

  await tell(page, reef, quill, "ping Quill");
  await expect(row).toContainText("Working");
  await expect(row.getByRole("img", { name: /working/ })).toBeVisible();
  await expect(row).not.toContainText("Pong");

  // Pinned, its tile has the waves in the corner until the reply is there.
  const pin = (pinned: boolean) =>
    page.request.patch(reef.api(`/api/bots/${quill}`), { data: { pinned } });
  const tile = page.getByRole("region", { name: "Pinned" }).getByRole("link", { name: "Quill" });
  await pin(true);
  await expect(tile.locator("i")).toHaveCount(3);
  await pin(false);
  await expect(tile).toHaveCount(0);

  await reef.release();
  await expect(row).toContainText("Pong from Quill.");
  await expect(row.getByRole("img", { name: /working/ })).toBeHidden();
  await expect(page).toHaveURL(opened);
});

test("bots.24 the header is the island, with the creature and the name only, and the panel button; the island opens the profile, the button the side panel", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await expect(island(page, "Reef")).toHaveText("Reef");
  await expect(island(page, "Reef").getByRole("img")).toHaveAccessibleName("Jellyfish, idle");
  expect((await island(page, "Reef").boundingBox())?.height).toBe(36);
  await expect(panelButton(page)).toHaveAccessibleName("Show side panel");
  await expect(page.getByRole("complementary")).toHaveCount(0);

  await panelButton(page).click();
  await expect(panelButton(page)).toHaveAccessibleName("Hide side panel");
  await expect(page.getByRole("complementary", { name: "Reef's work" })).toBeVisible();
  await panelButton(page).click();
  await expect(page.getByRole("complementary")).toHaveCount(0);

  await island(page, "Reef").click();
  await expect(page).toHaveURL(profileUrl);
});

test("bots.25 hovering or keyboard-focusing the island shows a → after the name, otherwise it isn't there", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const arrow = island(page, "Reef").locator("[data-arrow]");
  await expect(arrow).toBeHidden();

  await island(page, "Reef").hover();
  await expect(arrow).toBeVisible();
  await page.mouse.move(700, 400);
  await expect(arrow).toBeHidden();

  await pressTab(page);
  for (
    let i = 0;
    i < 20 && !(await island(page, "Reef").evaluate((el) => el === document.activeElement));
    i++
  ) {
    await pressTab(page);
  }
  await expect(island(page, "Reef")).toBeFocused();
  await expect(arrow).toBeVisible();
  await page.screenshot({ path: "test-results/bots-island.png" });
});

test("bots.41 pinned bots are tiles, three to a line, with the name cut, the dot in the corner and the whole menu at every sidebar width", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const nav = page.getByRole("navigation", { name: "Bots" });
  const tiles = page.getByRole("region", { name: "Pinned" });
  await expect(tiles).toHaveCount(0);
  const pin = (id: number) =>
    page.request.patch(reef.api(`/api/bots/${id}`), { data: { pinned: true } });
  const long = "Quarterly planning";
  for (const name of ["Ada", long, "Bo", "Cy"]) await pin(await makeBot(page, reef, name));
  await makeBot(page, reef, "Loose");
  await expect(tiles.getByRole("link")).toHaveText([/^Ada$/, long, "Bo", "Cy"]);
  await expect(bots(page)).toHaveText([/^Ada/, /^Quarterly/, /^Bo/, /^Cy/, /^Loose/, /^Reef/]);

  // The open one is lit as a row is.
  await tiles.getByRole("link", { name: "Cy" }).click();
  await expect(island(page, "Cy")).toBeVisible();
  await page.mouse.move(700, 300);
  await expect(tiles.getByRole("link", { name: "Cy" })).toHaveCSS(
    "background-color",
    "rgb(33, 33, 33)",
  );

  const edge = page.getByRole("separator", { name: "Resize sidebar" });
  for (const [key, width] of [
    ["ArrowLeft", 220],
    ["ArrowRight", 420],
  ] as const) {
    await edge.focus();
    for (let i = 0; i < 13; i++) await page.keyboard.press(key);
    await expect.poll(async () => (await nav.boundingBox())?.width).toBe(width);
    const boxes = await Promise.all(
      (await tiles.getByRole("link").all()).map((el) => el.boundingBox()),
    );
    expect(new Set(boxes.slice(0, 3).map((b) => b?.y)).size).toBe(1);
    expect(boxes[3]?.y).toBeGreaterThan(boxes[0]?.y ?? 0);
    expect(boxes[3]?.x).toBe(boxes[0]?.x);
    await page.screenshot({ path: `test-results/bots-pinned-${width}.png` });

    // From each place in the line, the menu stays inside the sidebar.
    for (const name of ["Ada", long, "Bo"]) {
      await tiles.getByRole("link", { name }).hover();
      await page.getByRole("button", { name: `More for ${name}`, exact: true }).click();
      const menu = await page.getByRole("menu").boundingBox();
      expect(menu?.x).toBeGreaterThanOrEqual(0);
      expect((menu?.x ?? 0) + (menu?.width ?? 0)).toBeLessThanOrEqual(width);
      expect(await page.getByRole("menuitem").allTextContents()).toEqual([
        "Unpin",
        "Open profile",
        "Change look",
      ]);
      await page.keyboard.press("Escape");
    }
    if (width === 220) {
      const cut = tiles.getByText(long, { exact: true });
      expect(await cut.evaluate((el) => el.scrollWidth > el.clientWidth)).toBe(true);
    }
  }

  // By the keyboard: from a tile to its menu, and Unpin makes it a row again.
  await tiles.getByRole("link", { name: "Ada" }).focus();
  await pressTab(page);
  await expect(page.getByRole("button", { name: "More for Ada" })).toBeFocused();
  await page.keyboard.press("Enter");
  await page.getByRole("menuitem", { name: "Unpin" }).press("Enter");
  await expect(tiles.getByRole("link")).toHaveText([long, "Bo", "Cy"]);
  await expect(bots(page)).toHaveCount(6);

  await page.getByRole("textbox", { name: "Search bots" }).fill("o");
  await expect(tiles.getByRole("link")).toHaveText(["Bo"]);
  await expect(bots(page)).toHaveText([/^Bo/, /^Loose/]);
  await page.getByRole("textbox", { name: "Search bots" }).fill("loose");
  await expect(tiles).toHaveCount(0);
});

test("bots.41 the sidebar never scrolls sideways, and a right-to-left name keeps its beginning", async ({
  page,
  reef,
  browser,
}) => {
  await open(page, reef);
  const arabic = "مساعد التخطيط الأسبوعي للمشاريع الكبيرة والمهام";
  for (let i = 0; i < 14; i++) {
    const id = await makeBot(page, reef, i % 7 === 0 ? `${arabic} ${i}` : `Bot ${i}`);
    if (i < 7) await page.request.patch(reef.api(`/api/bots/${id}`), { data: { pinned: true } });
  }
  // The shared Chromium hides its scrollbars; this one shows them, as a Mac with a mouse does.
  const withBars = await browser.browserType().launch({ ignoreDefaultArgs: ["--hide-scrollbars"] });
  const mouse = await withBars.newPage({ viewport: { width: 1000, height: 640 } });
  await mouse.context().addCookies(await page.context().cookies());
  await mouse.goto(page.url());
  const nav = mouse.getByRole("navigation", { name: "Bots" });
  const list = nav.locator(":scope > div").filter({ has: mouse.getByRole("region") });
  await expect(bots(mouse)).toHaveCount(15);
  const edge = mouse.getByRole("separator", { name: "Resize sidebar" });
  await edge.focus();
  for (let i = 0; i < 13; i++) await mouse.keyboard.press("ArrowLeft");
  await expect.poll(async () => (await nav.boundingBox())?.width).toBe(220);
  const size = await list.evaluate((el: HTMLElement) => ({
    bar: el.offsetWidth - el.clientWidth,
    beyond: el.scrollWidth - el.clientWidth,
  }));
  // Playwright's WebKit lays its bars over the page: they take no width.
  expect(size.bar > 0).toBe(browser.browserType().name() === "chromium");
  expect(size.beyond).toBe(0);
  await mouse.screenshot({ path: "test-results/bots-pinned-scrollbar.png" });

  // On a tile and on a row, what is cut is the end of the name, at the left.
  for (const at of [0, 7]) {
    const name = mouse.getByText(`${arabic} ${at}`, { exact: true });
    await expect(name).toHaveCSS("direction", "rtl");
    expect(await name.evaluate((el) => el.scrollWidth > el.clientWidth)).toBe(true);
  }
  await mouse.mouse.move(110, 400);
  await mouse.mouse.wheel(0, 2000);
  await mouse.waitForTimeout(200);
  await mouse.screenshot({ path: "test-results/bots-rows-rtl.png" });
  await withBars.close();
});

test("bots.42 with 15 bots pinned the menu says so and pins no more, until one is unpinned", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  for (let i = 1; i <= 15; i++) {
    const id = await makeBot(page, reef, `Pin ${i}`);
    await page.request.patch(reef.api(`/api/bots/${id}`), { data: { pinned: true } });
  }
  await makeBot(page, reef, "Loose");
  const tiles = page.getByRole("region", { name: "Pinned" });
  await expect(tiles.getByRole("link")).toHaveCount(15);

  // The search hides the pinned ones, and they still count.
  await page.getByRole("textbox", { name: "Search bots" }).fill("loose");
  await expect(tiles).toHaveCount(0);
  let menu = await rowMenu(page, "Loose");
  await expect(menu.getByRole("menuitem")).toHaveText([
    "Up to 15 pins",
    "Open profile",
    "Change look",
  ]);
  await expect(menu.getByRole("menuitem", { name: "Up to 15 pins" })).toBeDisabled();
  await page.screenshot({ path: "test-results/bots-pins-full.png" });
  await page.keyboard.press("Escape");
  await page.getByRole("textbox", { name: "Search bots" }).fill("");

  await tiles
    .getByRole("link")
    .filter({ hasText: /^Pin 3$/ })
    .click({ button: "right" });
  await page.getByRole("menuitem", { name: "Unpin" }).click();
  await expect(tiles.getByRole("link")).toHaveCount(14);
  menu = await rowMenu(page, "Loose");
  await menu.getByRole("menuitem", { name: "Pin to the top" }).click();
  await expect(tiles.getByRole("link")).toHaveCount(15);
  await expect(tiles.getByRole("link").last()).toHaveText("Loose");
  await page.screenshot({ path: "test-results/bots-15-pinned.png" });
});

test("bots.26 the search is always an open field; typing filters, and no match says No bot called", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const search = page.getByRole("textbox", { name: "Search bots" });
  await expect(search).toBeVisible();
  expect((await search.locator("xpath=..").boundingBox())?.height).toBe(32);

  await search.fill("xyz");
  await expect(page.getByText('No bot called "xyz".')).toBeVisible();
  await page.screenshot({ path: "test-results/bots-search.png" });
  await search.fill("");
  await expect(page.getByText("No bot called")).toBeHidden();

  const nav = page.getByRole("navigation", { name: "Bots" });
  await page.getByRole("textbox", { name: "Search bots" }).fill("x".repeat(80));
  const none = nav.getByText("No bot called");
  await expect(none).toBeVisible();
  expect(await none.evaluate((el) => el.scrollWidth - el.clientWidth)).toBe(0);
  await page.getByRole("textbox", { name: "Search bots" }).fill("");
  for (const b of await (await page.request.get(reef.api("/api/bots"))).json()) {
    await page.request.delete(reef.api(`/api/bots/${b.id}`));
  }
  await expect(page.getByRole("heading", { name: "No bots yet" })).toBeVisible();
  await expect(none).toHaveCount(0);
});

test("bots.27 tabbing through the sidebar shows a visible focus ring on each row", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await makeBot(page, reef, "Ada");
  await makeBot(page, reef, "Bo");
  await expect(bots(page)).toHaveCount(3);
  await page.getByRole("textbox", { name: "Search bots" }).focus();

  const rings: string[] = [];
  for (let i = 0; i < 8; i++) {
    await pressTab(page);
    const ring = await page.evaluate(() => {
      const el = document.activeElement;
      if (!el?.closest('nav[aria-label="Bots"]') || el.tagName !== "A") return "";
      const css = getComputedStyle(el);
      return `${el.textContent?.slice(0, 3)} ${css.outlineStyle} ${css.outlineWidth} ${css.outlineColor}`;
    });
    if (ring) rings.push(ring);
  }
  expect(rings).toHaveLength(3);
  for (const ring of rings) expect(ring).toMatch(/ solid [1-9]\d*(\.\d+)?px rgb\(237, 237, 237\)$/);
  await page.screenshot({ path: "test-results/bots-focus.png" });
});

test("bots.28 in a 1440 px window the sidebar is 272 px wide, the chat column at most 760 px, and the composer 48 px high with radius 16 on #161616", async ({
  page,
  reef,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await open(page, reef);
  const nav = await page.getByRole("navigation", { name: "Bots" }).boundingBox();
  expect(nav?.width).toBe(272);
  const column = await page
    .getByRole("log", { name: "Messages" })
    .locator(":scope > div")
    .boundingBox();
  expect(column?.width).toBe(760);
  const composer = page.getByRole("textbox", { name: "Message" }).locator("xpath=ancestor::form");
  expect((await composer.boundingBox())?.height).toBe(48);
  await expect(composer).toHaveCSS("border-radius", "16px");
  await expect(composer).toHaveCSS("background-color", "rgb(22, 22, 22)");
  await page.screenshot({ path: "test-results/bots-layout.png" });
});

test("bots.37 the sidebar's edge drags between 220 and 420 px, moves by arrow keys, resets on a double-click, and keeps its width after a reload", async ({
  page,
  reef,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await open(page, reef);
  const nav = page.getByRole("navigation", { name: "Bots" });
  const edge = nav.getByRole("separator", { name: "Resize sidebar" });
  const width = async () => (await nav.boundingBox())?.width;
  const drag = async (to: number) => {
    await edge.hover();
    await page.mouse.down();
    await page.mouse.move(to, 300, { steps: 4 });
    await page.mouse.up();
  };
  const saves: number[] = [];
  page.on("request", (r) => {
    if (r.url().endsWith("/api/owner/sidebar")) saves.push(r.postDataJSON().width);
  });
  const saved = (px: number) =>
    page.waitForResponse(
      (r) =>
        r.url().endsWith("/api/owner/sidebar") && r.request().postDataJSON().width === px && r.ok(),
    );
  const wide = saved(350);
  await drag(350);
  expect(await width()).toBe(350);
  await wide;
  await page.screenshot({ path: "test-results/bots-wide.png" });
  // A new launch is a new port, so the browser holds nothing of the last one.
  await page.evaluate(() => localStorage.clear());
  await page.reload();
  await expect(edge).toHaveAttribute("aria-valuenow", "350");
  expect(await width()).toBe(350);

  await edge.focus();
  await page.keyboard.press("ArrowRight");
  expect(await width()).toBe(366);
  await page.keyboard.press("ArrowLeft");
  expect(await width()).toBe(350);

  await drag(900);
  expect(await width()).toBe(420);
  const least = saved(220);
  await drag(20);
  expect(await width()).toBe(220);
  await least;
  saves.length = 0;
  const usual = saved(272);
  await edge.dblclick();
  expect(await width()).toBe(272);
  await usual;
  // The two clicks move nothing, so they save nothing: a queue of saves is lost if the app closes.
  expect(saves).toEqual([272]);
  await page.reload();
  await expect(edge).toHaveAttribute("aria-valuenow", "272");
});

test("bots.30 with no bots the whole window, sidebar too, says No bots yet with New bot", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const reefBot = (await (await page.request.get(reef.api("/api/bots"))).json())[0].id;
  const res = await page.request.delete(reef.api(`/api/bots/${reefBot}`));
  expect(res.status()).toBe(204);

  await expect(page.getByRole("heading", { name: "No bots yet" })).toBeVisible();
  await expect(page.getByRole("navigation", { name: "Bots" })).toHaveCount(0);
  await expect(page.getByRole("textbox", { name: "Message" })).toHaveCount(0);
  await page.screenshot({ path: "test-results/bots-none.png" });
  await page.getByRole("button", { name: "New bot" }).click();
  await expect(modal(page)).toBeVisible();
});

test("bots.3 New bot opens a modal with a creature and colour chosen, Sonnet and Medium", async ({
  page,
  reef,
}) => {
  // 0.95 picks index 8 of the nine looks and of the nine colours: Seal and Pink. 0 picks index 0:
  // Jellyfish and Brown.
  await page.addInitScript(() => {
    (window as unknown as { draw: number }).draw = 0.95;
    Math.random = () => (window as unknown as { draw: number }).draw;
  });
  await open(page, reef);
  await page.getByRole("button", { name: "New bot" }).click();

  const picked = (group: string) =>
    modal(page).getByRole("radiogroup", { name: group }).getByRole("radio", { checked: true });
  await expect(picked("Creature")).toHaveAccessibleName("Seal");
  await expect(picked("Colour")).toHaveAccessibleName("Pink");
  await expect(modal(page).getByRole("button", { name: "Model: Sonnet" })).toBeVisible();
  await expect(modal(page).getByRole("radio", { name: "Medium" })).toBeChecked();
  await page.screenshot({ path: "test-results/bots.png" });

  await page.keyboard.press("Escape");
  await expect(modal(page)).toBeHidden();
  await page.evaluate(() => {
    (window as unknown as { draw: number }).draw = 0;
  });
  await page.getByRole("button", { name: "New bot" }).click();
  await expect(picked("Creature")).toHaveAccessibleName("Jellyfish");
  await expect(picked("Colour")).toHaveAccessibleName("Brown");
});

test("bots.31 the New bot dialog's Model menu lists three models, Escape closes the menu not the dialog, and a pick sets the model and closes the menu", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await page.getByRole("button", { name: "New bot" }).click();
  await modal(page).getByRole("textbox", { name: "Name" }).fill("Scout");

  await modal(page).getByRole("button", { name: "Model: Sonnet" }).click();
  await expect(modal(page).getByRole("menuitemradio")).toHaveCount(3);
  await page.keyboard.press("Escape");
  await expect(modal(page).getByRole("menu")).toHaveCount(0);
  await expect(modal(page)).toBeVisible();

  await modal(page).getByRole("button", { name: "Model: Sonnet" }).click();
  await modal(page).getByRole("heading", { name: "New bot" }).click();
  await expect(modal(page).getByRole("menu")).toHaveCount(0);

  await modal(page).getByRole("button", { name: "Model: Sonnet" }).click();
  await modal(page).getByRole("menuitemradio", { name: "Opus" }).click();
  await expect(modal(page).getByRole("menu")).toHaveCount(0);
  await expect(modal(page).getByRole("button", { name: "Model: Opus" })).toBeVisible();
});

test("bots.4 Create makes the bot and opens its chat, with no name it makes nothing", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await page.getByRole("button", { name: "New bot" }).click();
  await modal(page).getByRole("button", { name: "Create" }).click();
  await expect(modal(page)).toBeVisible();
  await expect(bots(page)).toHaveText(named("Reef"));

  await modal(page).getByRole("textbox", { name: "Name" }).fill("Scout");
  await modal(page).getByRole("button", { name: "Create" }).click();
  await expect(modal(page)).toBeHidden();
  await expect(island(page, "Scout")).toBeVisible();
  await expect(bots(page)).toHaveText(named("Scout", "Reef"));

  await page.getByRole("textbox", { name: "Message" }).fill("hello Scout");
  await page.getByRole("button", { name: "Send" }).click();
  await expect(page.getByRole("log", { name: "Messages" })).toContainText("Scout here.");
});

test("bots.29 a refused Create shows the server's words in the footer, the dialog stays and no bot is made", async ({
  page,
  reef,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await open(page, reef);
  await page.getByRole("button", { name: "New bot" }).click();
  await modal(page).getByRole("textbox", { name: "Name" }).fill(" ");
  await modal(page).getByRole("button", { name: "Create" }).click();

  await expect(modal(page).getByRole("alert")).toHaveText(/^Couldn't create: .+/);
  await expect(modal(page)).toBeVisible();
  await expect(modal(page).getByRole("button", { name: "Create" })).toBeEnabled();
  await expect(bots(page)).toHaveText(named("Reef"));
  expect(await saved(page, reef)).toHaveLength(1);
  await settled(modal(page));
  await page.screenshot({ path: "test-results/new-bot-error.png" });
});

test("profile.9 Change look opens the picker on the bot's look and colour; Save changes them, Cancel and Escape change nothing", async ({
  page,
  reef,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await open(page, reef);
  const bot = async () => {
    const [reefBot] = await (await page.request.get(reef.api("/api/bots"))).json();
    return { id: reefBot.id, look: reefBot.look, colour: reefBot.colour };
  };
  const { id } = await bot();
  const patch = await page.request.patch(reef.api(`/api/bots/${id}`), {
    data: { look: "seal", colour: "purple" },
  });
  expect(patch.ok()).toBe(true);
  const before = { id, look: "seal", colour: "purple" };
  const other = "octopus";
  const colour = "Pink";
  const label = (s: string) => s[0].toUpperCase() + s.slice(1);
  await page.reload();
  await toProfile(page, "Reef");
  const dialog = page.getByRole("dialog", { name: "Change look" });
  const picked = (group: string) =>
    dialog.getByRole("radiogroup", { name: group }).getByRole("radio", { checked: true });

  await page.getByRole("button", { name: "Change look" }).click();
  await expect(dialog.getByText("Reef", { exact: true })).toBeVisible();
  await expect(picked("Creature")).toHaveAccessibleName(label(before.look));
  await expect(picked("Colour")).toHaveAccessibleName("Violet");
  await settled(dialog);
  await page.screenshot({ path: "test-results/change-look.png" });
  await dialog.getByRole("radio", { name: label(other) }).click();
  await dialog.getByRole("radio", { name: colour }).click();
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(dialog).toBeHidden();
  await page.waitForTimeout(500);
  expect(await bot()).toEqual(before);

  await page.getByRole("button", { name: "Change look" }).click();
  await expect(picked("Creature")).toHaveAccessibleName(label(before.look));
  await dialog.getByRole("button", { name: "Next look" }).click();
  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
  await page.waitForTimeout(500);
  expect(await bot()).toEqual(before);

  await page.getByRole("button", { name: "Change look" }).click();
  await dialog.getByRole("radio", { name: label(other) }).click();
  await dialog.getByRole("radio", { name: colour }).click();
  await dialog.getByRole("button", { name: "Save" }).click();
  await expect(dialog).toBeHidden();
  await expect.poll(bot).toEqual({ id, look: other, colour: colour.toLowerCase() });
});

test("bots.6 a Profile change saves with no Save button and survives a reload", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const profile = await toProfile(page, "Reef");
  await expect(page.getByRole("button", { name: /save/i })).toHaveCount(0);

  await profile.getByRole("button", { name: "Edit" }).click();
  const persona = profile.getByRole("textbox", { name: "Job and voice" });
  await persona.fill("Keeps the tide table.");
  await makeBot(page, reef, "Cy");
  await expect(bots(page).filter({ hasText: "Cy" })).toBeVisible();
  await expect(persona).toHaveValue("Keeps the tide table.");
  await profile.getByRole("button", { name: "Model: Sonnet" }).click();
  await profile.getByRole("menuitemradio", { name: "Opus" }).click();
  await profile.getByRole("radio", { name: "High" }).click();
  await expect
    .poll(() => saved(page, reef))
    .toContainEqual(["Reef", "Keeps the tide table.", "opus", "high"]);

  await page.reload();
  await expect(profile.getByText("Keeps the tide table.")).toBeVisible();
  await expect(profile.getByRole("button", { name: "Model: Opus" })).toBeVisible();
  await expect(profile.getByRole("radio", { name: "High" })).toBeChecked();
});

test("bots.11 Delete asks to confirm, then the bot is gone, also after a reload", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await makeBot(page, reef, "Scout");
  await bots(page).filter({ hasText: "Scout" }).click();
  const profile = await toProfile(page, "Scout");

  await profile.getByRole("button", { name: "Delete Scout" }).click();
  await expect(profile.getByText("Delete Scout?")).toBeVisible();
  await profile.getByRole("button", { name: "Cancel" }).click();
  await expect(profile.getByText("Delete Scout?")).toBeHidden();
  await expect(bots(page)).toHaveText(named("Scout", "Reef"));

  await profile.getByRole("button", { name: "Delete Scout" }).click();
  await profile.getByRole("button", { name: "Delete", exact: true }).click();
  await expect(bots(page)).toHaveText(named("Reef"));
  await expect(island(page, "Reef")).toBeVisible();

  await page.reload();
  await expect(bots(page)).toHaveText(named("Reef"));
});

test("bots.19 deleting a bot clears its draft, and a new bot starts with an empty one", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const scout = await makeBot(page, reef, "Scout");
  await bots(page).filter({ hasText: "Scout" }).click();
  await page.getByRole("textbox", { name: "Message Scout" }).fill("half a thought");
  const draft = () => page.evaluate((id) => localStorage.getItem(`reef.draft.${id}`), scout);
  await expect.poll(draft).toBe("half a thought");
  const profile = await toProfile(page, "Scout");
  await profile.getByRole("button", { name: "Delete Scout" }).click();
  await profile.getByRole("button", { name: "Delete", exact: true }).click();
  await expect(bots(page)).toHaveText(named("Reef"));
  await expect.poll(draft).toBeNull();

  expect(await makeBot(page, reef, "Quill")).not.toBe(scout);
  await bots(page).filter({ hasText: "Quill" }).click();
  await expect(page.getByRole("textbox", { name: "Message Quill" })).toHaveValue("");
});

test("bots.20 the time zone defaults to this Mac's, saves at once, and survives a reload", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const profile = await toProfile(page, "Reef");

  const zone = profile.getByRole("combobox", { name: "Time zone" });
  await expect(zone).toHaveValue(reef.zone);
  await zone.selectOption("Pacific/Auckland");
  await expect
    .poll(async () => (await (await page.request.get(reef.api("/api/bots"))).json())[0].timezone)
    .toBe("Pacific/Auckland");

  await page.reload();
  await expect(zone).toHaveValue("Pacific/Auckland");
});

test("bots.36 a bot with a pending card has an amber Needs you dot in its sidebar row, gone with no reload once the card is answered", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const dot = bots(page).filter({ hasText: /^Reef/ }).getByRole("img", { name: "Needs you" });
  await expect(dot).toHaveCount(0);
  await page.getByRole("textbox", { name: "Message" }).fill("I like oat milk");
  await page.getByRole("button", { name: "Send" }).click();
  await expect(page.locator("article[data-card]")).toBeVisible();
  await expect(dot).toHaveCSS("background-color", "rgb(245, 199, 106)");
  await expect(
    bots(page).filter({ hasText: /^Reef/ }).getByText("Reef", { exact: true }),
  ).toHaveCSS("font-weight", "500");
  await page.screenshot({ path: "test-results/bots-needs-you.png" });

  // A failed routine run makes the bot unread too, once another bot is open.
  const made = await page.request.post(reef.api("/api/bots"), { data: { name: "Ada" } });
  expect(made.ok()).toBe(true);
  const all = await (await page.request.get(reef.api("/api/bots"))).json();
  const id = all.find((b: { name: string }) => b.name === "Reef").id;
  const routine = await page.request.post(reef.api(`/api/bots/${id}/timers`), {
    data: { name: "Morning brief", schedule: "weekdays 08:30", prompt: "Say hello", paused: false },
  });
  expect(routine.ok()).toBe(true);
  await bots(page).filter({ hasText: /^Ada/ }).click();
  await expect(page.getByRole("link", { name: "Open Ada's profile" })).toBeVisible();
  const timer = (await routine.json()).id;
  await page.request.post(reef.api(`/api/bots/${id}/timers/${timer}/run`));
  const row = bots(page).filter({ hasText: /^Reef/ });
  await expect(row).toContainText("Couldn't run");
  await expect(row.getByRole("img", { name: "Unread" })).toHaveCount(0);
  await expect(dot).toHaveCSS("background-color", "rgb(245, 199, 106)");
  await page.screenshot({ path: "test-results/bots-needs-you-unread.png" });

  // Pinned, its tile has the same one dot.
  await page.request.patch(reef.api(`/api/bots/${id}`), { data: { pinned: true } });
  await expect(
    page.getByRole("region", { name: "Pinned" }).getByRole("img", { name: "Needs you" }),
  ).toHaveCSS("background-color", "rgb(245, 199, 106)");
  await expect(row.getByRole("img", { name: "Unread" })).toHaveCount(0);
  await page.screenshot({ path: "test-results/bots-pinned-needs-you.png" });
  await row.click();

  await page.getByRole("button", { name: "Discard" }).click();
  await expect(dot).toHaveCount(0);
});

test("bots.40 a sidebar row's last message is its words on one line, without the marks of its Markdown, and one of marks alone stays", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const row = bots(page).filter({ hasText: /^Reef/ });
  await expect(row).toContainText(
    "Today See the Slack message and main: one two a b 2 * 3 snake_case <b>",
  );
  await page.screenshot({ path: "test-results/bots-preview.png" });
  await reef.hook();
  await expect(row).toContainText("---");

  // From another bot's chat: thousands of nested quotes in a row don't take the window down, and a
  // link cut short shows no marks.
  await page.request.post(reef.api("/api/bots"), { data: { name: "Scout" } });
  await bots(page)
    .filter({ hasText: /^Scout/ })
    .click();
  await expect(page.getByRole("link", { name: "Open Scout's profile" })).toBeVisible();
  await reef.hook("long");
  await expect(row).toContainText(">>>>");
  await reef.hook("link");
  await expect(row).toContainText("the report");
  await expect(row).not.toContainText("https");
});

test("bots.39 a name another bot has is refused with what to change, in New bot and in Rename", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await page.request.post(reef.api("/api/bots"), { data: { name: "Scout" } });
  await page.getByRole("button", { name: "New bot" }).click();
  await modal(page).getByRole("textbox", { name: "Name" }).fill("scout ");
  await settled(modal(page));
  const before = await modal(page).boundingBox();
  await modal(page).getByRole("button", { name: "Create" }).click();
  const taken = "Another bot has that name. Choose another name.";
  await expect(modal(page).getByRole("alert")).toHaveText(`Couldn't create: ${taken}`);
  expect(await modal(page).boundingBox()).toEqual(before);
  expect(await saved(page, reef)).toHaveLength(2);
  await page.screenshot({ path: "test-results/new-bot-name-taken.png" });
  await modal(page).getByRole("button", { name: "Cancel" }).click();

  await page.getByRole("link", { name: "Open Reef's profile" }).click();
  await page.getByRole("button", { name: "Rename" }).click();
  const field = page.getByRole("textbox", { name: "Name" });
  await field.fill("Scout");
  await page.keyboard.press("Enter");
  await expect(page.getByRole("alert")).toHaveText(taken);
  await expect(field).toHaveValue("Scout");
  await page.screenshot({ path: "test-results/rename-taken.png" });
  await field.fill("Marlin");
  await page.keyboard.press("Enter");
  await expect(page.getByRole("heading", { name: "Marlin", level: 1 })).toBeVisible();
  await expect(page.getByRole("alert")).toHaveCount(0);
});
