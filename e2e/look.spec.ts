import { readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";
import type { Locator, Page } from "@playwright/test";
import { expect, pressTab, type Reef, test } from "./fixtures";

// backend/e2e/ui_test.go scripts the flows. look.1's chat starts with the owner's "hello" and the bot's
// "Hi." (backend/e2e/ui_fixtures_test.go).
const src = join(dirname(fileURLToPath(import.meta.url)), "..", "web", "src");

async function open(page: Page, reef: Reef) {
  await page.goto(reef.url);
  await expect(page.getByRole("textbox", { name: "Message" })).toBeVisible();
}
const css = (page: Page, selector: string, ...props: string[]) =>
  page
    .locator(selector)
    .first()
    .evaluate((el, names) => names.map((n) => getComputedStyle(el).getPropertyValue(n)), props);

test("look.1 buttons, fields, the switch, bubbles and dialogs draw from the tokens", async ({
  page,
  reef,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await open(page, reef);

  await expect(page.locator('[data-from="owner"] p').first()).toBeVisible();
  await expect(page.locator('[data-from="bot"]').filter({ hasText: "Hi." })).toBeVisible();
  expect(await css(page, '[data-from="owner"] p', "border-radius", "font-size")).toEqual([
    "16px",
    "15px",
  ]);

  await page.getByRole("button", { name: "Settings" }).click();
  const settings = page.getByRole("dialog", { name: "Settings" });
  await expect(settings).toBeVisible();
  expect(await css(page, "dialog[open]", "border-radius", "background-color")).toEqual([
    "16px",
    "rgb(13, 13, 13)",
  ]);
  const finder = settings.getByRole("button", { name: "Show in Finder" });
  expect(
    await finder.evaluate((el) => {
      const s = getComputedStyle(el);
      return [s.backgroundColor, s.borderRadius, s.borderTopWidth, s.height, s.fontSize];
    }),
  ).toEqual(["rgb(33, 33, 33)", "8px", "0px", "28px", "13px"]);
  await page.keyboard.press("Escape");

  await page.getByRole("button", { name: "New bot" }).click();
  const name = page.getByRole("dialog", { name: "New bot" }).getByRole("textbox", { name: "Name" });
  expect(
    await name.evaluate((el) => {
      const s = getComputedStyle(el);
      return [s.height, s.borderRadius];
    }),
  ).toEqual(["40px", "8px"]);
  await page.keyboard.press("Escape");

  const bots: { id: number; name: string }[] = await (
    await page.request.get(reef.api("/api/bots"))
  ).json();
  const reefBot = bots.filter((b) => b.name === "Reef")[0].id;
  const made = await page.request.post(reef.api(`/api/bots/${reefBot}/timers`), {
    data: {
      name: "Morning brief",
      schedule: "weekdays 08:30",
      prompt: "Read #eng.",
      paused: false,
    },
  });
  expect(made.ok()).toBe(true);
  await page.getByRole("button", { name: "Show side panel" }).click();
  await page
    .getByRole("complementary", { name: "Reef's work" })
    .getByRole("button", { name: /^Morning brief/ })
    .click();
  const active = page.getByRole("dialog").getByRole("switch", { name: "Active" });
  // The dialog opens from a scale of .98; measure it once open.
  await page
    .getByRole("dialog")
    .evaluate((el) => Promise.all(el.getAnimations().map((a) => a.finished)));
  const size = await active.boundingBox();
  expect([size?.width, size?.height]).toEqual([36, 20]);
});

test("look.7 the page's colour scheme is dark, and scrollbars are thin with a clear track", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await expect(page.locator("html")).toHaveCSS("color-scheme", "dark");
  const log = page.getByRole("log", { name: "Messages" });
  await expect(log).toHaveCSS("scrollbar-width", "thin");
  await expect(log).toHaveCSS("scrollbar-color", "rgb(54, 54, 54) rgba(0, 0, 0, 0)");
});

test("look.4 every page has a favicon, the desktop app's own icon, served with 200", async ({
  page,
  browser,
  reef,
}) => {
  await open(page, reef);
  const icon = readFileSync(join(src, "..", "..", "desktop", "src-tauri", "icons", "32x32.png"));
  const bots: { id: number }[] = await (await page.request.get(reef.api("/api/bots"))).json();
  const origin = new URL(reef.url).origin;
  const fresh = await browser.newContext();
  for (const [p, path] of [
    [page, `/bots/${bots[0].id}`],
    [page, `/bots/${bots[0].id}/profile`],
    [await fresh.newPage(), "/"],
  ] as const) {
    await p.goto(origin + path);
    const href = await p.locator('link[rel="icon"]').getAttribute("href");
    const res = await p.request.get(new URL(href ?? "", origin).href);
    expect(res.status(), path).toBe(200);
    expect(Buffer.compare(await res.body(), icon), path).toBe(0);
  }
  await fresh.close();
});

test("dialog.2 a dialog opens with no ring on its controls, and Tab gives its first control the ring", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const row = page.getByRole("button", { name: "New bot" });
  const dialog = page.getByRole("dialog", { name: "New bot" });
  // Opened by keyboard, Chromium rings what gets the focus, as the Mac's WebKit does after a click too.
  await row.focus();
  await page.keyboard.press("Enter");
  await expect(dialog).toBeFocused();
  await expect(dialog).toHaveCSS("outline-style", "none");
  const close = dialog.getByRole("button", { name: "Close" });
  await expect(close).toHaveCSS("outline-style", "none");
  await pressTab(page);
  await expect(close).toBeFocused();
  await expect(close).toHaveCSS("outline-style", "solid");
  await page.keyboard.press("Escape");
  await expect(dialog).toHaveCount(0);
  await expect(row).toBeFocused();
});

test("dialog.1 a click outside a dialog closes it as Escape does; a press that starts inside leaves it open", async ({
  page,
  reef,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await open(page, reef);
  await page.getByRole("button", { name: "New bot" }).click();
  const dialog = page.getByRole("dialog", { name: "New bot" });
  await expect(dialog).toBeVisible();
  const name = dialog.getByRole("textbox", { name: "Name" });
  await name.fill("Drafty");

  // A drag that starts in the field and ends outside keeps the dialog.
  const field = await name.boundingBox();
  if (!field) throw new Error("no field");
  await page.mouse.move(field.x + 10, field.y + field.height / 2);
  await page.mouse.down();
  await page.mouse.move(20, 450);
  await page.mouse.up();
  await expect(dialog).toBeVisible();

  // A click inside the box, off any control, keeps it too.
  const box = await dialog.boundingBox();
  if (!box) throw new Error("no dialog");
  await page.mouse.click(box.x + 8, box.y + 8);
  await expect(dialog).toBeVisible();

  await page.mouse.click(20, 450);
  await expect(dialog).toHaveCount(0);
  const bots: { name: string }[] = await (await page.request.get(reef.api("/api/bots"))).json();
  expect(bots.map((b) => b.name)).not.toContain("Drafty");

  await page.getByRole("button", { name: "Settings" }).click();
  await expect(page.getByRole("dialog", { name: "Settings" })).toBeVisible();
  await page.mouse.click(1430, 450);
  await expect(page.getByRole("dialog", { name: "Settings" })).toHaveCount(0);
});

test("look.5 the bots, a chat, the artifacts and Usage show their shape once loading passes 300 ms, until they arrive", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const bots: { id: number }[] = await (await page.request.get(reef.api("/api/bots"))).json();
  const hold = async (path: string) => {
    let go = () => {};
    const gate = new Promise<void>((resolve) => {
      go = resolve;
    });
    await page.route(path, async (route) => {
      await gate;
      await route.continue();
    });
    return go;
  };
  const loading = (name: string) => page.getByRole("status", { name, exact: true });

  // The shape is hidden for its first 300 ms, with reduced motion on too.
  await page.emulateMedia({ reducedMotion: "reduce" });
  let go = await hold("**/api/bots/stream");
  await page.reload();
  await expect(loading("Loading bots")).toBeVisible();
  expect(
    await loading("Loading bots").evaluate((el) => {
      const again = el.cloneNode(true) as Element;
      el.after(again);
      const [late] = again.getAnimations();
      late.pause();
      const at = (ms: number) => {
        late.currentTime = ms;
        return getComputedStyle(again).visibility;
      };
      const seen = [at(299), at(302)];
      again.remove();
      return seen;
    }),
  ).toEqual(["hidden", "visible"]);
  go();
  await expect(loading("Loading bots")).toHaveCount(0);

  go = await hold(`**/api/bots/${bots[0].id}/stream`);
  await page.goto(reef.api(`/bots/${bots[0].id}`));
  await expect(loading("Loading messages")).toBeVisible();
  await page.screenshot({ path: "test-results/look-loading-chat.png" });
  go();
  await expect(loading("Loading messages")).toHaveCount(0);

  go = await hold(`**/api/bots/${bots[0].id}/artifacts?*`);
  await page.goto(reef.api(`/bots/${bots[0].id}/profile?tab=Artifacts`));
  await expect(loading("Loading artifacts")).toBeVisible();
  await page.screenshot({ path: "test-results/look-loading-artifacts.png" });
  go();
  await expect(loading("Loading artifacts")).toHaveCount(0);

  go = await hold("**/api/usage");
  await page.getByRole("button", { name: "Settings" }).click();
  await page.getByRole("button", { name: "Usage" }).click();
  await expect(loading("Loading cost per day")).toBeVisible();
  await expect(page.getByText("Last 7 days").first()).toBeVisible();
  await page.screenshot({ path: "test-results/look-loading-usage.png" });
  go();
  await expect(loading("Loading cost per day")).toHaveCount(0);
});

test("look.6 Usage, the artifacts and a connection search say so when there is nothing, with the way on, and a view that can't load says why with Try again", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const bots: { id: number }[] = await (await page.request.get(reef.api("/api/bots"))).json();
  await page.goto(reef.api(`/bots/${bots[0].id}/profile?tab=Artifacts`));
  await expect(page.getByText("No artifacts yet", { exact: true })).toBeVisible();
  await page.screenshot({ path: "test-results/look-empty-artifacts.png" });
  await page.getByRole("link", { name: "Open the chat" }).click();
  await expect(page.getByRole("textbox", { name: "Message" })).toBeVisible();

  await page.getByRole("button", { name: "Settings" }).click();
  const settings = page.getByRole("dialog", { name: "Settings" });
  await settings.getByRole("button", { name: "Connections" }).click();
  const search = settings.getByRole("textbox", { name: "Search connections" });
  await search.fill("Jira");
  await expect(settings.getByText('No connection called "Jira"')).toBeVisible();
  await page.screenshot({ path: "test-results/look-empty-search.png" });
  await settings.getByRole("button", { name: "Clear search" }).click();
  await expect(search).toHaveValue("");
  await expect(settings.getByRole("region", { name: "Slack" })).toBeVisible();

  let down = true;
  await page.route("**/api/usage", (route) =>
    down ? route.fulfill({ status: 500, body: "" }) : route.continue(),
  );
  await settings.getByRole("button", { name: "Usage" }).click();
  const failed = settings.getByRole("alert");
  await expect(failed).toContainText("Couldn't load usage");
  await expect(failed).toContainText("Something went wrong in Reef. Try again.");
  await page.screenshot({ path: "test-results/look-not-loaded.png" });
  down = false;
  await failed.getByRole("button", { name: "Try again" }).click();
  await expect(settings.getByText("Nothing to count yet", { exact: true })).toBeVisible();
  await page.screenshot({ path: "test-results/look-empty-usage.png" });
});

test("look.8 pressed, pointed-at and delete colours, icon sizes and the Usage chart are the design's", async ({
  page,
  reef,
}) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.goto(reef.url);
  await expect(page.getByRole("textbox", { name: "Message" })).toBeVisible();
  const pressed = async (el: Locator, colour: string) => {
    const box = await el.boundingBox();
    if (!box) throw new Error("not on screen");
    await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
    await page.mouse.down();
    await expect(el).toHaveCSS("background-color", colour);
    // Let go elsewhere: this is a look, not a click.
    await page.mouse.move(1, 1);
    await page.mouse.up();
  };
  const oddIcons = () =>
    page
      .locator("svg[aria-hidden]")
      .evaluateAll((all) =>
        all.map((s) => s.getAttribute("width")).filter((w) => ["15", "17", "18"].includes(w ?? "")),
      );

  await page.getByRole("textbox", { name: "Message" }).fill("Hi");
  await pressed(page.getByRole("button", { name: "Send" }), "rgb(212, 212, 212)");
  await page.getByRole("button", { name: "Show side panel" }).click();
  await expect(page.getByRole("button", { name: "New routine", exact: true })).toBeVisible();
  expect(await oddIcons()).toEqual([]);

  await page.getByRole("button", { name: "New bot" }).click();
  const bot = page.getByRole("dialog", { name: "New bot" });
  await expect(bot.getByRole("radio", { name: "Violet" })).toBeVisible();
  await expect(bot.getByRole("button", { name: /^Model: / })).toHaveCSS("font-weight", "500");
  await bot.getByRole("textbox", { name: "Name" }).fill("Scout");
  await pressed(bot.getByRole("button", { name: "Create" }), "rgb(212, 212, 212)");
  // A new bot's colour is drawn at random, so any one but that.
  const other = bot
    .getByRole("radiogroup", { name: "Colour" })
    .getByRole("radio", { checked: false })
    .first();
  await other.hover();
  await expect(other).toHaveCSS("box-shadow", /rgb\(139, 139, 145\) 0px 0px 0px 4px/);
  await page.keyboard.press("Escape");

  await page.getByRole("link", { name: "Open Reef's profile" }).click();
  await expect(page.getByRole("tab", { name: "General" })).toHaveCSS("font-weight", "500");
  await pressed(page.getByRole("radio", { checked: true }).first(), "rgb(33, 33, 33)");
  const web = page.getByRole("switch", { name: "Web search" });
  await web.click();
  await expect(web).toBeChecked();
  // WebKit keeps the old colour of what is pressed again while it still changes from the last press.
  await web.evaluate((el) =>
    Promise.all(el.getAnimations({ subtree: true }).map((a) => a.finished)),
  );
  await pressed(web, "rgb(212, 212, 212)");
  await page.getByRole("button", { name: "Delete Reef" }).click();
  const remove = page.getByRole("button", { name: "Delete", exact: true });
  await expect(remove).toHaveCSS("color", "rgb(42, 18, 19)");
  await pressed(remove, "rgb(221, 135, 138)");
  for (const tab of ["Connections", "Memory", "Skills"]) {
    await page.getByRole("tab", { name: tab }).click();
    expect(await oddIcons()).toEqual([]);
  }

  await page.route("**/api/usage", async (route) => {
    const res = await route.fetch();
    const usage = await res.json();
    usage.week = 12;
    usage.days = usage.days.map((d: { date: string }, i: number) => ({ ...d, usd: i }));
    await route.fulfill({ json: usage });
  });
  await page.getByRole("button", { name: "Settings" }).click();
  const settings = page.getByRole("dialog", { name: "Settings" });
  const rows = await settings
    .getByRole("radio")
    .evaluateAll((all) => new Set(all.map((a) => a.getBoundingClientRect().top)).size);
  expect(rows).toBe(1); // the twelve avatars
  await settings.getByRole("button", { name: "Shared memory" }).click();
  await expect(settings.getByRole("heading", { name: "Shared memory", level: 2 })).toBeVisible();
  expect(await oddIcons()).toEqual([]);
  await settings.getByRole("button", { name: "Usage" }).click();
  const chart = settings.getByRole("list", { name: "Cost per day" });
  const tallest = chart.getByRole("listitem").last();
  await expect(tallest).toContainText("$6.00");
  expect((await tallest.boundingBox())?.y).toBeGreaterThanOrEqual(
    (await chart.boundingBox())?.y ?? 0,
  );
  await page.screenshot({ path: "test-results/usage-chart.png" });
});

test("dialog.3 Escape or a click outside in a dialog opened from another closes only that one", async ({
  page,
  reef,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await open(page, reef);
  await page.getByRole("button", { name: "Settings" }).click();
  const settings = page.getByRole("dialog", { name: "Settings" });
  await settings.getByRole("button", { name: "Shared memory" }).click();
  const file = page.getByRole("dialog", { name: "me.md" });
  for (const close of [() => page.keyboard.press("Escape"), () => page.mouse.click(1430, 450)]) {
    await settings.getByRole("button", { name: "Edit me.md" }).click();
    await expect(file).toBeVisible();
    await close();
    await expect(file).toHaveCount(0);
    await expect(settings).toBeVisible();
  }
  await page.keyboard.press("Escape");
  await expect(settings).toHaveCount(0);
});

test("dialog.4 a dialog closed while its content loads stays closed, and the next Escape goes to the one under it", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await page.getByRole("button", { name: "Settings" }).click();
  const settings = page.getByRole("dialog", { name: "Settings" });
  await settings.getByRole("button", { name: "Shared memory" }).click();
  let load = () => {};
  const loaded = new Promise<void>((resolve) => {
    load = resolve;
  });
  await page.route("**/api/shared-memory/me.md", async (route) => {
    await loaded;
    await route.continue();
  });
  await settings.getByRole("button", { name: "Edit me.md" }).click();
  const file = page.getByRole("dialog", { name: "me.md" });
  await expect(file).toBeVisible();

  // On a busy machine the browser sends a dialog's close event late, and the file can load before it.
  await page.evaluate(() =>
    window.addEventListener("close", (e) => e.stopImmediatePropagation(), {
      capture: true,
      once: true,
    }),
  );
  await page.keyboard.press("Escape");
  await expect(file).toHaveCount(0);
  load();
  await expect(page.locator('dialog textarea[aria-label="me.md"]')).toBeAttached();
  await expect(file).toHaveCount(0);
  await page.locator('dialog[aria-label="me.md"]').dispatchEvent("close");

  await page.keyboard.press("Escape");
  await expect(settings).toHaveCount(0);
});
