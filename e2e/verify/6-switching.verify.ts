import { expect, test, withScrollbars } from "./kit";

// Switching bots with the side panel open: the frame of the window stays put, and what fills it is
// swapped once. Scrollbars are shown, as with a mouse on a Mac; headless Chromium hides them.
test.use({ launchOptions: withScrollbars });

type Frame = {
  at: number;
  path: string;
  panel: string;
  panelName: string;
  panelRows: number;
  nav: string;
  composer: string;
  toggle: string;
  over: number;
  bars: string;
  moving: string[];
  loading: boolean;
  log: number;
  gap: number;
};
declare global {
  interface Window {
    frames: Frame[];
    recording: boolean;
  }
}

const names = [
  "Coder",
  "Inbox",
  "Planner",
  "Travel",
  "Notes",
  "A bot with a very long",
  "Catch-up",
];
for (const [width, height] of [
  [1280, 860],
  [1032, 744],
]) {
  test(`switching bots with the side panel open moves nothing, ${width} wide`, async ({
    page,
    app,
  }) => {
    await app();
    await page.setViewportSize({ width, height });
    const nav = page.getByRole("navigation", { name: "Bots" });
    await nav.getByRole("link", { name: /Catch-up/ }).click();
    await page.getByRole("button", { name: "Show side panel" }).click();
    await page.waitForTimeout(600);
    // One switch first, so the frames below hold only switches (see the test under this one).
    await nav.getByRole("link", { name: /Notes/ }).click();
    await page.waitForTimeout(350);
    await page.evaluate(() => {
      window.frames = [];
      window.recording = true;
      const box = (s: string) => {
        const r = document.querySelector(s)?.getBoundingClientRect();
        return r ? [r.left, r.top, r.width, r.height].map((n) => n.toFixed(1)).join(" ") : "none";
      };
      const bar = (s: string) => {
        const e = document.querySelector<HTMLElement>(s);
        return e ? e.offsetWidth - e.clientWidth : -1;
      };
      const step = () => {
        if (!window.recording) return;
        const aside = document.querySelector('aside[aria-label$="\'s work"]');
        const log = document.querySelector('[role="log"]');
        const d = document.documentElement;
        window.frames.push({
          at: Math.round(performance.now()),
          path: location.pathname,
          panel: box('aside[aria-label$="\'s work"]'),
          panelName: aside?.getAttribute("aria-label") ?? "",
          panelRows: aside?.querySelectorAll("button, a, section").length ?? 0,
          nav: box('nav[aria-label="Bots"]'),
          composer: box("form:has(textarea)")
            .split(" ")
            .filter((_, i) => i !== 1 && i !== 3)
            .join(" "),
          toggle: box('header button[aria-label="Hide side panel"]'),
          over: Math.max(d.scrollWidth - innerWidth, d.scrollHeight - innerHeight),
          bars: `${bar('aside[aria-label$="\'s work"]')}`,
          // The composer takes the focus on a switch, so its edge brightens: no fault.
          moving: document
            .getAnimations()
            .filter((a) => a instanceof CSSAnimation || a instanceof CSSTransition)
            .map((a) => {
              const e = (a.effect as KeyframeEffect).target as HTMLElement;
              const what = a instanceof CSSTransition ? a.transitionProperty : "animation";
              return `${e.tagName} ${what} ${e.getAttribute("aria-label") ?? ""}`;
            })
            .filter(
              (s) =>
                /^(ASIDE|SECTION|FORM|NAV|MAIN|HEADER)|transform|translate/.test(s) &&
                !/border-/.test(s),
            ),
          loading: !!document.querySelector('[aria-label^="Loading"]'),
          log: log?.childElementCount ?? -1,
          gap: log ? Math.round(log.scrollHeight - log.scrollTop - log.clientHeight) : -1,
        });
        requestAnimationFrame(step);
      };
      requestAnimationFrame(step);
    });
    for (const n of [...names, ...names]) {
      await nav.getByRole("link", { name: new RegExp(n) }).click();
      await page.waitForTimeout(350);
    }
    const frames = await page.evaluate(() => {
      window.recording = false;
      return window.frames;
    });
    const kinds = (k: keyof Frame) => [...new Set(frames.map((f) => String(f[k])))];
    expect(frames.length).toBeGreaterThan(100);
    expect.soft(kinds("panel"), "the panel's box").toHaveLength(1);
    expect.soft(kinds("nav"), "the sidebar's box").toHaveLength(1);
    expect.soft(kinds("composer"), "the composer's left edge and width").toHaveLength(1);
    expect.soft(kinds("toggle"), "the panel button's box").toHaveLength(1);
    expect.soft(kinds("over"), "what sticks out of the window").toEqual(["0"]);
    expect.soft([...new Set(frames.flatMap((f) => f.moving))], "what is animated").toEqual([]);
    // The newest message is in view from the first frame a chat is drawn in.
    expect
      .soft(frames.filter((f) => f.log > 0 && f.gap > 1).length, "frames not at the end")
      .toBe(0);
  });
}

// The words wrap anew when the chat gets narrower, so the end of the chat moves down.
for (const how of ["opening the side panel", "narrowing the window"] as const)
  test(`staysAtEnd: ${how} keeps the newest message in view`, async ({ page, app }) => {
    await app();
    await page.setViewportSize({ width: 1032, height: 744 });
    await page
      .getByRole("navigation", { name: "Bots" })
      .getByRole("link", { name: /Catch-up/ })
      .click();
    const gap = () =>
      page
        .getByRole("log")
        .evaluate((e) => Math.round(e.scrollHeight - e.scrollTop - e.clientHeight));
    await expect.poll(gap).toBeLessThanOrEqual(1);
    if (how === "opening the side panel")
      await page.getByRole("button", { name: "Show side panel" }).click();
    else await page.setViewportSize({ width: 832, height: 744 });
    await page.waitForTimeout(500);
    expect(await gap()).toBeLessThanOrEqual(1);
  });
