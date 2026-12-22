import { appendFileSync, mkdirSync } from "node:fs";
import { test as base, expect, type Locator, type Page } from "@playwright/test";

export const origin =
  process.env.VERIFY_ORIGIN ?? `http://127.0.0.1:${process.env.VERIFY_PORT ?? 7801}`;
export const out = process.env.VERIFY_OUT ?? "verify-out";
mkdirSync(`${out}/shots`, { recursive: true });

// The "Tokens and states" board, as the browser reports the colours, with the edges the owner asked
// for on 2026-12-22 (softer than the board's).
export const c = {
  s0: "rgb(0, 0, 0)",
  s1: "rgb(13, 13, 13)",
  s2: "rgb(22, 22, 22)",
  s3: "rgb(33, 33, 33)",
  s4: "rgb(44, 44, 44)",
  s5: "rgb(54, 54, 54)",
  line1: "rgb(31, 31, 31)",
  line2: "rgb(42, 42, 42)",
  line3: "rgb(46, 46, 46)",
  ink1: "rgb(237, 237, 237)",
  ink2: "rgb(163, 163, 168)",
  ink3: "rgb(139, 139, 145)",
  off: "rgb(107, 107, 112)",
  onLight: "rgb(22, 22, 22)",
  running: "rgb(79, 179, 232)",
  needsYou: "rgb(245, 199, 106)",
  done: "rgb(126, 224, 164)",
  failed: "rgb(241, 154, 157)",
  white: "rgb(255, 255, 255)",
  pressedPrimary: "rgb(212, 212, 212)",
  clear: "rgba(0, 0, 0, 0)",
  onDelete: "rgb(42, 18, 19)",
};

// The typefaces the owner picked on 2026-12-22.
export const sans = "Geist Variable";
export const mono = "Geist Mono Variable";

export type Row = {
  id: string;
  screen: string;
  state: string;
  requirement: string;
  board: string;
  expected: string;
  actual: string;
  status: "pass" | "fail" | "error";
  error?: string;
};

// check records one row of the matrix, then fails softly, so every row runs and every row is kept.
export async function check(
  id: string,
  screen: string,
  state: string,
  requirement: string,
  board: string,
  expected: unknown,
  actual: () => Promise<unknown>,
) {
  let got: unknown;
  let error: string | undefined;
  try {
    got = await actual();
  } catch (e) {
    error = String((e as Error).message).split("\n")[0];
  }
  const same = error === undefined && JSON.stringify(got) === JSON.stringify(expected);
  const row: Row = {
    id,
    screen,
    state,
    requirement,
    board,
    expected: JSON.stringify(expected),
    actual: error === undefined ? (JSON.stringify(got) ?? "undefined") : "",
    status: error ? "error" : same ? "pass" : "fail",
    error,
  };
  appendFileSync(`${out}/rows.jsonl`, `${JSON.stringify(row)}\n`);
  if (error) expect.soft(error, `${id} ${requirement}`).toBeUndefined();
  else expect.soft(got, `${id} ${requirement}`).toEqual(expected);
}

// css reads computed properties; rgba() from color-mix is rounded to two places.
export const css = (l: Locator, ...props: string[]) =>
  l.first().evaluate(
    (el, names) => {
      const s = getComputedStyle(el);
      return names.map((n) => s.getPropertyValue(n));
    },
    props,
    { timeout: 5000 },
  );
export const one = async (l: Locator, prop: string) => (await css(l, prop))[0];
export const size = async (l: Locator) => {
  const b = await l.first().boundingBox({ timeout: 5000 });
  if (!b) throw new Error("not on screen");
  return [Math.round(b.width), Math.round(b.height)];
};
export const settle = (page: Page) => page.waitForTimeout(260);
export async function hover(page: Page, l: Locator, prop: string) {
  await l.first().hover({ timeout: 5000 });
  await settle(page);
  return one(l, prop);
}
// pressed holds the mouse down on it, reads, then lets go outside, so nothing is clicked.
export async function pressed(page: Page, l: Locator, prop: string) {
  await l.first().hover({ timeout: 5000 });
  await page.mouse.down();
  await settle(page);
  const v = await one(l, prop);
  await page.mouse.move(2, 2);
  await page.mouse.up();
  await settle(page);
  return v;
}
// ring is the outline a keyboard focus draws.
export async function ring(page: Page, l: Locator) {
  await page.keyboard.press("Shift");
  await l.first().focus({ timeout: 5000 });
  await page.keyboard.press("Tab");
  await page.keyboard.press("Shift+Tab");
  await settle(page);
  return css(l, "outline-width", "outline-style", "outline-color");
}

// Playwright hides scrollbars unless it is told not to.
export const withScrollbars = {
  executablePath: process.env.CHROME,
  ignoreDefaultArgs: ["--hide-scrollbars"],
};

export type Seen = { console: string[]; page: string[]; http: string[] };
export const test = base.extend<{ seen: Seen; app: (path?: string) => Promise<void> }>({
  seen: [
    async ({ page }, use, info) => {
      const seen: Seen = { console: [], page: [], http: [] };
      page.on("console", (m) => {
        if (m.type() === "error" || m.type() === "warning")
          seen.console.push(`${m.type()}: ${m.text()}`);
      });
      page.on("pageerror", (e) => seen.page.push(e.stack ?? e.message));
      page.on("response", (r) => {
        if (r.status() >= 400)
          seen.http.push(`${r.status()} ${r.request().method()} ${r.url().replace(origin, "")}`);
      });
      await use(seen);
      appendFileSync(`${out}/errors.jsonl`, `${JSON.stringify({ test: info.title, ...seen })}\n`);
    },
    { auto: true },
  ],
  app: async ({ page }, use) => {
    await page.setViewportSize({ width: 1280, height: 860 });
    await use(async (path = "/") => {
      await page.goto(`${origin}/?token=reef-verify`);
      if (path !== "/") await page.goto(origin + path);
      await page.evaluate(() => document.fonts.ready);
    });
  },
});
export const botId = async (page: Page, name: string): Promise<number> => {
  const bots: { id: number; name: string }[] = await (
    await page.request.get(`${origin}/api/bots`)
  ).json();
  const b = bots.find((x) => x.name === name);
  if (!b) throw new Error(`no bot ${name}`);
  return b.id;
};
// hold keeps requests to a path waiting until the function it returns is called.
export async function hold(page: Page, glob: string) {
  let go = () => {};
  const gate = new Promise<void>((r) => {
    go = r;
  });
  await page.route(glob, async (route) => {
    await gate;
    await route.continue().catch(() => {});
  });
  return go;
}
// cut keeps requests waiting, then drops them, so the server never sees them.
export async function cut(page: Page, glob: string) {
  let go = () => {};
  const gate = new Promise<void>((r) => {
    go = r;
  });
  await page.route(glob, async (route) => {
    await gate;
    await route.abort().catch(() => {});
  });
  return go;
}
export { expect };
