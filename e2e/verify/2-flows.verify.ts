import { botId, c, check, hold, one, origin, out, settle, test } from "./kit";

const F = "Critical flow";
type P = import("@playwright/test").Page;
const shot = (page: P, name: string) => page.screenshot({ path: `${out}/shots/${name}.png` });
const chat = async (page: P, name: string) => {
  await page.goto(`${origin}/bots/${await botId(page, name)}`);
  await page.getByRole("textbox", { name: /^Message/ }).waitFor();
};

test("flows: chat", async ({ page, app, seen }) => {
  await app();
  await chat(page, "Coder");
  const log = page.getByRole("log"),
    box = page.getByRole("textbox", { name: /^Message/ });
  await check(
    "FL-01",
    "Chat",
    "send",
    "Enter sends: the bubble shows once, the box empties, the bot answers",
    F,
    [1, "", true],
    async () => {
      await box.fill("Ping one");
      await page.keyboard.press("Enter");
      await log.getByText("Ping one", { exact: true }).waitFor();
      const v = await box.inputValue();
      await log
        .getByText(/^Reply \d+\.$/)
        .last()
        .waitFor({ timeout: 40000 });
      return [await log.getByText("Ping one", { exact: true }).count(), v, true];
    },
  );
  await check(
    "FL-02",
    "Chat",
    "keyboard",
    "Shift+Enter makes a new line and sends nothing",
    F,
    ["a\nb", 0],
    async () => {
      await box.fill("a");
      await page.keyboard.press("Shift+Enter");
      await page.keyboard.type("b");
      const v = await box.inputValue();
      return [v, await log.getByText("a\nb").count()];
    },
  );
  await check(
    "FL-03",
    "Chat",
    "draft",
    "A draft survives switching bots and a reload",
    F,
    ["kept words", "kept words"],
    async () => {
      await box.fill("kept words");
      await page.getByRole("navigation").getByRole("link").filter({ hasText: "Inbox" }).click();
      await page.getByRole("link", { name: "Open Inbox's profile" }).waitFor();
      await page.getByRole("navigation").getByRole("link").filter({ hasText: "Coder" }).click();
      await page.getByRole("link", { name: "Open Coder's profile" }).waitFor();
      const a = await box.inputValue();
      await page.reload();
      await box.waitFor();
      return [a, await box.inputValue()];
    },
  );
  await box.fill("");
  await check(
    "FL-04",
    "Chat",
    "double submit",
    "Two fast Enters send one message",
    F,
    1,
    async () => {
      await box.fill("Only once");
      await Promise.all([page.keyboard.press("Enter"), page.keyboard.press("Enter")]);
      await page.waitForTimeout(1500);
      return log.getByText("Only once", { exact: true }).count();
    },
  );
  await check(
    "CH-17",
    "Chat",
    "a run that makes a card",
    "The bot's words come first, then the card they are about",
    "Chat with side panel",
    ["words", "card"],
    async () => {
      // The scripted model's 4th kind of answer proposes a me.md change, then says "Card's up.".
      for (let i = 0; i < 6 && (await log.getByText("Card's up.").count()) === 0; i++) {
        const n = await log.locator('[data-from="bot"]').count();
        await box.fill(`Go ${i}`);
        await page.keyboard.press("Enter");
        await page.waitForFunction(
          (k) =>
            document.querySelectorAll("[role=log] [data-from=bot]").length > k &&
            !document.querySelector("form button[aria-label=Stop]"),
          n,
          { timeout: 40000 },
        );
      }
      await page.waitForTimeout(800);
      await shot(page, "card-order");
      const words = await log.getByText("Card's up.").boundingBox();
      const card = await log.locator("article[data-card]").last().boundingBox();
      return (words?.y ?? 0) < (card?.y ?? 0) ? ["words", "card"] : ["card", "words"];
    },
  );
  await check(
    "FL-05",
    "Chat",
    "boundary",
    "HTML in a message shows as text and runs nothing",
    F,
    [1, 0],
    async () => {
      await box.fill('<img src=x onerror="window.pwned=1">');
      await page.keyboard.press("Enter");
      await log.getByText("<img src=x").waitFor();
      return [
        await log.getByText("<img src=x").count(),
        await page.evaluate(() => (window as unknown as { pwned?: number }).pwned ?? 0),
      ];
    },
  );
  await check(
    "FL-06",
    "Chat",
    "scrolled up",
    "Scrolling up shows 'Go to the newest message', which returns to the bottom",
    F,
    [1, 0],
    async () => {
      await chat(page, "Catch-up");
      await log.getByText("Tell Sam").waitFor();
      await log.evaluate((e) => {
        e.scrollTop = 200;
      });
      const b = page.getByRole("button", { name: "Go to the newest message" });
      await b.waitFor();
      const n = await b.count();
      await b.click();
      await settle(page);
      return [n, await b.count()];
    },
  );
  await check(
    "FL-07",
    "Chat",
    "history",
    "Scrolling to the top loads older messages and keeps the place",
    F,
    true,
    async () => {
      const first = log.getByText("Question 001", { exact: true });
      for (let i = 0; i < 12 && (await first.count()) === 0; i++) {
        await log.evaluate((e) => {
          e.scrollTop = 0;
        });
        await page.waitForTimeout(500);
      }
      return (await first.count()) === 1;
    },
  );
  await check(
    "FL-08",
    "Chat",
    "errors",
    "No uncaught error, console error or 4xx/5xx in the chat flows",
    F,
    [[], [], []],
    async () => [seen.page, seen.console, seen.http],
  );
});

test("flows: cards", async ({ page, app, seen }) => {
  await app();
  await chat(page, "Catch-up");
  const log = page.getByRole("log");
  await log.getByText("Tell Sam").waitFor();
  const card = (t: string) => log.locator("article[data-card]").filter({ hasText: t });
  await check(
    "FL-09",
    "Card: me.md",
    "approve",
    "Approve ends as 'Saved to me.md' and me.md has the line",
    F,
    true,
    async () => {
      await card("me.md").getByRole("button", { name: "Approve" }).click();
      await card("me.md").waitFor({ state: "detached", timeout: 15000 });
      const t = await (await page.request.get(`${origin}/api/shared-memory/me.md`)).json();
      return t.text.includes("Takes Thursday on-call every other week.");
    },
  );
  await check(
    "FL-10",
    "Card: send",
    "discard",
    "Discard ends as 'Discarded' and leaves no buttons",
    F,
    0,
    async () => {
      await card("Slack message").getByRole("button", { name: "Discard" }).click();
      await card("Slack message").waitFor({ state: "detached", timeout: 15000 });
      return card("Slack message").count();
    },
  );
  await check(
    "FL-11",
    "Sidebar",
    "needs you",
    "The amber dot goes once every card of the bot is answered",
    F,
    [1, 0],
    async () => {
      const r = page.getByRole("navigation").getByRole("link").filter({ hasText: "Inbox" });
      const dot = r.getByRole("img", { name: "Needs you" });
      const a = await dot.count();
      await r.click();
      await page.getByRole("link", { name: "Open Inbox's profile" }).waitFor();
      await log.getByText("On it.").waitFor();
      await log.locator("article[data-card]").getByRole("button", { name: "Discard" }).click();
      await dot.waitFor({ state: "detached", timeout: 15000 });
      return [a, await dot.count()];
    },
  );
  await check(
    "FL-12",
    "Cards",
    "errors",
    "No uncaught error, console error or 4xx/5xx in the card flows",
    F,
    [[], [], []],
    async () => [seen.page, seen.console, seen.http],
  );
});

test("flows: bots and profile", async ({ page, app, seen }) => {
  await app();
  await chat(page, "Coder");
  const nav = page.getByRole("navigation", { name: "Bots" });
  await check(
    "FL-13",
    "New bot",
    "create",
    "Create opens the new bot's chat and lists it once",
    F,
    [1, true],
    async () => {
      await nav.getByRole("button", { name: "New bot" }).click();
      const d = page.getByRole("dialog", { name: "New bot" });
      await d.getByRole("textbox", { name: "Name" }).fill("Zed");
      await d.getByRole("button", { name: "Create" }).click();
      await d.waitFor({ state: "detached", timeout: 15000 });
      return [
        await nav.getByRole("link").filter({ hasText: "Zed" }).count(),
        await page.getByRole("link", { name: "Open Zed's profile" }).isVisible(),
      ];
    },
  );
  await check(
    "FL-14",
    "New bot",
    "boundary",
    "A name of only spaces says what is wrong with the name",
    F,
    true,
    async () => {
      await nav.getByRole("button", { name: "New bot" }).click();
      const d = page.getByRole("dialog", { name: "New bot" });
      await d.getByRole("textbox", { name: "Name" }).fill("   ");
      await d.getByRole("button", { name: "Create" }).click();
      const a = d.getByRole("alert");
      await a.waitFor({ timeout: 6000 });
      await shot(page, "new-bot-blank");
      return /name/i.test((await a.textContent()) ?? "");
    },
  );
  await page.keyboard.press("Escape");
  await check(
    "FL-15",
    "Sidebar menu",
    "pin",
    "Pin puts the bot first; Unpin undoes it",
    F,
    [true, true],
    async () => {
      const m = async (l: string) => {
        await nav.getByRole("link").filter({ hasText: "Travel" }).hover();
        await nav.getByRole("button", { name: "More for Travel" }).click();
        await page.getByRole("menuitem", { name: l }).click();
        await page.waitForTimeout(700);
      };
      await m("Pin to the top");
      const a = ((await nav.getByRole("link").first().textContent()) ?? "").startsWith("Travel");
      await m("Unpin");
      return [a, !((await nav.getByRole("link").first().textContent()) ?? "").startsWith("Travel")];
    },
  );
  await check(
    "FL-16",
    "Profile",
    "rename",
    "Rename shows in the sidebar with no reload; a blank name is refused in words",
    F,
    [1, 1],
    async () => {
      await page.goto(`${origin}/bots/${await botId(page, "Zed")}/profile`);
      await page.getByRole("button", { name: "Rename" }).click();
      const f = page.getByRole("textbox", { name: "Name" });
      await f.fill("");
      const blank = await page.getByText("A bot needs a name.").count();
      await f.fill("Zeta");
      await page.keyboard.press("Enter");
      await nav.getByRole("link").filter({ hasText: "Zeta" }).waitFor();
      return [blank, await nav.getByRole("link").filter({ hasText: "Zeta" }).count()];
    },
  );
  await check("FL-17", "Profile", "keyboard", "Escape goes back to the chat", F, true, async () => {
    await page.keyboard.press("Escape");
    await page.waitForURL(/\/bots\/\d+$/);
    return true;
  });
  await check(
    "FL-18",
    "Profile",
    "delete",
    "Delete asks in place, Cancel keeps it, Delete removes it",
    F,
    [1, 0],
    async () => {
      await page.goto(`${origin}/bots/${await botId(page, "Zeta")}/profile`);
      await page.getByRole("button", { name: "Delete Zeta" }).click();
      await page.getByRole("button", { name: "Cancel" }).click();
      const kept = await nav.getByRole("link").filter({ hasText: "Zeta" }).count();
      await page.getByRole("button", { name: "Delete Zeta" }).click();
      await page.getByRole("button", { name: "Delete", exact: true }).click();
      await nav.getByRole("link").filter({ hasText: "Zeta" }).waitFor({ state: "detached" });
      return [kept, await nav.getByRole("link").filter({ hasText: "Zeta" }).count()];
    },
  );
  await check(
    "FL-19",
    "Routing",
    "boundary",
    "A bot that does not exist goes to the first bot, not a blank page",
    F,
    true,
    async () => {
      await page.goto(`${origin}/bots/99999`);
      await page.getByRole("log").waitFor();
      return /\/bots\/\d+$/.test(page.url()) && !page.url().endsWith("99999");
    },
  );
  await check(
    "FL-20",
    "Bots",
    "errors",
    "Only the refused blank name answers 4xx; no uncaught or console error",
    F,
    [[], ["400 POST /api/bots"]],
    async () => [seen.page, seen.http],
  );
});

test("flows: routines, skills, settings", async ({ page, app, seen }) => {
  await app();
  await chat(page, "Catch-up");
  await page.getByRole("button", { name: "Show side panel" }).click();
  const p = page.getByRole("complementary");
  await check(
    "FL-21",
    "Routine dialog",
    "create",
    "Create adds the routine to the side panel",
    F,
    "Weekdays 9:00",
    async () => {
      await p.getByRole("button", { name: "New routine" }).click();
      const d = page.getByRole("dialog", { name: "New routine" });
      await d.getByRole("textbox", { name: "Name" }).fill("Tea time");
      await d.getByRole("textbox", { name: "What to do" }).fill("Remind me.");
      await d.getByRole("button", { name: "Create" }).click();
      await d.waitFor({ state: "detached" });
      return p
        .getByRole("button", { name: /Tea time/ })
        .locator("span")
        .last()
        .textContent();
    },
  );
  await check(
    "FL-22",
    "Routine dialog",
    "error",
    "A routine with no name keeps the dialog and says why",
    F,
    "Couldn't save the routine. It needs a name, an instruction and a schedule.",
    async () => {
      await p.getByRole("button", { name: "New routine" }).click();
      const d = page.getByRole("dialog", { name: "New routine" });
      await d.getByRole("button", { name: "Create" }).click();
      const t = await d.getByRole("alert").textContent();
      await shot(page, "routine-error");
      await page.keyboard.press("Escape");
      return t;
    },
  );
  await check(
    "FL-23",
    "Routine dialog",
    "no change",
    "Opening 'every 45m' and saving a new name keeps every 45 min",
    F,
    "Every 45 min",
    async () => {
      await p.getByRole("button", { name: /Release watch/ }).click();
      const d = page.getByRole("dialog", { name: "Edit routine" });
      await d.getByRole("textbox", { name: "Name" }).fill("Release watcher");
      await d.getByRole("button", { name: "Save" }).click();
      await d.waitFor({ state: "detached" });
      return p
        .getByRole("button", { name: /Release watcher/ })
        .locator("span")
        .last()
        .textContent();
    },
  );
  await check(
    "FL-24",
    "Routine dialog",
    "duplicate name",
    "A name the bot already has is refused with a reason about the name",
    F,
    true,
    async () => {
      await p.getByRole("button", { name: "New routine" }).click();
      const d = page.getByRole("dialog", { name: "New routine" });
      await d.getByRole("textbox", { name: "Name" }).fill("Morning brief");
      await d.getByRole("textbox", { name: "What to do" }).fill("Again.");
      await d.getByRole("button", { name: "Create" }).click();
      const t = (await d.getByRole("alert").textContent()) ?? "";
      await shot(page, "routine-duplicate");
      await page.keyboard.press("Escape");
      return /already|taken|another name|has a routine/i.test(t);
    },
  );
  await check(
    "FL-25",
    "Routine dialog",
    "delete",
    "Delete removes it from the panel",
    F,
    0,
    async () => {
      await p.getByRole("button", { name: /Tea time/ }).click();
      const d = page.getByRole("dialog", { name: "Edit routine" });
      await d.getByRole("button", { name: "Delete" }).click();
      await d.getByRole("button", { name: "Delete" }).click();
      await d.waitFor({ state: "detached" });
      await page.waitForTimeout(400);
      return p.getByRole("button", { name: /Tea time/ }).count();
    },
  );
  await check(
    "FL-26",
    "Job panel",
    "stop",
    "Stop ends the running job: Now goes, and its time stops",
    F,
    [0, "Stopped by you"],
    async () => {
      await p.getByRole("button", { name: "Stop job How late runs are skipped" }).click();
      await p.getByRole("region", { name: "Now" }).waitFor({ state: "detached", timeout: 15000 });
      await p.getByRole("button", { name: /View all jobs/ }).click();
      await p
        .getByRole("region", { name: "All jobs" })
        .getByText("How late runs are skipped")
        .click();
      const j = p.getByRole("region", { name: /^Job j/ });
      await j.waitFor();
      return [
        await p.getByRole("region", { name: "Now" }).count(),
        await j.locator(".text-ui, .text-meta").first().textContent(),
      ];
    },
  );
  await page.goto(`${origin}/bots/${await botId(page, "Catch-up")}/profile?tab=Skills`);
  await check(
    "FL-27",
    "Skill dialog",
    "error",
    "A bad skill name shows the server's rule and keeps the dialog",
    F,
    true,
    async () => {
      await page.getByRole("button", { name: "New skill" }).click();
      const d = page.getByRole("dialog", { name: "New skill" });
      await d.getByRole("textbox", { name: "Name" }).fill("Bad Name");
      await d.getByRole("button", { name: "Create" }).click();
      const t = (await d.getByRole("alert").textContent()) ?? "";
      await shot(page, "skill-error");
      return t.length > 10 && !t.includes("couldn't do that");
    },
  );
  await check(
    "FL-28",
    "Skill dialog",
    "error",
    "Its error line is in the failed colour (#f19a9d)",
    "Tokens and states",
    c.failed,
    () => one(page.getByRole("dialog").getByRole("alert"), "color"),
  );
  await page.keyboard.press("Escape");
  await page.getByRole("button", { name: "Settings" }).click();
  const s = page.getByRole("dialog", { name: "Settings" });
  await check(
    "FL-29",
    "Settings",
    "rename",
    "The new name shows in the sidebar with no reload",
    F,
    1,
    async () => {
      await s.getByRole("button", { name: "Edit" }).click();
      await s.getByRole("textbox", { name: "Your name" }).fill("Alexandra");
      await page.keyboard.press("Enter");
      const n = page.locator("nav[aria-label=Bots]").getByText("Alexandra");
      await n.waitFor();
      return n.count();
    },
  );
  await check(
    "FL-30",
    "Settings",
    "boundary",
    "A blank name is refused in words that say what to fix",
    F,
    true,
    async () => {
      await s.getByRole("button", { name: "Edit" }).click();
      await s.getByRole("textbox", { name: "Your name" }).fill("");
      await page.waitForTimeout(1200);
      await shot(page, "name-blank");
      return /name/i.test(
        (await s.getByRole("alert").first().textContent({ timeout: 3000 })) ?? "",
      );
    },
  );
  await page.keyboard.press("Escape");
  await check(
    "FL-31",
    "Routines",
    "errors",
    "No uncaught error in the routine, skill and settings flows",
    F,
    [],
    async () => seen.page,
  );
});

test("flows: connection lost", async ({ page, app, seen }) => {
  await app();
  await chat(page, "Coder");
  await check(
    "FL-32",
    "Chat",
    "offline",
    "Sending offline keeps the words and says the connection is lost",
    F,
    ["offline words", 1],
    async () => {
      await page.context().setOffline(true);
      const b = page.getByRole("textbox", { name: /^Message/ });
      await b.fill("offline words");
      await page.keyboard.press("Enter");
      const a = page.getByText("Reef lost its connection. Try again.");
      await a.waitFor();
      await shot(page, "offline");
      const v = [await b.inputValue(), await a.count()];
      await page.context().setOffline(false);
      return v;
    },
  );
  await check(
    "FL-33",
    "Chat",
    "back online",
    "Back online, the same words send",
    F,
    1,
    async () => {
      await page.getByRole("textbox", { name: /^Message/ }).focus();
      await page.keyboard.press("Enter");
      const m = page.getByRole("log").getByText("offline words", { exact: true });
      await m.waitFor();
      return m.count();
    },
  );
  await check(
    "FL-34",
    "Sidebar",
    "offline",
    "While the live list is down, something on screen says so",
    F,
    true,
    async () => {
      await page.route("**/stream", (r) => r.abort());
      await page.reload();
      await page.waitForTimeout(6000);
      await shot(page, "streams-down");
      return (
        (await page.getByRole("alert").count()) > 0 ||
        (await page.getByText(/lost its connection|Try again/).count()) > 0
      );
    },
  );
  await page.unroute("**/stream");
  await check(
    "FL-35",
    "Everything",
    "errors",
    "No uncaught error while offline",
    F,
    [],
    async () => seen.page,
  );
  const go = await hold(page, "**/api/owner");
  await page.goto(`${origin}/`);
  await page.waitForTimeout(1500);
  await check(
    "FL-36",
    "Window",
    "loading",
    "The window shows something while the owner loads slowly, not a blank black page",
    "Loading states",
    true,
    async () => {
      await shot(page, "owner-loading");
      return (await page.locator("#root").innerHTML()).length > 0;
    },
  );
  await page.unroute("**/api/owner");
  go();
});
