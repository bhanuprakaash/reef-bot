import type { Locator, Page, Route } from "@playwright/test";
import { expect, type Reef, test } from "./fixtures";

// The replies are scripted in backend/e2e/ui_test.go. reef.release()
// lets a held reply go on.

type Seen = {
  property: string;
  duration: number;
  pseudo: string;
  text: string;
  tag: string;
  from: string;
};
declare global {
  interface Window {
    seen: Seen[];
  }
}

// watch records, from now on, every transition or animation that starts on an element as it is
// added or opened (a dialog), with the element's text. Reading the animations in the observer
// flushes styles, so a transition from @starting-style is there to read.
async function watch(page: Page) {
  await page.evaluate(() => {
    window.seen = [];
    const note = (el: Element) => {
      for (const a of el.getAnimations({ subtree: true })) {
        const effect = a.effect as KeyframeEffect;
        window.seen.push({
          property: (a as CSSTransition).transitionProperty ?? (a as CSSAnimation).animationName,
          duration: Number(effect.getTiming().duration),
          // Null for the element itself. WebKit gives "" for its backdrop.
          pseudo: effect.pseudoElement === "" ? "::backdrop" : (effect.pseudoElement ?? ""),
          text: el.textContent ?? "",
          tag: el.tagName,
          from: String((effect.getKeyframes()[0] as { transform?: string }).transform ?? ""),
        });
      }
    };
    new MutationObserver((records) => {
      for (const r of records) {
        if (r.type === "attributes" && r.target instanceof Element) note(r.target);
        for (const n of r.addedNodes) if (n instanceof Element) note(n);
      }
    }).observe(document.body, {
      childList: true,
      subtree: true,
      attributes: true,
      attributeFilter: ["open"],
    });
  });
}

const seen = (page: Page) => page.evaluate(() => window.seen);
const moves = (s: Seen[]) => s.filter((x) => x.property === "transform");

// What a dialog just opened did: a fade and a scale from .98 over 180 ms, and its backdrop fading.
function expectOpenedFromModal(s: Seen[]) {
  const opened = s.filter((x) => x.tag === "DIALOG");
  expect(opened.map((x) => [x.property, x.duration, x.pseudo])).toEqual(
    expect.arrayContaining([
      ["opacity", 180, ""],
      ["transform", 180, ""],
      ["opacity", 180, "::backdrop"],
    ]),
  );
  expect(moves(opened).map((x) => x.from)).toContain("scale(0.98)");
}

// What an item that arrived live did: a fade and a 6 px rise over 180 ms.
function expectFadedIn(own: Seen[]) {
  expect(own.map((s) => [s.property, s.duration])).toEqual(
    expect.arrayContaining([
      ["opacity", 180],
      ["transform", 180],
    ]),
  );
  expect(moves(own).map((s) => s.from)).toContain("translateY(6px)");
}

async function open(page: Page, reef: Reef) {
  await page.goto(reef.url);
  await expect(page.getByRole("textbox", { name: "Message" })).toBeVisible();
}

async function send(page: Page, text: string) {
  await page.getByRole("textbox", { name: "Message" }).fill(text);
  await page.getByRole("button", { name: "Send" }).click();
}

const log = (page: Page) => page.getByRole("log", { name: "Messages" });
const bot = (page: Page, text: string) =>
  page.locator('[data-from="bot"]').filter({ hasText: text });
const running = (el: Element) => el.getAnimations({ subtree: true }).length;

test("motion.1 a live message fades in with a 6px rise; old messages and the composer don't animate", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await send(page, "first one");
  await expect(bot(page, "First reply.")).toBeVisible();

  // On reload, and on switching bots and back, nothing in the chat moves.
  await page.reload();
  await expect(bot(page, "First reply.")).toBeVisible();
  expect(await log(page).evaluate(running)).toBe(0);
  await expect(log(page).locator(".motion-enter")).toHaveCount(0);
  const made = await page.request.post(reef.api("/api/bots"), {
    data: {
      name: "Quill",
      persona: "",
      model: "sonnet",
      effort: "medium",
      look: "crab",
      colour: "sky",
    },
  });
  expect(made.status()).toBe(201);
  const nav = page.getByRole("navigation", { name: "Bots" });
  await nav.getByRole("link").filter({ hasText: "Quill" }).click();
  await expect(page.getByRole("textbox", { name: "Message" })).toHaveAttribute(
    "placeholder",
    "Message Quill",
  );
  await nav.getByRole("link").filter({ hasText: "Reef" }).click();
  await expect(bot(page, "First reply.")).toBeVisible();
  expect(await log(page).evaluate(running)).toBe(0);

  // A message sent now, and the reply that arrives, each fade in and rise over 180 ms.
  await watch(page);
  await send(page, "second one");
  await expect(bot(page, "Second reply.")).toBeVisible();
  const arrived = await seen(page);
  for (const text of ["second one", "Second reply."]) {
    expectFadedIn(arrived.filter((s) => s.text.includes(text)));
  }
  expect(arrived.filter((s) => s.text.includes("First reply."))).toEqual([]);

  // A card that arrives live fades in and rises the same way.
  await send(page, "tell eng we ship today");
  const card = page.locator("[data-card]").filter({ hasText: "Shipping 4.2 today" });
  await expect(card.getByRole("button", { name: "Discard" })).toBeVisible();
  expectFadedIn((await seen(page)).filter((s) => s.text.includes("Shipping 4.2 today")));
  await expect(bot(page, "Card's up.")).toBeVisible();

  // So does a brief that a routine's run leaves.
  const bots: { id: number; name: string }[] = await (
    await page.request.get(reef.api("/api/bots"))
  ).json();
  const reefBot = bots.filter((b) => b.name === "Reef")[0].id;
  const routine = await page.request.post(reef.api(`/api/bots/${reefBot}/timers`), {
    data: {
      name: "Morning brief",
      schedule: "weekdays 08:30",
      prompt: "Read #eng since the last brief.",
      paused: false,
    },
  });
  expect(routine.status()).toBe(201);
  const run = await page.request.post(
    reef.api(`/api/bots/${reefBot}/timers/${(await routine.json()).id}/run`),
  );
  expect(run.status()).toBe(202);
  await reef.release();
  const brief = "Sam is waiting on the on-call swap.";
  await expect(bot(page, brief)).toBeVisible();
  expectFadedIn((await seen(page)).filter((s) => s.text.includes(brief)));

  // The composer grows as lines are typed, with no transition on its height.
  const box = page.getByRole("textbox", { name: "Message" });
  await box.fill("one\ntwo\nthree\nfour");
  expect(
    await box.evaluate((el) => {
      const s = getComputedStyle(el);
      return [s.transitionProperty, s.transitionDuration];
    }),
  ).not.toEqual(expect.arrayContaining([expect.stringMatching(/height/)]));
  expect(await box.evaluate((el) => getComputedStyle(el).transitionDuration)).toMatch(
    /^0s(, 0s)*$/,
  );
  expect(await box.evaluate(running)).toBe(0);
});

test("motion.2 dialogs open from the shared modal with a fade and a scale from .98; the side panel slides in and closes at once", async ({
  page,
  reef,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await open(page, reef);
  await watch(page);

  await page.getByRole("button", { name: "Settings" }).click();
  const settings = page.getByRole("dialog", { name: "Settings" });
  await expect(settings).toBeVisible();
  const opened = (await seen(page)).filter((s) => s.tag === "DIALOG");
  expect(opened.map((s) => [s.property, s.duration, s.pseudo])).toEqual(
    expect.arrayContaining([
      ["opacity", 180, ""],
      ["transform", 180, ""],
      ["opacity", 180, "::backdrop"],
    ]),
  );
  expect(moves(opened).map((s) => s.from)).toContain("scale(0.98)");
  await page.keyboard.press("Escape");
  await expect(settings).toBeHidden();

  for (const [button, name] of [
    ["New bot", "New bot"],
    ["+ New routine", "New routine"],
  ]) {
    if (button === "+ New routine")
      await page.getByRole("button", { name: "Show side panel" }).click();
    await page.evaluate(() => {
      window.seen = [];
    });
    await page.getByRole("button", { name: button, exact: true }).first().click();
    const dialog = page.getByRole("dialog", { name });
    await expect(dialog).toBeVisible();
    await expect(dialog).toHaveClass(/\bmodal\b/);
    const scaled = (await seen(page)).filter(
      (s) => s.tag === "DIALOG" && s.property === "transform",
    );
    expect(scaled.map((s) => s.duration)).toContain(180);
    expect(scaled.map((s) => s.from)).toContain("scale(0.98)");
    await page.keyboard.press("Escape");
    await expect(dialog).toBeHidden();
  }

  // A memory file opens from Settings in the same modal.
  await page.getByRole("button", { name: "Settings" }).click();
  await expect(settings).toBeVisible();
  await settings
    .getByRole("navigation", { name: "Settings sections" })
    .getByRole("button", { name: "Shared memory" })
    .click();
  await page.evaluate(() => {
    window.seen = [];
  });
  await settings.getByRole("button", { name: "Edit me.md" }).click();
  const file = page.getByRole("dialog", { name: "me.md" });
  await expect(file).toBeVisible();
  await expect(file).toHaveClass(/\bmodal\b/);
  expectOpenedFromModal(await seen(page));
  await page.keyboard.press("Escape");
  await expect(file).toBeHidden();
  await page.keyboard.press("Escape");
  await expect(settings).toBeHidden();

  // The panel is open from the loop above: close it, and it is gone at once, with no fade out.
  const panel = page.getByRole("complementary", { name: "Reef's work" });
  await page.getByRole("button", { name: "Hide side panel" }).click();
  expect(await panel.count()).toBe(0);
  await page.evaluate(() => {
    window.seen = [];
  });
  // Every frame of the slide, the page is no larger than the window, so no scrollbar flashes.
  const over = page.evaluate(async () => {
    const el = document.documentElement;
    let most = 0;
    for (const end = performance.now() + 600; performance.now() < end; ) {
      await new Promise(requestAnimationFrame);
      most = Math.max(most, el.scrollWidth - innerWidth, el.scrollHeight - innerHeight);
    }
    return most;
  });
  await page.getByRole("button", { name: "Show side panel" }).click();
  await expect(panel).toBeVisible();
  expect(await over).toBe(0);
  const slid = (await seen(page)).filter((s) => s.tag === "ASIDE");
  expect(slid.map((s) => [s.property, s.duration])).toEqual(
    expect.arrayContaining([
      ["opacity", 180],
      ["transform", 180],
    ]),
  );
  expect(moves(slid).map((s) => s.from)).toContain("translate(12px)");
  await page.request.post(reef.api("/api/bots"), { data: { name: "Quill", look: "octopus" } });
  await page.evaluate(() => {
    window.seen = [];
  });
  const bots = page.getByRole("navigation", { name: "Bots" }).getByRole("link");
  await bots.filter({ hasText: /^Quill/ }).click();
  await expect(page.getByRole("complementary", { name: "Quill's work" })).toBeVisible();
  expect(moves(await seen(page)).filter((s) => s.tag === "ASIDE")).toEqual([]);
  await bots.filter({ hasText: /^Reef/ }).click();
  await expect(panel).toBeVisible();
  await page.getByRole("button", { name: "Hide side panel" }).click();
  expect(await panel.count()).toBe(0);

  // A skill opens from the bot's profile in the same modal.
  await page.getByRole("link", { name: "Open Reef's profile" }).click();
  await page.getByRole("tab", { name: "Skills" }).click();
  await page.evaluate(() => {
    window.seen = [];
  });
  await page.getByRole("tabpanel").getByRole("button", { name: "New skill" }).first().click();
  const skill = page.getByRole("dialog", { name: "New skill" });
  await expect(skill).toBeVisible();
  await expect(skill).toHaveClass(/\bmodal\b/);
  expectOpenedFromModal(await seen(page));
});

test("motion.3 the thinking dots bounce 150 ms apart, the Now card's ring turns, and the sidebar's creatures stay still", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await page.getByRole("button", { name: "Show side panel" }).click();
  const ring = page
    .getByRole("complementary", { name: "Reef's work" })
    .getByRole("region", { name: "Now" })
    .locator("svg")
    .first();
  await expect(ring).toBeVisible();
  expect(
    await ring.evaluate((el) => {
      const s = getComputedStyle(el);
      return [s.animationName, s.animationDuration, s.animationIterationCount];
    }),
  ).toEqual(["spin", "1s", "infinite"]);
  await page.screenshot({ path: "test-results/motion-now.png" });

  await send(page, "anything new?");
  const dots = page.getByRole("status").locator("i");
  await expect(dots).toHaveCount(3);
  expect(
    await dots.evaluateAll((els) =>
      els.map((el) => {
        const s = getComputedStyle(el);
        return [s.animationName, s.animationDelay];
      }),
    ),
  ).toEqual([
    ["wave", "0s"],
    ["wave", "0.15s"],
    ["wave", "0.3s"],
  ]);
  // The bounce moves the dot up 3px; it never scales.
  const frames = await dots
    .first()
    .evaluate((el) =>
      el.getAnimations().flatMap((a) => (a.effect as KeyframeEffect).getKeyframes()),
    );
  expect(frames.map((f) => f.transform)).toContain("translateY(-3px)");
  expect(frames.some((f) => String(f.transform).includes("scale"))).toBe(false);

  const nav = page.getByRole("navigation", { name: "Bots" });
  const still = await nav
    .locator("svg")
    .evaluateAll((els) => els.map((el) => el.getAnimations({ subtree: true }).length));
  expect(still.length).toBeGreaterThan(0);
  expect(still.every((n) => n === 0)).toBe(true);

  // The crab in a job card keeps still too.
  const crab = page.locator("[data-card]").getByRole("img", { name: "The Reef agent's crab" });
  await expect(crab).toBeVisible();
  expect(await crab.evaluate((el) => el.getAnimations({ subtree: true }).length)).toBe(0);
  await reef.release();
  await expect(bot(page, "Nothing new.")).toBeVisible();

  // Usage lists the bots with their creatures, and they keep still too.
  await page.getByRole("button", { name: "Settings" }).click();
  const dialog = page.getByRole("dialog", { name: "Settings" });
  await dialog
    .getByRole("navigation", { name: "Settings sections" })
    .getByRole("button", { name: "Usage" })
    .click();
  const creatures = dialog.getByRole("list", { name: "Cost per bot" }).locator("svg");
  await expect(creatures.first()).toBeVisible();
  const kept = await creatures.evaluateAll((els) =>
    els.map((el) => el.getAnimations({ subtree: true }).length),
  );
  expect(kept.every((n) => n === 0)).toBe(true);
});

test("motion.4 with reduced motion nothing moves, and everything still works", async ({
  page,
  reef,
}) => {
  await page.emulateMedia({ reducedMotion: "reduce" });
  await open(page, reef);
  await watch(page);

  await page.getByRole("button", { name: "Settings" }).click();
  await expect(page.getByRole("dialog", { name: "Settings" })).toBeVisible();
  await page.keyboard.press("Escape");
  await page.getByRole("button", { name: "Show side panel" }).click();
  await expect(page.getByRole("complementary", { name: "Reef's work" })).toBeVisible();
  await page
    .getByRole("link", { name: /profile/ })
    .first()
    .hover();
  const arrow = page.locator("[data-arrow]");
  await expect(arrow).toHaveCSS("opacity", "1");
  expect(await arrow.evaluate((el) => getComputedStyle(el).transitionDuration)).toBe("0s");

  await send(page, "still there?");
  await expect(page.getByRole("status").locator("i")).toHaveCount(3);
  expect(
    await page
      .getByRole("status")
      .locator("i")
      .evaluateAll((els) => els.map((el) => getComputedStyle(el).animationName)),
  ).toEqual(["none", "none", "none"]);
  await reef.release();
  await expect(bot(page, "Still here.")).toBeVisible();

  expect(moves(await seen(page))).toEqual([]);
  expect(await page.locator("body").evaluate(running)).toBe(0);
});

test("motion.6 a card that ends live fades into its outcome line, with no movement", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await watch(page);
  await send(page, "tell eng we ship today");
  const card = page.locator("[data-card]").filter({ hasText: "Shipping 4.2 today" });
  await expect(card.getByRole("button", { name: "Discard" })).toBeVisible();

  await page.evaluate(() => {
    window.seen = [];
  });
  await card.first().getByRole("button", { name: "Discard" }).click();
  const line = page.locator("[data-card]").filter({ hasText: "Discarded" });
  await expect(line).toBeVisible();
  const seenLine = (await seen(page)).filter((s) => s.text.includes("Discarded"));
  expect(seenLine.map((s) => [s.property, s.duration])).toEqual([["opacity", 180]]);

  await send(page, "remember I like oat milk");
  const memory = page.locator("[data-card]").filter({ hasText: "Likes oat milk" });
  await expect(memory.getByRole("button", { name: "Approve" })).toBeVisible();
  await memory.getByRole("button", { name: "Approve" }).click();
  const saved = page.locator("[data-card]").filter({ hasText: "Remembered" });
  await expect(saved).toBeVisible();
  const seenSaved = (await seen(page)).filter((s) => s.text.includes("Remembered"));
  expect(seenSaved.map((s) => [s.property, s.duration])).toEqual([["opacity", 180]]);

  // After a reload the line is there at once, with nothing fading.
  await page.reload();
  await expect(line).toBeVisible();
  expect(await line.evaluate(running)).toBe(0);
  await expect(saved).toBeVisible();
  expect(await saved.evaluate(running)).toBe(0);
});

test("motion.6 an error under a card, a Not done line and a May have been sent line appear with no movement", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await send(page, "tell eng we ship today");
  const card = page.locator("[data-card]").filter({ hasText: "Shipping 4.2 today" });
  await expect(card.getByRole("button", { name: "Send" })).toBeVisible();

  // A click the server fails leaves the card as it is, with the error under it.
  const failing = (route: Route) =>
    route.request().method() === "POST"
      ? route.fulfill({ status: 500, json: { error: "database is locked" } })
      : route.continue();
  await page.route("**/api/bots/*/cards/*", failing);
  await watch(page);
  await card.getByRole("button", { name: "Send" }).click();
  await expect(page.getByRole("alert").filter({ hasText: "Couldn't send" })).toBeVisible();
  expect((await seen(page)).filter((s) => s.text.includes("Couldn't send"))).toEqual([]);
  await page.unroute("**/api/bots/*/cards/*", failing);

  // The click's run, scripted to save a memory line, sends nothing, so the card ends red.
  await card.getByRole("button", { name: "Send" }).click();
  const failed = page.locator("[data-card]").filter({ hasText: "Not done" });
  await expect(failed).toBeVisible();
  const seenFailed = (await seen(page)).filter((s) => s.text.includes("Not done"));
  expect(seenFailed.map((s) => [s.property, s.duration])).toEqual([["opacity", 180]]);

  // A send reefd stopped on ends its card the same way.
  await reef.hook();
  const waiting = page.locator("[data-card]").filter({ hasText: "Ping Dana about the invoice" });
  await expect(waiting.getByRole("button", { name: "Send" })).toBeVisible();
  await reef.hook("unsure");
  await expect(page.locator("[data-card]").filter({ hasText: "May have been sent" })).toBeVisible();
  const seenUnsure = (await seen(page)).filter((s) => s.text.includes("May have been sent"));
  expect(seenUnsure.map((s) => [s.property, s.duration])).toEqual([["opacity", 180]]);
});

test("motion.7 pressing the island or a composer button scales it to .97 over 90 ms; a disabled one doesn't move, and with reduced motion nothing scales", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const island = page.getByRole("link", { name: "Open Reef's profile" });
  const send = page.getByRole("button", { name: "Send" });
  const pressed = "matrix(0.97, 0, 0, 0.97, 0, 0)";

  // hold presses the button's centre; the function it returns lets go off the button, so nothing is clicked.
  const hold = async (button: Locator) => {
    const box = await button.boundingBox();
    if (!box) throw new Error("the button has no box");
    await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2);
    await page.mouse.down();
    return async () => {
      await page.mouse.move(0, 0);
      await page.mouse.up();
    };
  };
  const pressTime = (button: Locator) =>
    button.evaluate((el) => {
      const s = getComputedStyle(el);
      return s.transitionDuration.split(", ")[
        s.transitionProperty.split(", ").indexOf("transform")
      ];
    });
  const moving = (button: Locator) =>
    button.evaluate((el) => [
      getComputedStyle(el).transform,
      el.getAnimations().filter((a) => (a as CSSTransition).transitionProperty === "transform")
        .length,
    ]);

  const letGoOfIsland = await hold(island);
  await expect(island).toHaveCSS("transform", pressed);
  expect(await pressTime(island)).toBe("0.09s");
  await letGoOfIsland();
  await expect(island).toHaveCSS("transform", "none");

  await expect(send).toBeDisabled();
  const letGoOfDisabled = await hold(send);
  expect(await moving(send)).toEqual(["none", 0]);
  await letGoOfDisabled();

  await page.getByRole("textbox", { name: "Message" }).fill("hello");
  await expect(send).toBeEnabled();
  const letGoOfSend = await hold(send);
  await expect(send).toHaveCSS("transform", pressed);
  expect(await pressTime(send)).toBe("0.09s");
  await letGoOfSend();
  await expect(send).toHaveCSS("transform", "none");

  await page.emulateMedia({ reducedMotion: "reduce" });
  for (const button of [island, send]) {
    const letGo = await hold(button);
    expect(await moving(button)).toEqual(["none", 0]);
    await letGo();
  }
});

test("motion.8 scrolling past the end of a pane or a dialog never moves the page", async ({
  page,
  reef,
}) => {
  await page.setViewportSize({ width: 1280, height: 700 });
  await page.goto(reef.url);
  await page.getByRole("button", { name: "Show side panel" }).click();
  // The Mac's bounce shows only in its own WebKit; this is the style that stops it there.
  for (const name of ["html", "body"])
    await expect(page.locator(name)).toHaveCSS("overscroll-behavior", "none");
  const still = async (el: Locator) => {
    await el.hover({ position: { x: 5, y: 60 } });
    for (const by of [-600, 2000, 2000]) await page.mouse.wheel(0, by);
    for (const by of [-600, 2000]) await page.mouse.wheel(by, 0);
    const at = () => {
      const { scrollWidth, scrollHeight } = document.documentElement;
      return [scrollX, scrollY, scrollWidth - innerWidth, scrollHeight - innerHeight];
    };
    expect(await page.evaluate(at)).toEqual([0, 0, 0, 0]);
  };
  await still(page.getByRole("navigation", { name: "Bots" }));
  await still(page.getByRole("log", { name: "Messages" }));
  await still(page.getByRole("complementary"));
  await page.getByRole("button", { name: "Settings" }).click();
  await still(page.getByRole("dialog", { name: "Settings" }));
  await page.keyboard.press("Escape");
  await page.getByRole("link", { name: "Open Reef's profile" }).click();
  for (const tab of ["General", "Connections", "Memory", "Skills", "Artifacts"]) {
    await page.getByRole("tab", { name: tab }).click();
    await still(page.getByRole("main"));
  }
  // The smallest window the desktop app allows.
  await page.setViewportSize({ width: 700, height: 500 });
  await still(page.getByRole("main"));
});

test("motion.9 the creature on the profile and in the side panel moves, and its eyes follow the pointer; with reduced motion it keeps still", async ({
  page,
  reef,
}) => {
  await page.setViewportSize({ width: 1280, height: 800 });
  await page.goto(reef.url);
  await page.getByRole("button", { name: "Show side panel" }).click();
  const panel = page.getByRole("complementary").getByRole("img", { name: "Jellyfish, idle" });
  const profile = page.getByRole("main").getByRole("img", { name: "Jellyfish, idle" });
  // The eyes are the last path; its first number is how far right the left one sits.
  const eyes = (creature: Locator) =>
    creature
      .locator("path")
      .last()
      .evaluate((el) => Number(el.getAttribute("d")?.match(/-?[\d.]+/)?.[0]));
  const body = (creature: Locator) => creature.locator("path").nth(1).getAttribute("d");
  const follows = async (creature: Locator) => {
    const box = await creature.boundingBox();
    if (!box) throw new Error("no creature");
    const before = await body(creature);
    await expect.poll(() => body(creature)).not.toBe(before);
    const looking = async (x: number) => {
      await page.mouse.move(x, box.y + 20);
      await page.waitForTimeout(700);
      return eyes(creature);
    };
    const left = await looking(Math.max(1, box.x - 250));
    const right = await looking(Math.min(1279, box.x + 250));
    expect(right - left).toBeGreaterThan(4);
  };
  await follows(panel);
  await page.getByRole("link", { name: "Open Reef's profile" }).click();
  await expect(page.getByRole("tab", { name: "General" })).toBeVisible();
  await follows(profile);

  await page.emulateMedia({ reducedMotion: "reduce" });
  await page.reload();
  await expect(profile).toBeVisible();
  const still = await body(profile);
  await page.mouse.move(900, 600);
  await page.waitForTimeout(400);
  expect(await body(profile)).toBe(still);
});
