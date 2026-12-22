import type { Locator } from "@playwright/test";
import { botId, expect, origin, test, withScrollbars } from "./kit";

// What looking at every screen showed, one case each. They fail until it is fixed.
test.use({ launchOptions: withScrollbars });
const box = async (l: Locator) => {
  const b = await l.boundingBox();
  if (!b) throw new Error("not on screen");
  return b;
};

test("settingsStill: every Settings page starts at the same left edge", async ({ page, app }) => {
  await app();
  await page.getByRole("button", { name: "Settings" }).click();
  const d = page.getByRole("dialog", { name: "Settings" });
  const left: Record<string, number> = {};
  for (const [name, heading] of [
    ["General", "You"],
    ["Reef agent", "Models"],
    ["Shared memory", "Files"],
  ]) {
    await d.getByRole("button", { name, exact: true }).click();
    left[name] = (await box(d.getByText(heading, { exact: true }))).x;
  }
  expect(new Set(Object.values(left)).size, JSON.stringify(left)).toBe(1);
});

test("neverEmptyDialog: a file that is gone says so within a second", async ({ page, app }) => {
  await app();
  await page.goto(`${origin}/bots/${await botId(page, "Catch-up")}/artifacts/missing.md`);
  await expect(page.getByRole("dialog")).toContainText(/\w/, { timeout: 1000 });
});

test("listsKeepLength: the connections are all there while they are checked", async ({
  page,
  app,
}) => {
  await app();
  let go = () => {};
  const gate = new Promise<void>((r) => {
    go = r;
  });
  await page.route("**/api/connections", async (r) => {
    await gate;
    await r.continue().catch(() => {});
  });
  await page.goto(`${origin}/bots/${await botId(page, "Catch-up")}/profile?tab=Connections`);
  const rows = page.getByRole("tabpanel").getByRole("region");
  await rows.first().waitFor();
  const before = await rows.count();
  go();
  await expect(page.getByText("Checking…")).toHaveCount(0);
  expect(before).toBe(await rows.count());
});

test("composerOneLine: an empty composer has one height, whatever the bot is called", async ({
  page,
  app,
}) => {
  await app();
  const high = [];
  for (const name of [
    "Catch-up",
    "A bot with a very long name that must not push the time or the dot out of its row",
  ]) {
    await page.goto(`${origin}/bots/${await botId(page, name)}`);
    high.push((await box(page.locator("form:has(textarea)"))).height);
  }
  expect(high[1]).toBe(high[0]);
});

test("dialogStaysPut: an error in New routine does not move the dialog", async ({ page, app }) => {
  await app();
  await page.goto(`${origin}/bots/${await botId(page, "Catch-up")}`);
  await page.getByRole("button", { name: "Show side panel" }).click();
  await page.getByRole("complementary").getByRole("button", { name: "New routine" }).click();
  const d = page.getByRole("dialog", { name: "New routine" });
  await page.waitForTimeout(400);
  const before = await box(d);
  await d.getByRole("button", { name: "Create" }).click();
  await expect(d.getByText(/^Couldn't save/)).toBeVisible();
  expect(await box(d)).toEqual(before);
});

for (const [kind, name] of [
  ["an ordinary long name", "Quarterly review of every offer and who answered.md"],
  ["a name with no space", `${"offers-".repeat(20)}.md`],
])
  test(`longArtifactName: ${kind} leaves the title, Delete and Close in the dialog`, async ({
    page,
    app,
  }) => {
    await app();
    const id = await botId(page, "Catch-up");
    await page.route(/\/artifacts\/job-hunt\.md$/, async (r) => {
      if (r.request().resourceType() === "document") return r.fallback();
      const real = await r.fetch();
      await r.fulfill({ response: real, json: { ...(await real.json()), name } });
    });
    await page.goto(`${origin}/bots/${id}/artifacts/job-hunt.md`);
    const d = page.getByRole("dialog");
    const inside = async () => {
      const box = await d.boundingBox();
      const close = await d.getByRole("button", { name: "Close" }).boundingBox();
      const del = await d
        .getByRole("button", { name: /^Delete/ })
        .last()
        .boundingBox();
      if (!box || !close || !del) throw new Error("no dialog");
      expect(del.x + del.width, "Delete ends before Close").toBeLessThanOrEqual(close.x);
      expect(
        await d.evaluate((e) => Math.max(...[e, ...e.children].map((x) => x.scrollLeft))),
        "the dialog did not scroll sideways",
      ).toBe(0);
    };
    const title = await d.getByRole("heading", { name }).first().boundingBox();
    expect(title?.width ?? 0, "room for the title").toBeGreaterThan(150);
    await inside();
    await d
      .getByRole("button", { name: /^Delete/ })
      .first()
      .click();
    await inside();
  });
