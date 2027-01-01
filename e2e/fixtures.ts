import { test as base, expect, type Locator, type Page } from "@playwright/test";

export type Reef = {
  url: string;
  zone: string;
  api: (path: string) => string;
  release: () => Promise<void>;
  answering: (call: number) => Promise<void>;
  hook: (state?: string) => Promise<void>;
  restarted: () => Promise<string>;
};

export const test = base.extend<{ reef: Reef }>({
  reef: [
    // biome-ignore lint/correctness/noEmptyPattern: Playwright reads the destructuring to find the fixtures this one needs
    async ({}, use, testInfo) => {
      const control = process.env.REEF_CONTROL;
      if (!control) throw new Error("REEF_CONTROL is not set: run it with go test -tags ui");
      const post = (path: string, body: unknown) =>
        fetch(control + path, {
          method: "POST",
          headers: { "content-type": "application/json" },
          body: JSON.stringify(body),
        });
      const get = async (path: string) => {
        const res = await fetch(control + path);
        if (!res.ok) throw new Error(`GET ${path}: ${res.status} ${await res.text()}`);
      };

      const id = /^([a-z]+\.[0-9]+) /.exec(testInfo.title)?.[1];
      if (!id) throw new Error(`the title does not start with a flow id: ${testInfo.title}`);
      const start = await post("/start", { id, title: testInfo.title });
      if (!start.ok) throw new Error(`POST /start ${id}: ${start.status} ${await start.text()}`);
      const { n, url, zone } = (await start.json()) as { n: string; url: string; zone: string };

      await use({
        url,
        zone,
        api: (path) => new URL(path, url).href,
        release: () => get(`/${n}/release`),
        answering: (call) => get(`/${n}/answering?call=${call}`),
        hook: (state = "") => get(`/${n}/hook?state=${encodeURIComponent(state)}`),
        restarted: async () => (await fetch(`${control}/${n}/restarted`)).text(),
      });

      const finish = await post("/finish", {
        n,
        status: testInfo.status,
        errors: testInfo.errors.map((e) => e.message ?? ""),
      });
      if (!finish.ok)
        throw new Error(`POST /finish ${id}: ${finish.status} ${await finish.text()}`);
    },
    { auto: true, timeout: 0 },
  ],
});

export { expect };

// opened waits until a dialog has finished opening: it grows from a scale of .98, so what is measured
// before that is a hair too small. A click's own wait can end just short of it.
export const opened = (dialog: Locator) =>
  dialog.evaluate((el) => Promise.all(el.getAnimations().map((a) => a.finished)));

// pressTab goes to the next control as Tab does in the Mac app, whose window has WebKit's
// tabFocusesLinks on. Playwright's WebKit has it off: there Tab stops only at fields, and Option+Tab
// at everything.
export const pressTab = (page: Page) =>
  page.keyboard.press(
    page.context().browser()?.browserType().name() === "webkit" ? "Alt+Tab" : "Tab",
  );
