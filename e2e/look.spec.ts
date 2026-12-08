import { readdirSync, readFileSync } from "node:fs";
import { dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { expect, type Page, test } from "@playwright/test";

// The replies are scripted in backend/e2e/ui_test.go, which sets REEF_URL.
const reefUrl = process.env.REEF_URL ?? "";
const api = (path: string) => new URL(path, reefUrl).href;
const src = join(dirname(fileURLToPath(import.meta.url)), "..", "web", "src");

// sources lists web/src's code files with their text, paths relative to web/src.
function sources(): { path: string; text: string }[] {
  const walk = (dir: string): string[] =>
    readdirSync(dir, { withFileTypes: true }).flatMap((e) =>
      e.isDirectory() ? walk(join(dir, e.name)) : [join(dir, e.name)],
    );
  return walk(src)
    .filter((f) => /\.(tsx?|css)$/.test(f) && !f.endsWith(".gen.ts"))
    .map((f) => ({ path: relative(src, f), text: readFileSync(f, "utf8") }));
}
const count = (text: string, word: string) => text.split(word).length - 1;

async function open(page: Page) {
  await page.goto(reefUrl);
  await expect(page.getByRole("textbox", { name: "Message" })).toBeVisible();
}
const css = (page: Page, selector: string, ...props: string[]) =>
  page
    .locator(selector)
    .first()
    .evaluate((el, names) => names.map((n) => getComputedStyle(el).getPropertyValue(n)), props);

test("look.1 buttons, fields, the switch, bubbles and dialogs draw from the tokens", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await open(page);

  await page.getByRole("textbox", { name: "Message" }).fill("hello");
  await page.getByRole("button", { name: "Send" }).click();
  await expect(page.locator('[data-from="owner"] p').first()).toBeVisible();
  await expect(page.locator('[data-from="bot"]').filter({ hasText: "Hi." })).toBeVisible();
  expect(await css(page, '[data-from="owner"] p', "border-radius", "font-size")).toEqual([
    "16px",
    "14px",
  ]);

  await page.getByRole("button", { name: "Settings" }).click();
  const settings = page.getByRole("dialog", { name: "Settings" });
  await expect(settings).toBeVisible();
  expect(await css(page, "dialog[open]", "border-radius", "background-color")).toEqual([
    "16px",
    "rgb(22, 22, 22)",
  ]);
  const finder = settings.getByRole("button", { name: "Show in Finder" });
  expect(
    await finder.evaluate((el) => {
      const s = getComputedStyle(el);
      return [s.backgroundColor, s.borderRadius, s.borderTopWidth, s.height, s.fontSize];
    }),
  ).toEqual(["rgb(38, 38, 38)", "8px", "0px", "30px", "13px"]);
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
    await page.request.get(api("/api/bots"))
  ).json();
  const reef = bots.filter((b) => b.name === "Reef")[0].id;
  const made = await page.request.post(api(`/api/bots/${reef}/timers`), {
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
  expect([size?.width, size?.height]).toEqual([34, 20]);
});

test("look.2 no source uses rounded-[…] or transition-all, and rounded-full only on chips, tags, avatars, dots and round buttons", () => {
  const files = sources();
  for (const { path, text } of files) {
    expect(text, path).not.toMatch(/rounded-\[|transition-all|transition:\s*all/);
  }
  // Each file's round shapes, reviewed: chips, tags, avatars, dots, the switch, round buttons and
  // pills. A new one fails here until it is reviewed and listed.
  const round: Record<string, number> = {
    "components/avatar.tsx": 2, // the avatar and its picker ring
    "components/button.tsx": 1, // roundButton
    "components/claude-state.tsx": 2, // state pill and its dot
    "components/settings-ui.tsx": 2, // Tag, UsedBy avatars
    "components/skill-chips.tsx": 1, // skill chip
    "components/switch.tsx": 2, // track and knob
    "components/wave.tsx": 1, // thinking dots
    "modules/bots/components/bot-header.tsx": 1, // the island pill
    "modules/bots/components/creature-picker.tsx": 3, // look dots, colour dots
    "modules/bots/components/job-state.tsx": 1, // state dot
    "modules/bots/components/routine-dialog.tsx": 1, // minute and skill chips
    "modules/bots/components/side-panel.tsx": 2, // Profile/Routine pills, Now dot
    "modules/bots/components/sidebar.tsx": 1, // unread dot
    "modules/bots/components/skill-dialog.tsx": 1, // routine chip
    "modules/chat/components/bubble.ts": 1, // brief badge chip
    "modules/chat/components/card.tsx": 1, // the card's state tag
    "modules/chat/components/composer.tsx": 1, // chip under the greeting
    "modules/chat/components/setup-question.tsx": 3, // check circles
    "modules/onboarding/components/first-run.tsx": 1, // step dots
    "modules/settings/components/connections.tsx": 1, // GitHub's state dot
    "modules/settings/components/page.tsx": 2, // state pill and its dot
  };
  const found = Object.fromEntries(
    files.map((f) => [f.path, count(f.text, "rounded-full")]).filter(([, n]) => n),
  );
  expect(found).toEqual(round);
});

test("look.4 every page has a favicon, the desktop app's own icon, served with 200", async ({
  page,
  browser,
}) => {
  await open(page);
  const icon = readFileSync(join(src, "..", "..", "desktop", "src-tauri", "icons", "32x32.png"));
  const bots: { id: number }[] = await (await page.request.get(api("/api/bots"))).json();
  const origin = new URL(reefUrl).origin;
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

test("look.3 every icon comes from the shared set at stroke 1.75; only creatures, logos, the crab and avatars draw their own svg", () => {
  const own = [
    "components/avatar.tsx",
    "components/crab.tsx",
    "components/creature.tsx",
    "components/icons.tsx",
    "components/logos.tsx",
  ];
  const svg = sources()
    .filter((f) => f.text.includes("<svg"))
    .map((f) => f.path)
    .sort();
  expect(svg).toEqual(own);
  const icons = readFileSync(join(src, "components", "icons.tsx"), "utf8");
  expect(icons.match(/strokeWidth="([\d.]+)"/g)).toEqual(['strokeWidth="1.75"']);
});

test("dialog.1 a click outside a dialog closes it as Escape does; a press that starts inside leaves it open", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await open(page);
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
  const bots: { name: string }[] = await (await page.request.get(api("/api/bots"))).json();
  expect(bots.map((b) => b.name)).not.toContain("Drafty");

  await page.getByRole("button", { name: "Settings" }).click();
  await expect(page.getByRole("dialog", { name: "Settings" })).toBeVisible();
  await page.mouse.click(1430, 450);
  await expect(page.getByRole("dialog", { name: "Settings" })).toHaveCount(0);
});
