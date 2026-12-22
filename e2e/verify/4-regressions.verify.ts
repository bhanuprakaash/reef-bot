import type { Page } from "@playwright/test";
import { botId, expect, origin, test } from "./kit";

// Each test is one path Bombadil found, cut to the steps that matter. They fail until the bug is
// fixed. The property's name says which rule in bombadil/reef.ts broke.
const agent = async (page: Page) => {
  await page.getByRole("button", { name: "Settings" }).click();
  const d = page.getByRole("dialog", { name: "Settings" });
  await d.getByRole("button", { name: "Reef agent" }).click();
  await d.getByRole("button", { name: "More for payments-api" }).waitFor();
  return d;
};
const routine = async (page: Page, name: RegExp) => {
  await page.goto(`${origin}/bots/${await botId(page, "Catch-up")}`);
  await page.getByRole("button", { name: "Show side panel" }).click();
  await page.getByRole("complementary").getByRole("button", { name }).click();
  return page.getByRole("dialog", { name: "Edit routine" });
};

test("oneMenu: opening a second repo's menu closes the first", async ({ page, app }) => {
  await app();
  const d = await agent(page);
  await d.getByRole("button", { name: "More for reef-bot-app" }).click();
  // By keyboard: at the end of the page the first menu opens upwards, over the other repo's button.
  await d.getByRole("button", { name: "More for payments-api" }).press("Enter");
  await expect(d.getByRole("menu")).toHaveCount(1);
  await expect(d.getByRole("button", { name: "More for payments-api" })).toHaveAttribute(
    "aria-expanded",
    "true",
  );
});

test("menuClosesOutside: a click elsewhere in Settings closes a repo's menu", async ({
  page,
  app,
}) => {
  await app();
  const d = await agent(page);
  await d.getByRole("button", { name: "More for payments-api" }).click();
  await expect(d.getByRole("menu")).toHaveCount(1);
  await d.getByRole("heading", { name: "Models" }).click();
  await expect(d.getByRole("menu")).toHaveCount(0);
});

test("escapeClosesOneLayer: Escape closes a repo's menu and leaves Settings open", async ({
  page,
  app,
}) => {
  await app();
  const d = await agent(page);
  await d.getByRole("button", { name: "More for payments-api" }).click();
  await page.keyboard.press("Escape");
  await expect(page.getByRole("menu")).toHaveCount(0);
  await expect(d).toBeVisible();
});

test("menuOnScreen: a menu opened at the bottom of a small window is wholly on screen", async ({
  page,
  app,
}) => {
  await app();
  await page.setViewportSize({ width: 1032, height: 744 });
  const d = await agent(page);
  const more = d.getByRole("button", { name: "More for reef-bot-app" });
  // The row sits at the bottom edge, as scrolling with the wheel leaves it.
  await more.evaluate((e) => e.scrollIntoView({ block: "end" }));
  await more.click();
  const box = await d.getByRole("menuitem", { name: "Remove" }).boundingBox();
  const dialog = await d.boundingBox();
  if (!box || !dialog) throw new Error("no menu");
  expect(box.y + box.height).toBeLessThanOrEqual(dialog.y + dialog.height);
});

test("routineLineMatches: a routine at 18:07 does not show :00 as its minute", async ({
  page,
  app,
}) => {
  await app();
  const d = await routine(page, /Evening wrap-up/);
  await expect(d.locator("output")).toHaveText("18:07");
  await expect(
    d.getByRole("radiogroup", { name: "Minute" }).getByRole("radio", { name: ":00" }),
  ).toHaveAttribute("aria-checked", "false");
});

test("routineLineMatches: a routine every 45 min does not show 15m as its interval", async ({
  page,
  app,
}) => {
  await app();
  const d = await routine(page, /Release watch/);
  await expect(d.getByText(/^Runs every 45 min/)).toBeVisible();
  await expect(
    d.getByRole("radiogroup", { name: "Every" }).getByRole("radio", { name: "15m" }),
  ).toHaveAttribute("aria-checked", "false");
});

test("noSidewaysScroll: a long bot name with no space stays inside the window", async ({
  page,
  app,
}) => {
  await app();
  const made = await page.request.post(`${origin}/api/bots`, {
    data: {
      name: "N".repeat(200),
      persona: "",
      model: "sonnet",
      effort: "medium",
      look: "clam",
      colour: "teal",
    },
  });
  const { id } = await made.json();
  try {
    await page.goto(`${origin}/bots/${id}`);
    await page.getByRole("textbox", { name: /^Message/ }).waitFor();
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth - innerWidth),
    ).toBeLessThanOrEqual(0);
    const panel = await page.getByRole("button", { name: "Show side panel" }).boundingBox();
    const island = await page.locator("header a").first().boundingBox();
    if (!panel || !island) throw new Error("no header");
    expect(island.x + island.width).toBeLessThanOrEqual(panel.x);
  } finally {
    await page.request.delete(`${origin}/api/bots/${id}`);
  }
});
