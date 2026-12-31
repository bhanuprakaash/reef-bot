import { writeFile } from "node:fs/promises";
import { pathToFileURL } from "node:url";
import type { Page } from "@playwright/test";
import { expect, opened, type Reef, test } from "./fixtures";

// backend/e2e/ui_test.go scripts each flow (owner named Sam, the seeded Reef bot
// open); backend/e2e/ui_artifacts_test.go makes the artifacts Reef's folder holds when the app opens.
//   art.7: job-hunt.md, fares.csv, dashboard.html and logo.svg, in that order; the model's first call
//     writes report.md.
//   art.8: job-hunt.md, added, then changed to hold a table; Show in Finder is checked by the Go side.
//   art.9: dashboard.html, a tall page that scripts what it can reach.
//   art.23: job-hunt.md; the folder's git is locked, so the model's first call, which writes
//     report.md, can't commit it.
//   art.26: job-hunt.md, fares.csv and dashboard.html, in that order.
//   art.31: one file of each kind, and some too big, broken or odd to draw.
//   art.33: note-00.md to note-39.md over last.html, the oldest.
//   art.32: "quarterly-" 14 times over and ".md".
//   art.28: note-00.md to note-59.md; the model's first call writes latest.md.
//   art.37: note-00.md to note-59.md.
//   art.38: guide.html, a tall page with a contents link to a part further down.
//   art.39: dashboard.html.
//   art.41, art.45, art.46: the pages of backend/artifacts/testdata, and loan-numbers.html, which one of
//     them holds; art.46 has broken.view.json too. The Go side checks what art.45's Export saved.
//   art.42: half.view.json, with two parts Reef can't draw, and broken.view.json.
//   art.49: none; the model's first call writes plan.view.json.
//   art.44: loads.view.json, whose words try to load things.
test.use({ viewport: { width: 1280, height: 1000 } });

const profileTab = /\/bots\/\d+\/profile\?tab=Artifacts$/;
const pageUrl = (name: string) => new RegExp(`/bots/\\d+/artifacts/${name}$`);

async function open(page: Page, reef: Reef) {
  await page.goto(reef.url);
  await expect(page.getByRole("textbox", { name: "Message" })).toBeVisible();
}

async function toArtifact(page: Page, name: string) {
  await page.getByRole("link", { name: "Open Reef's profile" }).click();
  await page.getByRole("tab", { name: "Artifacts" }).click();
  await page.getByRole("link", { name: new RegExp(name.replace(".view.json", "")) }).click();
  await expect(page).toHaveURL(pageUrl(name));
}

test("art.7 Profile › Artifacts lists the bot's artifacts newest first; the side panel shows the newest three with View all", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const panel = page.getByRole("complementary", { name: "Reef's work" });
  await page.getByRole("button", { name: "Show side panel" }).click();
  const section = panel.getByRole("region", { name: "Artifacts" });
  await expect(section.getByRole("link").filter({ hasNotText: "View all" })).toHaveText([
    /^logo\.svg/,
    /^dashboard\.html/,
    /^fares\.csv/,
  ]);

  // The bot writes report.md: it joins both lists as it is made, and its notice opens it.
  await page.getByRole("textbox", { name: "Message" }).fill("Write the report");
  await page.getByRole("button", { name: "Send" }).click();
  const notice = page.getByRole("link", { name: "Added report.md" });
  await expect(notice).toBeVisible();
  await expect(section.getByRole("link").filter({ hasNotText: "View all" })).toHaveText([
    /^report\.md/,
    /^logo\.svg/,
    /^dashboard\.html/,
  ]);

  await section.getByRole("link", { name: "View all" }).click();
  await expect(page).toHaveURL(profileTab);
  await expect(page.getByRole("tab", { name: "Artifacts" })).toHaveAttribute(
    "aria-selected",
    "true",
  );
  const tiles = page.getByRole("tabpanel").getByRole("link");
  await expect(tiles).toHaveText([
    /report\.mdMarkdown · today \d+:\d\d$/,
    /logo\.svgSVG · today \d+:\d\d$/,
    /dashboard\.htmlHTML · today \d+:\d\d$/,
    /fares\.csvCSV · today \d+:\d\d$/,
    /job-hunt\.mdMarkdown · today \d+:\d\d$/,
  ]);

  await page.goBack();
  await notice.click();
  await expect(page).toHaveURL(pageUrl("report.md"));
  await expect(page.getByText("Fares are up.")).toBeVisible();
});

test("art.8 an artifact opens in a dialog over the page it was opened from, with its kind, times and History; an older version opens read-only", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await toArtifact(page, "job-hunt.md");
  await expect(page.getByRole("heading", { name: "job-hunt.md" })).toBeVisible();
  await expect(page.getByRole("heading", { name: "job-hunt.md" }).locator("xpath=../p")).toHaveText(
    /^Markdown · created today \d+:\d\d · updated today \d+:\d\d · 2 versions$/,
  );
  const history = page.getByRole("complementary", { name: "History" }).getByRole("link");
  await expect(history).toHaveText([/^Updated job-hunt\.md/, /^Added job-hunt\.md/]);

  // The latest version is a table; the first had one line.
  const cells = page.getByRole("cell");
  await expect(cells).toHaveText(["Acme", "interview"]);
  await expect(page.getByText("Older version · read only")).toHaveCount(0);

  await history.nth(1).click();
  await expect(page.getByRole("status")).toContainText("Older version · read only");
  await expect(page.getByText("Acme: applied")).toBeVisible();
  await expect(page.getByRole("table")).toHaveCount(0);

  await page.getByRole("link", { name: "Back to latest" }).click();
  await expect(page.getByText("Older version · read only")).toHaveCount(0);
  await expect(cells).toHaveText(["Acme", "interview"]);

  // Show in Finder asks reefd to select the file; backend/e2e/ui_test.go checks what it opened.
  const shown = page.waitForResponse((res) => res.url().endsWith("/show"));
  await page.getByRole("button", { name: "Show in Finder" }).click();
  expect((await shown).status()).toBe(204);

  await page.getByRole("dialog").getByRole("button", { name: "Close" }).click();
  await expect(page).toHaveURL(/\/bots\/\d+\/profile$/);
  await expect(page.getByRole("tab", { name: "Artifacts" })).toHaveAttribute(
    "aria-selected",
    "true",
  );
});

test("art.29 closing an artifact takes one step back to where it was opened, with the panel and the draft as they were", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const dialog = page.getByRole("dialog", { name: "fares.csv" });
  const panel = page.getByRole("complementary", { name: "Reef's work" });
  const box = page.getByRole("textbox", { name: "Message" });
  await page.getByRole("button", { name: "Show side panel" }).click();
  await box.fill("half a thought");
  const chat = page.url();

  const link = panel.getByRole("link", { name: /fares\.csv/ });
  for (const close of [
    () => dialog.getByRole("button", { name: "Close" }).click(),
    () => page.keyboard.press("Escape"),
    () => page.mouse.click(5, 5),
    () => page.goBack(),
  ]) {
    await link.click();
    await expect(dialog.getByRole("cell").first()).toBeVisible();
    await close();
    await expect(dialog).toHaveCount(0);
    await expect(page).toHaveURL(chat);
    await expect(panel).toBeVisible();
    await expect(box).toHaveValue("half a thought");
  }
  await link.click();
  await expect(dialog.getByRole("cell").first()).toBeVisible();
  await page.screenshot({ path: "test-results/artifact-dialog.png" });

  const address = page.url();
  await page.reload();
  await dialog.getByRole("button", { name: "Close" }).click();
  await expect(page).toHaveURL(chat);
  await page.goto("about:blank");
  await page.goto(address);
  await dialog.getByRole("button", { name: "Close" }).click();
  await expect(page).toHaveURL(chat);
});

test("art.9 an HTML artifact runs in a sealed frame with no fetches and no access to Reef; the dialog fits the window and the page scrolls inside", async ({
  page,
  reef,
  browserName,
}) => {
  await open(page, reef);
  await page.evaluate(() => {
    // biome-ignore lint/suspicious/noDocumentCookie: a cookie of Reef's that a script can read
    document.cookie = "reefs=own";
  });
  await toArtifact(page, "dashboard.html");
  const frame = page.locator("iframe[title=Page]");
  await expect(frame).toHaveAttribute("sandbox", "allow-scripts");
  const inside = page.frameLocator("iframe[title=Page]");
  await expect(inside.locator("#out li")).toHaveText([
    "chart: function",
    "origin: null",
    // Chromium refuses the read; WebKit gives no cookies.
    browserName === "webkit" ? "cookie: none" : "cookie: SecurityError",
    "parent: SecurityError",
    "fetch: blocked",
    "image: blocked",
    "policy: connect-src img-src",
  ]);
  await expect(inside.locator("head > meta").first()).toHaveAttribute(
    "http-equiv",
    "Content-Security-Policy",
  );

  // The dialog opens from a scale of .98; measure it once open.
  await page
    .getByRole("dialog", { name: "dashboard.html" })
    .evaluate((el) => Promise.all(el.getAnimations().map((a) => a.finished)));
  const title = page.getByRole("heading", { name: "dashboard.html" });
  const before = await title.boundingBox();
  const size = await page.evaluate(() => [document.documentElement.scrollHeight, innerHeight]);
  expect(size[0]).toBe(size[1]);
  expect((await frame.boundingBox())?.height).toBeLessThan(size[1]);

  await inside.locator("#end").scrollIntoViewIfNeeded();
  const scrolled = await inside
    .locator("html")
    .evaluate((el) => [el.scrollTop, el.scrollHeight, el.clientHeight]);
  expect(scrolled[0]).toBeGreaterThan(1000);
  expect(scrolled[1]).toBeGreaterThan(scrolled[2]);
  expect(await page.evaluate(() => scrollY)).toBe(0);
  expect(await title.boundingBox()).toEqual(before);
});

test("art.23 a Write whose commit fails leaves a notice in chat that the file isn't in History", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await page.getByRole("textbox", { name: "Message" }).fill("Write the report");
  await page.getByRole("button", { name: "Send" }).click();
  await expect(
    page.getByRole("link", { name: "Couldn't save report.md to History" }),
  ).toBeVisible();
  await expect(page.getByRole("link", { name: "Added report.md" })).toHaveCount(0);
});

test("art.26 an artifact's dialog deletes it and closes, then it is gone from Profile › Artifacts and the side panel", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await page.getByRole("button", { name: "Show side panel" }).click();
  const panel = page.getByRole("complementary", { name: "Reef's work" });
  const section = panel.getByRole("region", { name: "Artifacts" });
  await expect(section.getByRole("link", { name: /fares\.csv/ })).toBeVisible();

  await toArtifact(page, "fares.csv");
  await page.getByRole("button", { name: "Delete fares.csv" }).click();
  await expect(page.getByText("Delete fares.csv?")).toBeVisible();
  await page.getByRole("button", { name: "Cancel" }).click();
  await expect(page.getByText("Delete fares.csv?")).toHaveCount(0);

  await page.getByRole("button", { name: "Delete fares.csv" }).click();
  await page.getByRole("button", { name: "Delete", exact: true }).click();
  await expect(page).toHaveURL(/\/bots\/\d+\/profile$/);
  const tiles = page.getByRole("tabpanel").getByRole("link");
  await expect(tiles).toHaveCount(2);
  await expect(page.getByRole("link", { name: /fares\.csv/ })).toHaveCount(0);

  await page.getByRole("link", { name: "Back to chat" }).click();
  await expect(section.getByRole("link").filter({ hasNotText: "View all" })).toHaveCount(2);
  await expect(section.getByRole("link", { name: /fares\.csv/ })).toHaveCount(0);
});

test("art.28 Profile › Artifacts shows the total and pages with Show more; a new artifact shows without a reload", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await page.getByRole("link", { name: "Open Reef's profile" }).click();
  await page.getByRole("tab", { name: "Artifacts" }).click();
  const tiles = page.getByRole("tabpanel").getByRole("link");
  await expect(page.getByRole("heading", { name: "60 artifacts" })).toBeVisible();
  await expect(tiles).toHaveCount(50);

  await page.getByRole("button", { name: "Show more" }).click();
  await expect(tiles).toHaveCount(60);
  await expect(page.getByRole("button", { name: "Show more" })).toHaveCount(0);
  await expect(page.getByRole("link", { name: /note-00\.md/ })).toBeVisible();

  // The page stays on the tab while the bot writes latest.md: the snapshot's change reloads the list.
  const sent = await page.evaluate(async () => {
    const id = /\/bots\/(\d+)\//.exec(location.pathname)?.[1];
    const res = await fetch(`/api/bots/${id}/messages`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ id: "m1", text: "Write the latest" }),
    });
    return res.status;
  });
  expect(sent).toBe(202);
  await expect(page.getByRole("heading", { name: "61 artifacts" })).toBeVisible();
  await expect(tiles).toHaveCount(61);
  await expect(page.getByRole("link", { name: /latest\.md/ })).toBeVisible();
});

test("art.37 the search in Profile › Artifacts finds by name among all of them, not only those loaded", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await page.getByRole("link", { name: "Open Reef's profile" }).click();
  await page.getByRole("tab", { name: "Artifacts" }).click();
  const tiles = page.getByRole("tabpanel").getByRole("link");
  await expect(tiles).toHaveCount(50);
  await expect(page.getByRole("link", { name: /note-03\.md/ })).toHaveCount(0);

  const search = page.getByRole("textbox", { name: "Search artifacts" });
  await search.fill(" NOTE-03 ");
  await expect(tiles).toHaveText([/note-03\.md/]);
  await expect(page.getByRole("heading", { name: "1 artifact", exact: true })).toBeVisible();
  await page.screenshot({ path: "test-results/artifacts-search.png" });

  // What it finds pages as the whole list does.
  await search.fill("note");
  await expect(page.getByRole("heading", { name: "60 artifacts" })).toBeVisible();
  await page.getByRole("button", { name: "Show more" }).click();
  await expect(tiles).toHaveCount(60);

  await search.fill("fares");
  await expect(page.getByText('No artifact called "fares"')).toBeVisible();
  await expect(tiles).toHaveCount(0);
  await expect(search).toBeFocused();
  await page.screenshot({ path: "test-results/artifacts-search-none.png" });
  await page.getByRole("button", { name: "Clear search" }).click();
  await expect(search).toHaveValue("");
  await expect(page.getByRole("heading", { name: "60 artifacts" })).toBeVisible();
});

test("art.30 an artifact that didn't open can be tried again; one that is gone says so", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await page.getByRole("button", { name: "Show side panel" }).click();
  const dialog = page.getByRole("dialog", { name: "fares.csv" });
  const again = dialog.getByRole("button", { name: "Try again" });
  const link = page
    .getByRole("complementary", { name: "Reef's work" })
    .getByRole("link", { name: /fares\.csv/ });
  for (const what of [/\/artifacts\/fares\.csv$/, /\/artifacts\/fares\.csv\/.+/]) {
    const api = (url: URL) => url.pathname.startsWith("/api/") && what.test(url.pathname);
    await page.route(api, (route) => route.fulfill({ status: 500 }));
    await link.click();
    await expect(dialog.getByRole("alert")).toHaveText("Couldn't open fares.csv.");
    await page.screenshot({ path: "test-results/artifact-try-again.png" });
    await page.unroute(api);
    await again.click();
    await expect(dialog.getByRole("cell").first()).toBeVisible();
    await expect(again).toHaveCount(0);
    await page.keyboard.press("Escape");
    await expect(dialog).toHaveCount(0);
  }
  await page.route("**/api/**/artifacts/fares.csv", (route) =>
    route.fulfill({ status: 404, json: { error: "no such artifact" } }),
  );
  await link.click();
  await expect(dialog.getByRole("alert")).toHaveText("Couldn't open fares.csv. It may be gone.");
  await expect(again).toHaveCount(0);
});

const previewOf = (page: Page, name: RegExp) =>
  page.getByRole("tabpanel").getByRole("link", { name }).locator("[data-preview]");

test("art.31 an artifact's card draws the file as its dialog does, or its type when it can't", async ({
  page,
  reef,
  browser,
}) => {
  await open(page, reef);
  await page.getByRole("link", { name: "Open Reef's profile" }).click();
  await page.getByRole("tab", { name: "Artifacts" }).click();
  const hunt = previewOf(page, /^job-hunt\.md Markdown · today/);
  await expect(hunt.locator("h1")).toHaveText("Job hunt");
  await expect(hunt.locator("td")).toHaveText(["Acme", "applied"]);
  await expect(hunt.locator("a")).toHaveCount(0);

  const frame = previewOf(page, /dashboard\.html/).locator("iframe");
  await expect(frame.contentFrame().getByRole("heading", { name: "Offers" })).toBeVisible();
  await expect(previewOf(page, /fares\.csv/).locator("th")).toHaveText(["route", "fare"]);
  await expect(previewOf(page, /fares\.csv/).locator("td")).toHaveText(["BLR-DEL", "4,200"]);
  await expect(previewOf(page, /huge\.csv/).locator("tbody tr")).toHaveCount(5);
  await expect(previewOf(page, /huge\.md/).locator("h1")).toHaveText("Huge");
  await page.screenshot({ path: "test-results/artifact-cards.png" });

  const words = previewOf(page, /notes\.txt/).locator("pre");
  expect(await words.textContent()).toBe("plain words\n  <b>as they are</b>");

  const svg = previewOf(page, /logo\.svg/);
  await svg.scrollIntoViewIfNeeded();
  await expect
    .poll(() => svg.locator("img").evaluate((el) => (el as HTMLImageElement).naturalWidth))
    .toBe(80);
  for (const [name, type] of [
    [/huge\.html/, "HTML"],
    [/chart\.html/, "HTML"],
    [/blank\.html/, "HTML"],
    [/deep\.md/, "MD"],
    [/broken\.png/, "PNG"],
    [/empty\.txt/, "TXT"],
    [/offers\.xlsx/, "XLSX"],
  ] as const) {
    await previewOf(page, name).scrollIntoViewIfNeeded();
    await expect(previewOf(page, name)).toHaveText(type);
  }
  await page.screenshot({ path: "test-results/artifact-cards-tiles.png" });
  const tiles = await page.getByRole("tabpanel").getByRole("link").all();
  expect(tiles).toHaveLength(15);
  const heights = await Promise.all(tiles.map(async (t) => (await t.boundingBox())?.height));
  expect(new Set(heights).size).toBe(1);

  await previewOf(page, /dashboard\.html/).scrollIntoViewIfNeeded();
  const box = await previewOf(page, /dashboard\.html/).boundingBox();
  await page.mouse.click((box?.x ?? 0) + 20, (box?.y ?? 0) + 20);
  await expect(page).toHaveURL(pageUrl("dashboard.html"));

  // Scrollbars that always show, as a Mac's do with a mouse: the page on a card has none.
  const withBars = await browser.browserType().launch({ ignoreDefaultArgs: ["--hide-scrollbars"] });
  const wide = await withBars.newPage();
  await open(wide, reef);
  await wide.getByRole("link", { name: "Open Reef's profile" }).click();
  await wide.getByRole("tab", { name: "Artifacts" }).click();
  const tall = previewOf(wide, /tall\.html/);
  await tall.scrollIntoViewIfNeeded();
  await expect(tall.locator("iframe")).toBeVisible();
  const root = tall.locator("iframe").contentFrame().locator("html");
  await expect(root.locator("p").first()).toBeVisible();
  expect(await root.evaluate((el) => innerWidth - el.clientWidth)).toBe(0);
  await withBars.close();
});

test("art.33 a page on a card loads only while the card is on screen", async ({ page, reef }) => {
  const loaded: string[] = [];
  page.on("request", (r) => {
    if (r.url().includes("/content")) loaded.push(r.url());
  });
  await open(page, reef);
  await page.getByRole("link", { name: "Open Reef's profile" }).click();
  await page.getByRole("tab", { name: "Artifacts" }).click();
  await expect(previewOf(page, /note-39\.md/).locator("h1")).toHaveText("Note 39");
  expect(loaded).toEqual([]);
  const last = previewOf(page, /last\.html/);
  await last.scrollIntoViewIfNeeded();
  await expect(last.locator("iframe")).toHaveCount(1);
  expect(loaded).toHaveLength(1);
  await previewOf(page, /note-39\.md/).scrollIntoViewIfNeeded();
  await expect(last.locator("iframe")).toHaveCount(0);
});

test("art.32 a very long name leaves the title its room and Delete clear of Close, also while it asks", async ({
  page,
  reef,
}) => {
  await page.setViewportSize({ width: 1000, height: 800 });
  await open(page, reef);
  const name = `${"quarterly-".repeat(14)}.md`;
  await toArtifact(page, name);
  const dialog = page.getByRole("dialog", { name });
  const fits = async () => {
    const close = await dialog.getByRole("button", { name: "Close" }).boundingBox();
    const remove = await dialog
      .getByRole("button", { name: /^Delete/ })
      .last()
      .boundingBox();
    const title = await dialog.getByRole("heading", { name }).boundingBox();
    expect((remove?.x ?? 0) + (remove?.width ?? 0)).toBeLessThanOrEqual(close?.x ?? 0);
    expect(title?.width ?? 0).toBeGreaterThan(150);
    expect(
      await dialog.evaluate((el) => Math.max(...[el, ...el.children].map((e) => e.scrollLeft))),
    ).toBe(0);
  };
  await fits();
  await dialog.getByRole("button", { name: `Delete ${name}` }).click();
  await expect(dialog.getByText(`Delete ${name}?`)).toBeVisible();
  await fits();
  await page.screenshot({ path: "test-results/artifact-long-name.png" });
});

test("art.34 a page on a card never runs its scripts, and Reef stays usable", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await page.getByRole("link", { name: "Open Reef's profile" }).click();
  await page.getByRole("tab", { name: "Artifacts" }).click();
  const frame = previewOf(page, /endless\.html/).locator("iframe");
  await expect(frame).toHaveAttribute("sandbox", "");
  await expect(frame).toHaveAttribute("srcdoc", /script-src 'none'/);
  const body = frame.contentFrame().locator("body");
  await expect(body).toContainText("Offers");
  await expect(body.getByText("ran", { exact: true })).toHaveCount(0);
  await page.getByRole("tab", { name: "Memory" }).click();
  await expect(page.getByRole("tab", { name: "Memory" })).toHaveAttribute("aria-selected", "true");
});

test("art.35 an opened page can't take its frame to another site", async ({ page, reef }) => {
  const asked: string[] = [];
  await page.route("http://elsewhere.example/**", (route) => {
    asked.push(route.request().url());
    return route.fulfill({ body: "elsewhere" });
  });
  await open(page, reef);
  const refused = page.waitForEvent("console", (m) => /frame-src/.test(m.text()));
  await toArtifact(page, "leaves.html");
  await refused;
  expect(asked).toEqual([]);
});

test("art.36 Escape while an artifact is being deleted goes back one page, and it is deleted", async ({
  page,
  reef,
}) => {
  let release = () => {};
  const held = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route("**/api/bots/*/artifacts/fares.csv", async (route) => {
    if (route.request().method() === "DELETE") await held;
    await route.fallback();
  });
  await open(page, reef);
  await toArtifact(page, "fares.csv");
  const dialog = page.getByRole("dialog", { name: "fares.csv" });
  await dialog.getByRole("button", { name: "Delete fares.csv" }).click();
  await dialog.getByRole("button", { name: "Delete", exact: true }).click();
  await page.keyboard.press("Escape");
  await expect(page).toHaveURL(/\/profile$/);
  release();
  await expect(page.getByRole("tabpanel").getByRole("link", { name: /fares\.csv/ })).toHaveCount(0);
  await page.waitForTimeout(500);
  await expect(page).toHaveURL(/\/profile$/);
});

test("art.38 a contents link in an opened page scrolls to its part, and Close still takes one step back", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await toArtifact(page, "guide.html");
  const inside = page.frameLocator("iframe[title=Page]");
  const part = inside.getByRole("heading", { name: "Café" });
  await expect(part).not.toBeInViewport();
  await inside.getByRole("link", { name: "To the café" }).click();
  await expect(part).toBeInViewport();
  await expect(inside.getByRole("heading", { name: "Guide" })).toHaveCount(1);

  const dialog = page.getByRole("dialog", { name: "guide.html" });
  await dialog.getByRole("button", { name: "Close" }).click();
  await expect(dialog).toHaveCount(0);
  await expect(page).toHaveURL(/\/bots\/\d+\/profile$/);
  await expect(page.getByRole("tab", { name: "Artifacts" })).toHaveAttribute(
    "aria-selected",
    "true",
  );
});

test("art.39 the dialog of an opened page says no network only in a window with WebRTC off", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await toArtifact(page, "dashboard.html");
  const dialog = page.getByRole("dialog", { name: "dashboard.html" });
  await expect(dialog.getByText("Runs sealed: no Reef, no cookies.")).toBeVisible();
  await expect(dialog.getByText("no network")).toHaveCount(0);

  // As in the Mac app's window.
  await page.addInitScript(() => {
    delete (window as { RTCPeerConnection?: unknown }).RTCPeerConnection;
  });
  await page.reload();
  await expect(dialog.getByText("Runs sealed: no network, no Reef, no cookies.")).toBeVisible();
});

test("art.41 a page Reef draws opens with its figures, charts, tables, timelines, steps and flows, and runs the page it holds sealed", async ({
  page,
  reef,
}, testInfo) => {
  await open(page, reef);
  await toArtifact(page, "dashboard.view.json");
  const dialog = page.getByRole("dialog");
  await expect(dialog.getByRole("heading", { name: "Job hunt" })).toBeVisible();
  await expect(dialog.getByText("4 more than last month")).toBeVisible();
  await expect(dialog.getByText("No reply, 12 days")).toBeVisible();
  await expect(dialog.getByText("Answer Northwind")).toBeVisible();
  await opened(dialog);
  await page.screenshot({ path: testInfo.outputPath("page-dashboard.png") });

  const chart = dialog.getByRole("application", { name: "Applications and replies a week" });
  const box = await chart.boundingBox();
  await chart.hover({ position: { x: (box?.width ?? 0) - 40, y: 80 } });
  await expect(chart.locator("[aria-live]")).toHaveText("Dec 153Applications1Replies");
  await page.mouse.move(0, 0);
  await chart.focus();
  await page.keyboard.press("ArrowRight");
  await expect(chart.locator("[aria-live]")).toHaveText("Oct 205Applications1Replies");
  await page.goBack();

  await page.getByRole("link", { name: /report/ }).click();
  await expect(dialog.getByRole("heading", { name: "What was compared" })).toBeVisible();
  await expect(
    dialog.getByRole("img", {
      name: "How a photo is copied: Mac to Disk at home, every hour; Mac to Cloud, each night; Disk at home to Restore, lost Mac; Cloud to Restore, fire",
    }),
  ).toBeVisible();
  await expect(dialog.getByRole("application", { name: "Cost over three years" })).toBeVisible();
  await page.goBack();

  await page.getByRole("link", { name: /explainer/ }).click();
  await dialog.getByRole("button", { name: "2. Interest comes first" }).click();
  await expect(dialog.getByText("At the start you owe the most")).toBeVisible();
  const frame = dialog.locator("iframe");
  await expect(frame).toHaveAttribute("sandbox", "allow-scripts");
  await expect(frame.contentFrame().getByText("ran as null")).toBeVisible();
});

test("art.42 a part Reef can't draw says why in its place and the rest is drawn; a file that is no page says why and shows its text", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await toArtifact(page, "half.view.json");
  const dialog = page.getByRole("dialog");
  await expect(dialog.getByRole("note")).toHaveText([
    'This part can\'t be shown. Block 2: Reef has no block "gauge".',
    "This part can't be shown. Block 3 (chart): each series needs one value a label.",
  ]);
  await expect(dialog.getByText("Before", { exact: true })).toBeVisible();
  await expect(dialog.getByText("After", { exact: true })).toBeVisible();
  // Whole numbers get whole steps: 9 of something has no 2.5.
  await expect(dialog.getByRole("application", { name: "Applied" }).locator("svg text")).toHaveText(
    ["0", "5", "10", "Oct", "Nov"],
  );
  await page.goBack();

  await page.getByRole("link", { name: /broken/ }).click();
  await expect(dialog.getByRole("alert")).toHaveText(
    "This file is not valid JSON: unexpected end of JSON input.",
  );
  await expect(dialog.locator("pre")).toHaveText('{"title":"Broken"');
  await expect(dialog.getByRole("button", { name: "Export" })).toHaveCount(0);
});

test("art.44 an opened page Reef draws loads nothing from outside Reef, and shows no HTML and no images", async ({
  page,
  reef,
}) => {
  const asked: string[] = [];
  page.on("request", (r) => asked.push(new URL(r.url()).origin));
  await open(page, reef);
  await toArtifact(page, "loads.view.json");
  const dialog = page.getByRole("dialog");
  await expect(dialog.getByText("Seen")).toBeVisible();
  await expect(dialog.getByRole("cell")).toHaveText("<img src=http://elsewhere.example/f.png>");
  await expect(dialog.getByRole("link", { name: "a link" })).toBeVisible();
  await expect(dialog.locator("img, script, iframe")).toHaveCount(0);
  expect(new Set(asked)).toEqual(new Set([new URL(reef.url).origin]));
});

test("art.45 Export saves a page Reef draws as one file that opens without Reef, runs no script and loads nothing", async ({
  page,
  reef,
  browser,
}, testInfo) => {
  await open(page, reef);
  await toArtifact(page, "explainer.view.json");
  const dialog = page.getByRole("dialog");
  const saved = page.waitForResponse(/\/export$/);
  await dialog.getByRole("button", { name: "Export" }).click();
  const answer = await saved;
  expect(answer.status()).toBe(204);

  const file = testInfo.outputPath("explainer.html");
  await writeFile(file, answer.request().postData() ?? "");
  const context = await browser.newContext({ javaScriptEnabled: false });
  const alone = await context.newPage();
  const asked: string[] = [];
  alone.on("request", (r) => asked.push(r.url()));
  await alone.goto(pathToFileURL(file).href);
  await expect(alone).toHaveTitle("How a home loan is paid off");
  await expect(alone.getByText("The bank picks one monthly amount")).toBeVisible();
  await expect(alone.getByText("An extra payment goes to the loan alone")).toBeVisible();
  await expect(
    alone.getByText("Try your own numbers: open loan-numbers.html in Reef to use it."),
  ).toBeVisible();
  await expect(alone.locator("script, iframe, button")).toHaveCount(0);
  await expect(alone.locator("body")).toHaveCSS("background-color", "rgb(0, 0, 0)");
  expect(asked).toEqual([pathToFileURL(file).href]);
  await alone.screenshot({ path: testInfo.outputPath("page-exported.png"), fullPage: true });

  await page.goBack();
  await page.getByRole("link", { name: /report/ }).click();
  const second = page.waitForResponse(/\/export$/);
  await dialog.getByRole("button", { name: "Export" }).click();
  const report = testInfo.outputPath("report.html");
  await writeFile(report, (await second).request().postData() ?? "");
  await alone.goto(pathToFileURL(report).href);
  await expect(alone.getByRole("cell", { name: "$324" })).toBeVisible();
  const chart = await alone.locator("svg").first().boundingBox();
  expect(chart?.width).toBeGreaterThan(200);
  await context.close();
});

test("art.46 the card of a page Reef draws shows it small and runs no page it holds; one Reef can't read shows its type", async ({
  page,
  reef,
}, testInfo) => {
  await open(page, reef);
  await page.getByRole("link", { name: "Open Reef's profile" }).click();
  await page.getByRole("tab", { name: "Artifacts" }).click();
  await expect(previewOf(page, /dashboard/).locator("h1")).toHaveText("Job hunt");
  await expect(previewOf(page, /report/).locator("h1")).toHaveText(
    "Which backup plan for the family photos",
  );
  const explainer = previewOf(page, /explainer/);
  await expect(explainer.getByText("Open to use.")).toBeAttached();
  await expect(explainer.locator("iframe")).toHaveCount(0);
  await expect(previewOf(page, /broken/)).toHaveText("JSON");
  await page.screenshot({ path: testInfo.outputPath("page-cards.png") });
});

test("art.49 a page Reef draws goes by its name without .view.json in the chat, the lists, its dialog and History", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await page.getByRole("textbox", { name: "Message" }).fill("Make me a page of the plan");
  await page.getByRole("button", { name: "Send" }).click();
  const notice = page.getByRole("link", { name: "Added plan", exact: true });
  await expect(notice).toBeVisible();
  await expect(
    page.getByRole("log", { name: "Messages" }).getByText("I made your page (plan)."),
  ).toBeVisible();
  await expect(page.locator("body")).not.toContainText(".view.json");

  await notice.click();
  const dialog = page.getByRole("dialog");
  await expect(dialog.getByRole("heading", { name: "plan", exact: true })).toBeVisible();
  await expect(dialog.getByRole("heading", { name: "The plan" })).toBeVisible();
  await expect(dialog.getByText("Added plan", { exact: true })).toBeVisible();
  await expect(dialog.getByRole("button", { name: "Delete plan", exact: true })).toBeVisible();
  await expect(dialog).not.toContainText(".view.json");
  await page.goBack();

  await page.getByRole("link", { name: "Open Reef's profile" }).click();
  await page.getByRole("tab", { name: "Artifacts" }).click();
  await expect(page.getByRole("tabpanel").getByRole("link", { name: /plan/ })).toBeVisible();
  await expect(page.getByRole("tabpanel")).not.toContainText(".view.json");
});
