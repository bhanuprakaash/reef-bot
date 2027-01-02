import type { Page } from "@playwright/test";
import { expect, type Reef, test } from "./fixtures";

// The replies are scripted in backend/e2e/ui_test.go. reef.release()
// lets a held reply go on; reef.answering(n) waits until model call n has begun its reply;
// reef.hook(state) puts the fake claude of claude.9 in a state. chat.70 has a stale card after
// the first message and a job running.

async function open(page: Page, reef: Reef) {
  await page.goto(reef.url);
  await expect(page.getByRole("textbox", { name: "Message" })).toBeVisible();
  // The box shows before the messages do. A scroll made then moves nothing, and scrollUp would take
  // the chat's own jump to the bottom for its scroll.
  await expect(page.getByLabel("Loading messages")).toHaveCount(0);
}

async function send(page: Page, text: string) {
  await page.getByRole("textbox", { name: "Message" }).fill(text);
  await page.getByRole("button", { name: "Send" }).click();
}

const owner = (page: Page, text: string) =>
  page.locator('[data-from="owner"]').filter({ hasText: text });
const bot = (page: Page, text: string) =>
  page.locator('[data-from="bot"]').filter({ hasText: text });

test("chat.28 while a run works only its status shows, then the whole reply once", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await send(page, "anything urgent?");
  await expect(owner(page, "anything urgent?")).toBeVisible();

  await expect(bot(page, "Checking your notes…")).toBeVisible();
  await expect(page.getByRole("button", { name: "Stop" })).toBeVisible();
  await reef.answering(2);
  await expect(bot(page, "Let me look")).toBeHidden();
  await expect(bot(page, "Morning")).toBeHidden();
  await reef.release();

  await expect(bot(page, "Morning. Nothing urgent today.")).toBeVisible();
  await expect(page.getByRole("button", { name: "Stop" })).toBeHidden();
  await expect(bot(page, "Let me look")).toBeHidden();
  await page.screenshot({ path: "test-results/chat.png" });
});

test("chat.12 reload keeps the history", async ({ page, reef }) => {
  await open(page, reef);
  await send(page, "hi");
  await expect(bot(page, "Kept.")).toBeVisible();

  await page.reload();
  await expect(owner(page, "hi")).toBeVisible();
  await expect(bot(page, "Kept.")).toBeVisible();
});

test("chat.15 Stop ends the run", async ({ page, reef }) => {
  await open(page, reef);
  await send(page, "talk");
  await reef.answering(1);

  await page.getByRole("button", { name: "Stop" }).click();
  await expect(bot(page, "This go")).toBeHidden();
  await expect(owner(page, "talk")).toContainText("stopped");
  await expect(page.getByRole("button", { name: "Stop" })).toBeHidden();
  await page.getByRole("textbox", { name: "Message" }).fill("again");
  await expect(page.getByRole("button", { name: "Send" })).toBeEnabled();
});

test("chat.22 Enter sends, Shift+Enter adds a line, Send needs text, Stop while working", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const box = page.getByRole("textbox", { name: "Message" });
  const sendButton = page.getByRole("button", { name: "Send" });
  const stop = page.getByRole("button", { name: "Stop" });
  await expect(box).toHaveAttribute("placeholder", "Message Reef");
  await expect(sendButton).toBeDisabled();

  await box.fill("first line");
  await expect(sendButton).toBeEnabled();
  await box.press("Shift+Enter");
  await box.pressSequentially("second line");
  await expect(box).toHaveValue("first line\nsecond line");
  await expect(stop).toBeHidden();

  await box.press("Enter");
  await expect(box).toHaveValue("");
  await expect
    .poll(() => owner(page, "first line").locator("p").textContent())
    .toBe("first line\nsecond line");
  await expect(stop).toBeVisible();
  await expect(box).toHaveAttribute("placeholder", "Working…");

  await reef.release();
  await expect(bot(page, "Got both lines.")).toBeVisible();
  await expect(stop).toBeHidden();
});

test("chat.26 a waiting message says when it is tried again, then the reply comes", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const before = Date.now();
  await send(page, "hello");
  const waiting = owner(page, "hello").getByText(/^Waiting to try again at /);
  await expect(waiting).toBeVisible();
  const after = Date.now();
  const shown = (await waiting.textContent())?.replace("Waiting to try again at ", "");

  // The retry is due 5 s after the failure (REEF_RETRY_WAITS), which lies between before and after.
  const due = await page.evaluate(
    (ms) =>
      ms.map((t) =>
        new Intl.DateTimeFormat(undefined, { hour: "numeric", minute: "2-digit" }).format(t),
      ),
    [before + 5000, after + 5000],
  );
  expect(due).toContain(shown);
  await expect(bot(page, "Back.")).toBeVisible();
  await expect(waiting).toBeHidden();
});

test("memory.9 each save shows as a notice, also after a reload", async ({ page, reef }) => {
  await open(page, reef);
  await send(page, "Tomas Ruiz leads infra");
  const notice = page.locator("[data-notice]").filter({ hasText: "Updated people.md" });
  await expect(notice).toBeVisible();
  await expect(page.getByRole("button", { name: "Stop" })).toBeVisible();
  await reef.release();
  await expect(bot(page, "Noted.")).toBeVisible();
  await expect(notice).toHaveCount(1);

  await page.reload();
  await expect(bot(page, "Noted.")).toBeVisible();
  await expect(notice).toHaveCount(1);
});

test("chat.32 while a chat run works the chat and the sidebar show three dots in the bot's colour", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const res = await page.request.post(new URL("/api/bots", reef.url).href, {
    data: { name: "Tide", look: "octopus", colour: "purple" },
  });
  expect(res.status()).toBe(201);
  await page
    .getByRole("navigation", { name: "Bots" })
    .getByRole("link")
    .filter({ hasText: /^Tide/ })
    .click();
  await expect(page.getByRole("textbox", { name: "Message Tide" })).toBeVisible();
  await send(page, "anything urgent?");

  const status = page.getByRole("log", { name: "Messages" }).getByRole("status");
  await expect(status).toContainText("Checking your notes…");
  const dots = status.locator("i");
  await expect(dots).toHaveCount(3);
  for (let i = 0; i < 3; i++) {
    await expect(dots.nth(i)).toHaveCSS("background-color", "rgb(143, 92, 245)");
    await expect(dots.nth(i)).toHaveCSS("width", "7px");
  }
  const rowDots = page
    .getByRole("navigation", { name: "Bots" })
    .getByRole("link")
    .filter({ hasText: /^Tide/ })
    .locator("i");
  await expect(rowDots).toHaveCount(3);
  for (let i = 0; i < 3; i++) {
    await expect(rowDots.nth(i)).toHaveCSS("background-color", "rgb(143, 92, 245)");
  }
  await page.getByRole("button", { name: "Show side panel" }).click();
  await expect(page.getByRole("complementary", { name: "Tide's work" })).not.toContainText(
    "Checking your notes",
  );
  await page.screenshot({ path: "test-results/chat-thinking.png" });
  await reef.release();
  await expect(bot(page, "Morning. Nothing urgent today.")).toBeVisible();
  await expect(status).toHaveCount(0);
});

test("chat.82 a message that waits for a free engine says so until its run starts", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  // The other bots' messages are newer, so the app opened on one of them.
  await page
    .getByRole("navigation", { name: "Bots" })
    .getByRole("link")
    .filter({ hasText: /^Reef/ })
    .click();
  await expect(page.getByRole("textbox", { name: "Message Reef" })).toBeVisible();
  await send(page, "anything urgent?");
  const waiting = owner(page, "anything urgent?").getByText("Waiting for a free engine");
  await expect(waiting).toBeVisible();

  await reef.release();
  await expect(bot(page, "Nothing urgent.")).toBeVisible();
  await expect(waiting).toBeHidden();
});

test("claude.9 while runs are blocked a thin banner above the chat says why, with Check again, and it goes once claude works", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const banner = page.getByRole("alert").filter({ hasText: "Bots are paused" });
  const box = page.getByRole("textbox", { name: "Message" });
  await expect(banner).toContainText("Bots are paused: Claude Code is too old.");
  expect((await banner.boundingBox())?.height).toBeLessThanOrEqual(44);
  await expect(box).toHaveAttribute("placeholder", "Bots are paused until Claude Code works");
  await page.screenshot({ path: "test-results/claude-banner.png" });

  await reef.hook("missing");
  await banner.getByRole("button", { name: "Check again" }).click();
  await expect(banner).toContainText("Bots are paused: Claude Code isn't installed.");
  await expect(banner).not.toContainText("too old");
  await expect(banner.getByRole("button", { name: "Check again" })).toBeVisible();
  await expect(box).toHaveAttribute("placeholder", "Bots are paused until Claude Code works");

  await reef.hook("working");
  await banner.getByRole("button", { name: "Check again" }).click();
  await expect(banner).toHaveCount(0);
  await expect(box).toHaveAttribute("placeholder", "Message Reef");
});

test("chat.85 a notice says what was saved with an icon, and opens the file", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await send(page, "Tomas Ruiz leads infra");
  await expect(bot(page, "Done.")).toBeVisible();

  const notices = page.locator("[data-notice]");
  await expect(notices).toHaveText([
    "Updated people.md",
    "Saved progress: Draft DM to Sam: on-call swap",
    "Saved progress: p2.md",
    "Removed progress: p2.md",
    "Updated restaurants.md",
  ]);
  for (const i of [0, 1, 2, 3, 4]) await expect(notices.nth(i).locator("svg")).toHaveCount(1);
  await expect(notices.nth(1)).not.toHaveRole("button");
  await expect(notices.nth(3)).not.toHaveRole("button");

  await notices.nth(0).click();
  const file = page.getByRole("dialog", { name: "people.md" });
  await expect(file.getByRole("textbox")).toHaveValue(/Tomas Ruiz leads infra/);
  await page.keyboard.press("Escape");
  await expect(file).toHaveCount(0);

  await notices.nth(4).click();
  await expect(page.getByRole("dialog", { name: "restaurants.md" })).toContainText("Bar Tartine");
});

test("chat.34 brief status lines sit above its text with an icon each", async ({ page, reef }) => {
  await open(page, reef);
  const lines = page
    .locator('[data-from="bot"]')
    .filter({ hasText: "Two PRs wait." })
    .locator("span > svg");
  await expect(lines).toHaveCount(2, { timeout: 30_000 });
  await expect(
    page.locator('[data-from="bot"]').filter({ hasText: "Two PRs wait." }).locator("strong"),
  ).toHaveText("Two PRs");
  const late = page.getByText(
    /^Late: ran at \d{1,2}:\d{2}, due (on \w{3} \d{1,2} )?at \d{1,2}:\d{2}; Reef wasn't running or the Mac was asleep$/,
  );
  await expect(late).toBeVisible();
  await expect(late.locator("svg path")).toHaveAttribute("d", /^M3\.5 12a8\.5/);
  const failed = page.getByText(/^Couldn't read Slack this time/);
  await expect(failed.locator("svg path")).toHaveAttribute("d", /^M9\.5 4L7\.5 20/);
});

test("timers.66 a cancelled follow-up's notice names it and opens nothing", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const notice = page.locator("[data-notice]");
  // ui_fixtures_test.go names the follow-up "skill review", which reads as a skill's save.
  await expect(notice).toHaveText("Cancelled follow-up: skill review");
  await expect(notice.locator("svg")).toHaveCount(1);
  await expect(notice).not.toHaveRole("button");
});

test("briefs.43 a closed item's notice says what it was and why, and opens nothing", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const notice = page.locator("[data-notice]");
  await expect(notice).toHaveText("Closed: persona review. You said it's done.");
  await expect(notice.locator("svg")).toHaveCount(1);
  await expect(notice).not.toHaveRole("button");
});

// backend/e2e/ui_fixtures_test.go starts chat.35 and chat.48 with the owner's message and the bot's
// reply already in the chat.
test("chat.35 a bot's message draws its formatting, tables too; headings and HTML stay as typed", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await expect(owner(page, "**plain** from me")).toBeVisible();

  const reply = bot(page, "Here is bold");
  await expect(reply.locator("strong")).toHaveText("bold");
  await expect(reply.locator("em")).toHaveText("italic");
  await expect(reply.locator("p code")).toHaveText("inline code");
  await expect(reply.locator("pre code")).toHaveText('fmt.Println("fenced")');
  await expect(reply.locator("a")).toHaveCount(3);
  expect(
    await reply
      .locator("a")
      .evaluateAll((links) =>
        links.map((a) => [a.textContent, a.getAttribute("href"), a.getAttribute("target")]),
      ),
  ).toEqual([
    ["the docs", "https://example.com/docs", "_blank"],
    ["plain http", "http://example.com/plain", "_blank"],
    ["mail Sam", "mailto:sam@example.com", "_blank"],
  ]);
  await expect(reply.locator("ul > li")).toHaveText(["first bullet", "second bullet"]);
  await expect(reply.locator("ol > li")).toHaveText(["step one", "step two"]);
  await expect(reply.locator("ul")).toHaveCSS("list-style-type", "disc");
  await expect(reply.locator("ol")).toHaveCSS("list-style-type", "decimal");
  await expect(reply.locator("blockquote")).toHaveText("a quoted line");
  await expect(reply.getByRole("columnheader")).toHaveText(["Attempt", "Wait"]);
  await expect(reply.getByRole("cell")).toHaveText(["1", "2 s"]);
  await expect(reply.locator("h1, h2, hr, b, img, del")).toHaveCount(0);

  // biome-ignore lint/performance/useDomNodeTextContent: only innerText has the line breaks as they are shown
  const text = await reply.innerText();
  for (const raw of ["**", "`", "](", "\n>", "|", "Hard\n\nbreak"]) expect(text).not.toContain(raw);
  for (const kept of [
    "this or that",
    "Hard\nbreak\n",
    "# Not a heading",
    "https://example.com/bare ~approx~",
    "<b>raw</b> <img src=x",
  ])
    expect(text).toContain(kept);
  await page.screenshot({ path: "test-results/markdown.png" });
});

// backend/e2e/ui_test.go gives chat.36 to chat.38 a chat of 60 messages, taller than the screen.
const log = (page: Page) => page.getByRole("log", { name: "Messages" });
const fromBottom = (page: Page) =>
  log(page).evaluate((el) => el.scrollHeight - el.scrollTop - el.clientHeight);
const atBottom = (page: Page) => expect.poll(() => fromBottom(page)).toBeLessThanOrEqual(1);
const scrollTop = (page: Page) => log(page).evaluate((el) => el.scrollTop);

// scrollUp moves the log to the top (or to `top`) and waits for the scroll event the chat reads.
const scrollUp = (page: Page, top = 0) =>
  log(page).evaluate(
    (el, top) =>
      new Promise<void>((done) => {
        el.addEventListener("scroll", () => done(), { once: true });
        el.scrollTop = top;
      }),
    top,
  );

test("chat.36 a chat opens at its latest message, from the sidebar, the profile's Back or Escape, and on reload", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const last = bot(page, "Answer 030");
  await expect(last).toBeInViewport({ ratio: 1 });
  expect(await log(page).evaluate((el) => el.scrollHeight > el.clientHeight * 2)).toBe(true);
  await atBottom(page);

  await page.reload();
  await expect(last).toBeInViewport({ ratio: 1 });
  await atBottom(page);

  const res = await page.request.post(new URL("/api/bots", reef.url).href, {
    data: { name: "Tide", look: "octopus", colour: "purple" },
  });
  expect(res.status()).toBe(201);
  const names = page.getByRole("navigation", { name: "Bots" }).getByRole("link");
  await scrollUp(page);
  await names.filter({ hasText: /^Tide/ }).click();
  await expect(page.getByRole("textbox", { name: "Message Tide" })).toBeVisible();
  await names.filter({ hasText: /^Reef/ }).click();
  await expect(last).toBeInViewport({ ratio: 1 });
  await atBottom(page);

  await scrollUp(page);
  await page.getByRole("link", { name: "Open Reef's profile" }).click();
  await page.getByRole("link", { name: "Back to chat" }).click();
  await expect(last).toBeInViewport({ ratio: 1 });
  await atBottom(page);

  await scrollUp(page);
  await page.getByRole("link", { name: "Open Reef's profile" }).click();
  await expect(page.getByRole("heading", { name: "Reef", level: 1 })).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(last).toBeInViewport({ ratio: 1 });
  await atBottom(page);
});

test("chat.37 sending scrolls to the owner's new message, also when scrolled up", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await atBottom(page);
  await scrollUp(page);
  expect(await fromBottom(page)).toBeGreaterThan(500);

  await send(page, "hello");
  await expect(owner(page, "hello")).toBeInViewport({ ratio: 1 });
  await atBottom(page);
  await reef.release();
  await expect(bot(page, "Got it.")).toBeVisible();
});

test("chat.49 scrolled up, a button above the composer goes to the newest message and hides at the bottom", async ({
  page,
  reef,
}) => {
  await page.setViewportSize({ width: 760, height: 700 });
  await open(page, reef);
  await atBottom(page);
  const down = page.getByRole("button", { name: "Go to the newest message" });
  await expect(down).toBeHidden();

  await scrollUp(page, 200);
  await expect(down).toBeVisible();
  const [button, composer] = [
    await down.boundingBox(),
    await page.getByRole("textbox", { name: "Message" }).boundingBox(),
  ];
  expect(button && composer && button.y + button.height <= composer.y).toBe(true);
  await page.screenshot({ path: "test-results/chat-scroll-down.png" });

  await down.click();
  await atBottom(page);
  await expect(bot(page, "Answer 030")).toBeInViewport();
  await expect(down).toBeHidden();
});

test("chat.50 a failed send shows a plain sentence, never a method, path or status code", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const problem = page.getByRole("alert");
  const raw = /POST|GET|\/api\/|\b(400|401|500|502)\b|Error:|invalid request/;
  const said = async (words: string) => {
    await expect(problem).toHaveText(words);
    await expect(problem).not.toHaveText(raw);
  };

  await page.route("**/api/bots/*/messages", (route) =>
    route.fulfill({ status: 500, json: { error: "database is locked: /Users/sam/.reef/reef.db" } }),
  );
  await send(page, "hello");
  await said("Something went wrong in Reef. Try again.");
  await page.unroute("**/api/bots/*/messages");
  await page.route("**/api/bots/*/messages", (route) =>
    route.fulfill({ status: 502, body: "Bad Gateway" }),
  );
  await send(page, "hello");
  await said("Something went wrong in Reef. Try again.");
  await page.unroute("**/api/bots/*/messages");
  await page.route("**/api/bots/*/messages", (route) =>
    route.fulfill({ status: 400, json: { error: "invalid request: body: json: unexpected EOF" } }),
  );
  await send(page, "hello");
  await said("Reef couldn't do that. Try again.");
  await page.unroute("**/api/bots/*/messages");
  await page.route("**/api/bots/*/messages", (route) => route.abort());
  await send(page, "hello");
  await said("Reef lost its connection. Try again.");
  await page.unroute("**/api/bots/*/messages");

  // A form the owner can fix says what to change: the routine dialog refuses a blank routine.
  await page.getByRole("button", { name: "Show side panel" }).click();
  await page
    .getByRole("complementary", { name: "Reef's work" })
    .getByRole("button", { name: "+ New routine" })
    .click();
  const form = page.getByRole("dialog", { name: "New routine" });
  await form.getByRole("button", { name: "Create" }).click();
  await expect(form.getByRole("alert")).toHaveText(
    "Couldn't save the routine. It needs a name, an instruction and a schedule.",
  );
  await expect(form.getByRole("alert")).not.toHaveText(raw);
  await form.getByRole("button", { name: "Cancel" }).click();
  await expect(form).toBeHidden();

  await page.context().clearCookies();
  await send(page, "hello");
  await said("Reef restarted. Reopen it from the app.");
  await page.screenshot({ path: "test-results/chat-error-401.png" });
});

test("chat.51 a page opened with no session says how to get in", async ({ browser, reef }) => {
  const origin = new URL(reef.url).origin;
  const context = await browser.newContext();
  const page = await context.newPage();
  for (const path of ["/", "/bots/1/artifacts/report.md"]) {
    await page.goto(origin + path);
    await expect(page.getByRole("heading", { name: "Open Reef from the app" })).toBeVisible();
    await expect(page.getByText("Open the Reef app on this Mac")).toBeVisible();
  }
  await page.screenshot({ path: "test-results/chat-no-session.png" });
  await context.close();
});

test("chat.38 a reply, notice or card near the bottom scrolls into view; scrolled up the chat stays put", async ({
  page,
  reef,
}) => {
  // Tall enough for the whole of the long first reply.
  await page.setViewportSize({ width: 1280, height: 900 });
  await open(page, reef);
  const notices = page.locator("[data-notice]");
  await send(page, "first");
  const first = bot(page, "First reply");
  await expect(first).toBeVisible();
  await expect(first).toBeInViewport({ ratio: 1 });
  await expect(notices).toHaveText(["Updated loops.md"]);
  await expect(notices).toBeInViewport({ ratio: 1 });
  await atBottom(page);

  await send(page, "second");
  await reef.answering(3);
  await scrollUp(page);
  await expect(owner(page, "Question 001")).toHaveCount(1);
  await scrollUp(page);
  await reef.release();
  await expect(notices).toHaveCount(2);
  await expect(notices.last()).not.toBeInViewport();
  expect(await scrollTop(page)).toBe(0);
  const second = bot(page, "Second reply");
  await expect(second).toBeVisible();
  await expect(second).not.toBeInViewport();
  expect(await scrollTop(page)).toBe(0);

  await page.reload();
  await expect(second).toBeInViewport({ ratio: 1 });
  await atBottom(page);
  await reef.hook(); // a card arrives after the last message, alone
  await expect(page.locator("[data-card]").filter({ hasText: "Later" })).toBeInViewport({
    ratio: 1,
  });
  await atBottom(page);
});

test("chat.44 notices with the same words in a row show as one line with a count", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const notices = page.locator("[data-notice]");
  await send(page, "Sam, Priya and Dana wait on me");
  await expect(bot(page, "Three saved.")).toBeVisible();
  await expect(notices).toHaveText(["Updated loops.md ×3"]);

  await send(page, "Ravi, Priya's numbers and Mei");
  await expect(bot(page, "Split.")).toBeVisible();
  await send(page, "Omar");
  await expect(bot(page, "One saved.")).toBeVisible();

  const lines = [
    "Updated loops.md ×3",
    "Updated loops.md",
    "Updated done.md",
    "Updated loops.md",
    "Updated loops.md",
  ];
  await expect(notices).toHaveText(lines);
  await page.reload();
  await expect(notices).toHaveText(lines);
});

test("chat.45 a grouped notice opens its file, and a reload groups the same", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await send(page, "Sam, Priya and Dana wait on me");
  await expect(bot(page, "Three saved.")).toBeVisible();
  const grouped = page.locator("[data-notice]");
  await expect(grouped).toHaveText(["Updated loops.md ×3"]);

  await grouped.click();
  const file = page.getByRole("dialog", { name: "loops.md" });
  await expect(file).toContainText("Dana waits on the offsite list");
  await expect(file.getByRole("textbox")).toHaveCount(0);
  await page.keyboard.press("Escape");
  await expect(file).toHaveCount(0);

  await page.reload();
  await expect(grouped).toHaveText(["Updated loops.md ×3"]);
  await grouped.click();
  await expect(page.getByRole("dialog", { name: "loops.md" })).toBeVisible();
});

// backend/e2e/ui_test.go gives chat.39 to chat.42, chat.61 to chat.63 and chat.67 a chat of 100
// messages: 50 questions, each with an answer, and a snapshot holds the last 40. chat.64's has 80.
const messages = (page: Page) => page.locator("[data-from]");
const olderRequests = (page: Page) => {
  const urls: string[] = [];
  page.on("request", (req) => {
    if (req.url().includes("/messages?before=")) urls.push(req.url());
  });
  return urls;
};

test("chat.39 a chat opens with its last 40 messages; the top loads the 40 before, then stops", async ({
  page,
  reef,
}) => {
  const urls = olderRequests(page);
  await open(page, reef);
  await expect(messages(page)).toHaveCount(40);
  await expect(owner(page, "Question 031")).toHaveCount(1);
  await expect(bot(page, "Answer 050")).toBeVisible();
  await expect(owner(page, "Question 030")).toHaveCount(0);

  await scrollUp(page);
  await expect(messages(page)).toHaveCount(80);
  await expect(owner(page, "Question 011")).toHaveCount(1);
  await expect(owner(page, "Question 010")).toHaveCount(0);

  await scrollUp(page);
  await expect(messages(page)).toHaveCount(100);
  await expect(owner(page, "Question 001")).toHaveCount(1);

  const another = page.waitForRequest(/messages\?before=/, { timeout: 1500 });
  await scrollUp(page);
  await expect(another).rejects.toThrow("Timeout");
  await expect(messages(page)).toHaveCount(100);
  expect(urls).toHaveLength(2);
});

test("chat.40 after older messages load, the message on screen is where it was", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const read = owner(page, "Question 031");
  await expect(read).toHaveCount(1);
  let held = Promise.resolve();
  await page.route(/messages\?before=/, async (route) => {
    await held;
    await route.continue();
  });
  for (const top of [0, 40]) {
    await page.reload();
    await expect(messages(page)).toHaveCount(40);
    let land = () => {};
    held = new Promise<void>((resolve) => {
      land = resolve;
    });
    await scrollUp(page, top);
    const before = await read.evaluate((el) => el.getBoundingClientRect().top);
    land();
    await expect(messages(page)).toHaveCount(80);
    const after = await read.evaluate((el) => el.getBoundingClientRect().top);
    expect(Math.abs(after - before)).toBeLessThanOrEqual(2);
    await expect(read).toBeInViewport();
  }
});

test("chat.40 a reply that lands while older messages load doesn't move the message on screen", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await expect(messages(page)).toHaveCount(40);
  await send(page, "hello");
  await expect(owner(page, "hello")).toBeVisible();
  await reef.answering(1);
  let land = () => {};
  const held = new Promise<void>((resolve) => {
    land = resolve;
  });
  await page.route(/messages\?before=/, async (route) => {
    await held;
    await route.continue();
  });
  const read = owner(page, "Question 031");
  await scrollUp(page, 40);
  const before = await read.evaluate((el) => el.getBoundingClientRect().top);

  await reef.release();
  await expect(bot(page, "Got it.")).toHaveCount(1);
  land();
  await expect(messages(page)).toHaveCount(82);
  const after = await read.evaluate((el) => el.getBoundingClientRect().top);
  expect(Math.abs(after - before)).toBeLessThanOrEqual(2);
  await expect(read).toBeInViewport();
});

test("chat.41 older messages come with their notices, setup questions and ended cards", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const notices = page.locator("[data-notice]").filter({ hasText: "Updated people.md" });
  const ended = page
    .locator('[data-card][data-state="done"]')
    .filter({ hasText: "Sent to Sam Lee" });
  const pending = page.locator('[data-card][data-state="pending"]');
  const question = page
    .locator('[data-setup-question="answered"]')
    .filter({ hasText: "Which tool?" });
  await expect(messages(page)).toHaveCount(40);
  await expect(pending).toHaveCount(1);
  await expect(notices).toHaveCount(0);
  await expect(ended).toHaveCount(0);
  await expect(question).toHaveCount(0);

  await scrollUp(page);
  await expect(messages(page)).toHaveCount(80);
  await expect(notices).toHaveCount(1);
  await expect(ended).toHaveCount(1);
  await expect(question).toHaveCount(1);
  await expect(pending).toHaveCount(1);
  const beside = owner(page, "Question 015").locator("xpath=following-sibling::*");
  await expect(beside.nth(0)).toHaveText("Updated people.md");
  await expect(beside.nth(1)).toHaveText("Answer 015");
  await expect(beside.nth(2)).toContainText("Sent to Sam Lee");
  await expect(beside.nth(3)).toContainText("Later");

  await pending.getByRole("button", { name: "Discard" }).click();
  await expect(beside.nth(3)).toHaveText("Discarded");
  await expect(pending).toHaveCount(0);
});

test("chat.42 a snapshot after older messages loaded keeps them", async ({ page, reef }) => {
  await open(page, reef);
  await scrollUp(page);
  await expect(messages(page)).toHaveCount(80);
  await expect(owner(page, "Question 011")).toHaveCount(1);

  await send(page, "hello");
  await expect(bot(page, "Got it.")).toBeVisible();
  await expect(messages(page)).toHaveCount(82);
  await expect(owner(page, "Question 011")).toHaveCount(1);
  await expect(owner(page, "Question 031")).toHaveCount(1);
  await expect(owner(page, "hello")).toBeInViewport({ ratio: 1 });
});

test("chat.61 an ended card waits for its message: it shows under its reply once the older page loads", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const discarded = page.locator('[data-card][data-state="discarded"]');
  await expect(messages(page)).toHaveCount(40);
  await expect(discarded).toHaveCount(0);
  // A tidy's approved me.md change follows no message, so the end is its place.
  await expect(page.locator('[data-card][data-state="done"]')).toHaveCount(1);

  await scrollUp(page);
  await expect(messages(page)).toHaveCount(80);
  const beside = bot(page, "Answer 015").locator("xpath=following-sibling::*");
  await expect(beside.nth(0)).toHaveText("Discarded");
  await expect(discarded).toHaveCount(1);
});

test("chat.62 after an older page loads, the cards after a message show in id order", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await expect(page.locator("[data-card]")).toHaveCount(1);

  await scrollUp(page);
  await expect(messages(page)).toHaveCount(80);
  const beside = bot(page, "Answer 015").locator("xpath=following-sibling::*");
  await expect(beside.nth(0)).toContainText("Later");
  await expect(beside.nth(1)).toContainText("Sent to Sam Lee");
});

test("chat.63 an answered card stays under its reply after 40 new messages", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const beside = bot(page, "Answer 045").locator("xpath=following-sibling::*");
  await expect(beside.nth(0)).toHaveAttribute("data-state", "answered");

  await reef.hook();
  await expect(bot(page, "Reply 021")).toBeVisible();
  await expect(owner(page, "Question 045")).toHaveCount(1);
  await expect(beside.nth(0)).toHaveAttribute("data-state", "answered");
});

test("chat.64 a chat with exactly 40 older messages makes no request for more", async ({
  page,
  reef,
}) => {
  const urls = olderRequests(page);
  await open(page, reef);
  await expect(messages(page)).toHaveCount(40);

  await scrollUp(page);
  await expect(messages(page)).toHaveCount(80);

  const another = page.waitForRequest(/messages\?before=/, { timeout: 1500 });
  await scrollUp(page);
  await expect(another).rejects.toThrow("Timeout");
  expect(urls).toHaveLength(1);
});

test("chat.67 an open card edit survives an older page with a notice of the same id", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await reef.hook();
  const card = page.locator('[data-card][data-state="pending"]');
  await card.getByRole("button", { name: "Edit" }).click();
  const text = card.getByRole("textbox", { name: "Card text" });
  await text.fill("Shipping 4.2 today, 10am");

  await scrollUp(page);
  await expect(messages(page)).toHaveCount(80);
  await expect(page.locator("[data-notice]")).toHaveText(["Updated people.md"]);
  await expect(text).toHaveValue("Shipping 4.2 today, 10am");
});

test("chat.46 a failed load of older messages says so, and the next scroll to the top tries again", async ({
  page,
  reef,
}) => {
  let down = true;
  await page.route(/messages\?before=/, (route) =>
    down
      ? route.fulfill({ status: 500, json: { error: "the history is down" } })
      : route.continue(),
  );
  await open(page, reef);
  await expect(messages(page)).toHaveCount(40);
  await scrollUp(page);
  const alert = log(page).getByRole("alert");
  await expect(alert).toHaveText(
    "Couldn't load older messages: Something went wrong in Reef. Try again.",
  );
  await expect(messages(page)).toHaveCount(40);

  down = false;
  await scrollUp(page, 200);
  await scrollUp(page);
  await expect(messages(page)).toHaveCount(80);
  await expect(alert).toHaveCount(0);
});

// chat.47 gives the browser a window taller than the 100 messages.
const tall = 12000;

test("chat.47 a chat that doesn't fill the window loads older messages on its own", async ({
  page,
  reef,
}) => {
  await page.setViewportSize({ width: 1280, height: tall });
  await open(page, reef);
  await expect(messages(page)).toHaveCount(100);
  await expect(owner(page, "Question 001")).toBeInViewport();
});

test("chat.47 a failed load in a chat that doesn't fill the window is not tried again by itself", async ({
  page,
  reef,
}) => {
  const urls = olderRequests(page);
  await page.route(/messages\?before=/, (route) =>
    route.fulfill({ status: 500, json: { error: "the history is down" } }),
  );
  await page.setViewportSize({ width: 1280, height: tall });
  await open(page, reef);
  await expect(log(page).getByRole("alert")).toHaveText(
    "Couldn't load older messages: Something went wrong in Reef. Try again.",
  );
  await expect(page.waitForRequest(/messages\?before=/, { timeout: 1500 })).rejects.toThrow(
    "Timeout",
  );
  expect(urls).toHaveLength(1);
});

test("chat.48 a --- line in a bot's message is a horizontal rule", async ({ page, reef }) => {
  await open(page, reef);

  const reply = bot(page, "Draft below");
  await expect(reply.locator("hr")).toHaveCount(4);
  await expect(reply.locator("p")).toHaveText(["Draft below", "Hi team", "Thanks", "Bye", "End"]);
  await expect(reply.locator("h1, h2")).toHaveCount(0);
  const text = await reply.textContent();
  for (const mark of ["---", "***", "___"]) expect(text).not.toContain(mark);
  await expect(reply.locator("hr").first()).toHaveCSS("border-top-color", "rgb(42, 42, 42)");
  await page.screenshot({ path: "test-results/rule.png" });
});

const sentence = "Something went wrong in Reef. Try again.";

async function fails(page: Page, method: string, url: string) {
  await page.route(url, (route) =>
    route.request().method() === method
      ? route.fulfill({ status: 500, json: { error: "database is locked" } })
      : route.fallback(),
  );
}

test("chat.70 a failed Check again shows its sentence in the banner", async ({ page, reef }) => {
  await page.route("**/api/claude", (route) =>
    route.fulfill({
      json: {
        path: "",
        version: "",
        minimum: "2.1.0",
        signedIn: false,
        method: "",
        problem: "missing",
        fix: "",
        error: "",
      },
    }),
  );
  await fails(page, "POST", "**/api/claude/refresh");
  await open(page, reef);
  await page.getByRole("button", { name: "Check again" }).click();
  await expect(page.getByText(sentence)).toHaveCount(1);
  await expect(page.getByText(sentence)).toBeVisible();
});

test("chat.70 a failed Stop job shows its sentence in the side panel", async ({ page, reef }) => {
  await fails(page, "POST", "**/api/bots/*/jobs/*/stop");
  await open(page, reef);
  await page.getByRole("button", { name: "Show side panel" }).click();
  const panel = page.getByRole("complementary");
  await panel.getByRole("button", { name: "Stop job How late runs are skipped" }).click();
  await expect(page.getByText(sentence)).toHaveCount(1);
  await expect(panel.getByText(sentence)).toBeVisible();
});

test("chat.70 a failed Pin to the top shows its sentence under the bot's row", async ({
  page,
  reef,
}) => {
  await fails(page, "PATCH", "**/api/bots/*");
  await open(page, reef);
  const nav = page.getByRole("navigation", { name: "Bots" });
  await nav.getByRole("link").first().hover();
  await nav.getByRole("button", { name: /^More for / }).click();
  await page.getByRole("menuitem", { name: "Pin to the top" }).click();
  await expect(page.getByText(sentence)).toHaveCount(1);
  await expect(nav.getByText(sentence)).toBeVisible();
});

test("chat.70 a failed Redraft shows its sentence under the stale card", async ({ page, reef }) => {
  await fails(page, "POST", "**/api/bots/*/messages");
  await open(page, reef);
  const stale = page.locator('[data-card][data-state="stale"]');
  await stale.getByRole("button", { name: "Redraft" }).click();
  await expect(page.getByText(sentence)).toHaveCount(1);
  await expect(page.getByText(sentence)).toBeVisible();
  await expect(stale.getByRole("button", { name: "Redraft" })).toBeEnabled();
});

test("chat.71 a failed owner request shows the sentence and Try again, which loads the app", async ({
  page,
  reef,
}) => {
  await fails(page, "GET", "**/api/owner");
  await page.goto(reef.url);
  await expect(page.getByText(sentence)).toBeVisible({ timeout: 20_000 });
  await expect(page.getByRole("textbox", { name: "Message" })).toHaveCount(0);

  await page.unroute("**/api/owner");
  await page.getByRole("button", { name: "Try again" }).click();
  await expect(page.getByRole("textbox", { name: "Message" })).toBeVisible();
  await expect(page.getByText(sentence)).toHaveCount(0);
});

test("chat.71 a render crash shows the sentence and Try again, which renders the app again", async ({
  page,
  reef,
}) => {
  // A bot list that isn't a list makes the page throw while it renders.
  await page.route("**/api/bots/stream", (route) =>
    route.fulfill({ contentType: "text/event-stream", body: "event: bots\ndata: {}\n\n" }),
  );
  await page.goto(reef.url);
  await expect(page.getByText(sentence)).toBeVisible();
  await expect(page.getByRole("textbox", { name: "Message" })).toHaveCount(0);

  await page.unroute("**/api/bots/stream");
  await page.getByRole("button", { name: "Try again" }).click();
  await expect(page.getByRole("textbox", { name: "Message" })).toBeVisible();
  await expect(page.getByText(sentence)).toHaveCount(0);
});

test("chat.68 a failed first load in a chat that doesn't fill the window loads on Try again", async ({
  page,
  reef,
}) => {
  let down = true;
  await page.route(/messages\?before=/, (route) =>
    down
      ? route.fulfill({ status: 500, json: { error: "the history is down" } })
      : route.continue(),
  );
  await page.setViewportSize({ width: 1280, height: tall });
  await open(page, reef);
  const alert = log(page).getByRole("alert");
  await expect(alert).toHaveText(
    "Couldn't load older messages: Something went wrong in Reef. Try again.",
  );
  await expect(messages(page)).toHaveCount(40);

  down = false;
  await log(page).getByRole("button", { name: "Try again" }).click();
  await expect(messages(page)).toHaveCount(100);
  await expect(owner(page, "Question 001")).toBeInViewport();
  await expect(alert).toHaveCount(0);
});

test("chat.69 a send that fails after switching bots leaves its text and sentence in the composer", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const res = await page.request.post(reef.api("/api/bots"), { data: { name: "Scout" } });
  expect(res.status()).toBe(201);
  let fail = () => {};
  const held = new Promise<void>((resolve) => {
    fail = resolve;
  });
  let sent = () => {};
  const sending = new Promise<void>((resolve) => {
    sent = resolve;
  });
  await page.route("**/api/bots/*/messages", async (route) => {
    if (route.request().method() !== "POST") return route.fallback();
    sent();
    await held;
    await route.fulfill({ status: 500, json: { error: "database is locked" } });
  });
  const nav = page.getByRole("navigation", { name: "Bots" });
  await page.getByRole("textbox", { name: "Message Reef" }).fill("Ship 4.2 today");
  await page.getByRole("button", { name: "Send" }).click();
  await sending;
  await nav.getByRole("link", { name: /Scout/ }).click();
  await expect(page.getByRole("textbox", { name: "Message Scout" })).toBeVisible();
  fail();
  await page.waitForResponse((r) => r.url().includes("/messages") && r.status() === 500);

  await nav.getByRole("link", { name: /Reef/ }).click();
  await expect(page.getByRole("textbox", { name: "Message Reef" })).toHaveValue("Ship 4.2 today");
  await expect(page.getByRole("alert")).toHaveText("Something went wrong in Reef. Try again.");
});

// countRenders counts, through React's devtools hook, each time a message element is drawn again:
// an element whose props object changed since the last commit. No app code is added for it.
async function countRenders(page: Page) {
  await page.addInitScript(() => {
    const w = window as unknown as { __renders: string[] } & Record<string, unknown>;
    type Fiber = {
      tag: number;
      stateNode: unknown;
      memoizedProps: unknown;
      child: Fiber | null;
      sibling: Fiber | null;
    };
    const last = new WeakMap<Element, unknown>();
    w.__renders = [];
    const walk = (first: Fiber | null) => {
      for (let f = first; f; f = f.sibling) {
        const el = f.stateNode;
        if (f.tag === 5 && el instanceof Element && el.hasAttribute("data-from")) {
          if (last.has(el) && last.get(el) !== f.memoizedProps) w.__renders.push(el.textContent);
          last.set(el, f.memoizedProps);
        }
        walk(f.child);
      }
    };
    w.__REACT_DEVTOOLS_GLOBAL_HOOK__ = {
      supportsFiber: true,
      renderers: new Map(),
      inject: () => 1,
      onScheduleFiberRoot: () => {},
      onCommitFiberRoot: (_: number, root: { current: Fiber }) => walk(root.current),
      onPostCommitFiberRoot: () => {},
      onCommitFiberUnmount: () => {},
      checkDCE: () => {},
    };
  });
  type W = { __renders: string[] };
  return {
    reset: () => page.evaluate(() => ((window as unknown as W).__renders = [])),
    renders: () => page.evaluate(() => (window as unknown as W).__renders),
  };
}

const seeded = /^(Question|Answer) \d{3}$/;

test("chat.72 a status snapshot and another bot's change draw no unchanged message again", async ({
  page,
  reef,
}) => {
  const hook = await countRenders(page);
  await open(page, reef);
  const res = await page.request.post(reef.api("/api/bots"), { data: { name: "Scout" } });
  expect(res.status()).toBe(201);
  const scout = (await res.json()).id;
  const nav = page.getByRole("navigation", { name: "Bots" });
  await expect(nav).toContainText("Scout");
  await expect(messages(page)).toHaveCount(40);

  // The run's snapshots: the new message and the status line draw, no seeded message does.
  await hook.reset();
  await send(page, "anything urgent?");
  await expect(owner(page, "anything urgent?")).toBeVisible();
  await expect(bot(page, "Checking your notes…")).toBeVisible();
  await reef.answering(2);
  const run = await hook.renders();
  expect(run.filter((text) => seeded.test(text))).toEqual([]);
  expect(run).toContain("Checking your notes…");

  // Another bot's change draws nothing in the open chat, not even the status line.
  await hook.reset();
  const patch = await page.request.patch(reef.api(`/api/bots/${scout}`), {
    data: { name: "Scout 2" },
  });
  expect(patch.ok()).toBe(true);
  await expect(nav).toContainText("Scout 2");
  expect(await hook.renders()).toEqual([]);

  await hook.reset();
  await reef.release();
  await expect(bot(page, "Morning. Nothing urgent today.")).toBeVisible();
  expect((await hook.renders()).filter((text) => seeded.test(text))).toEqual([]);
});

const lost = "Reef lost its connection. Try again.";
const streams = /\/api\/bots\/(\d+\/)?stream$/;

test("chat.78 with the live connection down the window says so, and it opens once the connection is back", async ({
  page,
  reef,
}) => {
  await page.route(streams, (route) => route.fulfill({ status: 503 }));
  await page.goto(reef.url);
  await expect(page.getByText(lost)).toBeVisible();
  await expect(page.getByText(lost)).toHaveCount(1);
  await page.screenshot({ path: "test-results/connection-lost.png" });
  await page.unroute(streams);
  await page.getByRole("button", { name: "Try again" }).click();
  await expect(page.getByRole("textbox", { name: "Message" })).toBeVisible();
  await expect(page.getByText(lost)).toHaveCount(0);

  await page.route(/\/api\/bots\/\d+\/stream$/, (route) => route.fulfill({ status: 503 }));
  await page.reload();
  await expect(page.getByRole("log").getByText(lost)).toBeVisible();
  await page.unroute(/\/api\/bots\/\d+\/stream$/);
  await expect(page.getByText(lost)).toHaveCount(0, { timeout: 10_000 });
  await send(page, "hello");
  await expect(page.locator('[data-from="owner"]')).toHaveText("hello");
  await expect(bot(page, "Hi.")).toBeVisible();

  // Down once the messages had loaded: they stay, with the sentence above them. The first stream is
  // the snapshot as it is now, then ends; every one after it is refused.
  const snapshot = await page.evaluate(
    () =>
      new Promise<string>((resolve) => {
        const events = new EventSource(`/api/bots/${location.pathname.split("/")[2]}/stream`);
        events.addEventListener("snapshot", (e) => {
          events.close();
          resolve(e.data);
        });
      }),
  );
  let opened = 0;
  await page.route(/\/api\/bots\/\d+\/stream$/, (route) =>
    opened++ === 0
      ? route.fulfill({
          contentType: "text/event-stream",
          body: `event: snapshot\ndata: ${snapshot}\n\n`,
        })
      : route.fulfill({ status: 503 }),
  );
  await page.reload();
  const banner = page.getByRole("alert").filter({ hasText: lost });
  await expect(banner).toBeVisible({ timeout: 10_000 });
  await expect(bot(page, "Hi.")).toBeVisible();
  const above = await banner.boundingBox();
  expect((above?.y ?? Number.NaN) + (above?.height ?? 0)).toBeLessThanOrEqual(
    (await page.getByRole("log").boundingBox())?.y ?? 0,
  );
  await page.unroute(/\/api\/bots\/\d+\/stream$/);
  await page.getByRole("button", { name: "Try again" }).click();
  await expect(banner).toHaveCount(0);
});

test("chat.78 a slow first request shows a shape, not a blank window", async ({ page, reef }) => {
  let go = () => {};
  const held = new Promise<void>((done) => {
    go = done;
  });
  await page.route("**/api/owner", async (route) => {
    await held;
    await route.continue();
  });
  await page.goto(reef.url);
  await expect(page.getByRole("status", { name: "Opening Reef" })).toBeVisible();
  go();
  await expect(page.getByRole("textbox", { name: "Message" })).toBeVisible();
});

test("bots.38 a long name with no space is cut in the island and never widens the window", async ({
  page,
  reef,
}) => {
  await page.setViewportSize({ width: 1032, height: 744 });
  const name = "w".repeat(200);
  const made = await page.request.get(reef.url);
  expect(made.ok()).toBe(true);
  await page.request.post(reef.api("/api/bots"), { data: { name, look: "octopus" } });
  await page.goto(reef.url);
  await page.getByRole("navigation", { name: "Bots" }).getByRole("link", { name }).click();
  const island = page.getByRole("link", { name: `Open ${name}'s profile` });
  await expect(island).toBeVisible();
  const cut = await island.getByText(name, { exact: true }).evaluate((el) => {
    const { overflowX, textOverflow } = getComputedStyle(el);
    return [overflowX, textOverflow, el.scrollWidth > el.clientWidth];
  });
  expect(cut).toEqual(["hidden", "ellipsis", true]);
  const box = await page
    .locator("form")
    .filter({ has: page.locator("textarea") })
    .boundingBox();
  expect(box?.height).toBe(48);
  for (const button of ["Show side panel", "Hide side panel"]) {
    const toggle = page.getByRole("button", { name: button });
    const at = await island.boundingBox();
    expect((at?.x ?? 0) + (at?.width ?? 0)).toBeLessThanOrEqual(
      (await toggle.boundingBox())?.x ?? 0,
    );
    expect(
      await page
        .locator("body > div")
        .first()
        .evaluate((el) => el.scrollWidth),
    ).toBe(1032);
    await toggle.click();
  }
});

test("chat.79 a website link has its logo or a globe in place of the underline; a mail link does not", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const slack = log(page).getByRole("link", { name: "the deploy thread" });
  await expect(slack).toHaveAttribute("href", "https://acme.slack.com/archives/C1/p1");
  await expect(slack).toHaveAttribute("target", "_blank");
  await expect(slack.locator("svg")).toHaveCount(1);
  await expect(slack.locator("svg")).toHaveAttribute("viewBox", "0 0 54 54");
  await expect(slack).toHaveCSS("font-weight", "500");
  await expect(slack).toHaveCSS("text-decoration-line", "none");
  const other = log(page).getByRole("link", { name: "the docs" });
  await expect(other.locator("svg")).toHaveCount(1);
  await expect(other.locator("svg")).toHaveAttribute("viewBox", "0 0 24 24");
  await expect(other.locator("svg")).toHaveCSS("color", "rgb(126, 224, 164)");
  await expect(other).toHaveCSS("font-weight", "500");
  await expect(other).toHaveCSS("text-decoration-line", "none");
  const github = log(page).getByRole("link", { name: "the pull request" });
  await expect(github).toHaveAttribute("href", "https://github.com/acme/payments-api/pull/41");
  await expect(github).toHaveAttribute("target", "_blank");
  await expect(github.locator("svg")).toHaveCount(1);
  await expect(github.locator("svg")).toHaveAttribute("viewBox", "0 0 16 16");
  await expect(github).toHaveCSS("font-weight", "500");
  await expect(github).toHaveCSS("text-decoration-line", "none");
  const lookalike = log(page).getByRole("link", { name: "the mirror" });
  await expect(lookalike.locator("svg")).toHaveCount(1);
  await expect(lookalike.locator("svg")).toHaveAttribute("viewBox", "0 0 24 24");
  await expect(lookalike.locator("svg")).toHaveCSS("color", "rgb(126, 224, 164)");
  await expect(lookalike).toHaveCSS("font-weight", "500");
  await expect(lookalike).toHaveCSS("text-decoration-line", "none");
  const mail = log(page).getByRole("link", { name: "mail Sam" });
  await expect(mail.locator("svg")).toHaveCount(0);
  await expect(mail).toHaveCSS("text-decoration-line", "underline");
  // At some of these widths the link's first word starts a new line.
  const apart = await github.evaluate((el) => {
    const block = el.closest("p");
    const icon = el.querySelector("svg");
    if (!block || !icon) return ["no icon"];
    const word = document.createRange();
    word.selectNodeContents(el);
    word.setStartAfter(icon.parentElement ?? icon);
    const widths = [];
    for (let width = 120; width <= 480; width += 4) {
      block.style.width = `${width}px`;
      const text = word.getClientRects()[0];
      const at = icon.getBoundingClientRect();
      if (at.bottom < text.top || at.top > text.bottom || at.right > text.left) widths.push(width);
    }
    block.style.width = "";
    return widths;
  });
  expect(apart).toEqual([]);
  await page.screenshot({ path: "test-results/site-links.png" });
});

test("chat.80 a chat at its end stays there when it narrows, and the message box is as wide as the messages", async ({
  reef,
  browser,
}) => {
  // The shared Chromium hides its scrollbars; this one shows them, as a Mac with a mouse does.
  const withBars = await browser.browserType().launch({ ignoreDefaultArgs: ["--hide-scrollbars"] });
  const page = await withBars.newPage({ viewport: { width: 1032, height: 744 } });
  await open(page, reef);
  await atBottom(page);
  await page.getByRole("button", { name: "Show side panel" }).click();
  await expect(page.getByRole("complementary")).toBeVisible();
  await atBottom(page);
  await page.setViewportSize({ width: 900, height: 600 });
  await atBottom(page);

  const inset = (el: Element) => {
    const box = el.getBoundingClientRect();
    const main = el.closest("section")?.getBoundingClientRect();
    return [box.left - (main?.left ?? 0), (main?.right ?? 0) - box.right];
  };
  const answer = await bot(page, "A long answer").evaluate(inset);
  const asked = await owner(page, "What happened?").evaluate(inset);
  const form = await page
    .locator("form")
    .filter({ has: page.locator("textarea") })
    .evaluate(inset);
  expect(form[0]).toBeCloseTo(answer[0], 0);
  expect(form[1]).toBeCloseTo(asked[1], 0);

  await scrollUp(page, 200);
  await page.setViewportSize({ width: 860, height: 600 });
  await expect(page.getByRole("button", { name: "Go to the newest message" })).toBeVisible();
  await withBars.close();
});

test("chat.80 a scroll in the same moment as a resize counts: at the end it stays there, scrolled up it is left", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await atBottom(page);
  const newest = page.getByRole("button", { name: "Go to the newest message" });
  // One task moves the log and changes its size, so the scroll event comes with the messages already
  // rewrapped and the resize not yet handled.
  const scrollAndSize = async (by: number, width: number) => {
    await log(page).evaluate(
      (el, { by, width }) => {
        el.scrollTop += by;
        document.body.style.width = `${width}px`;
      },
      { by, width },
    );
    // Two frames: the scroll event and the resize are handled in the first.
    await page.evaluate(
      () => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done))),
    );
  };
  await scrollAndSize(-1, 700);
  await atBottom(page);
  await expect(newest).toBeHidden();

  await scrollAndSize(-400, 640);
  await expect(newest).toBeVisible();
  expect(await fromBottom(page)).toBeGreaterThan(300);

  await scrollAndSize(100_000, 600);
  await atBottom(page);
  await expect(newest).toBeHidden();
});

test("chat.81 switching bots with the side panel open moves the message box and the panel in no frame", async ({
  reef,
  browser,
}) => {
  const withBars = await browser.browserType().launch({ ignoreDefaultArgs: ["--hide-scrollbars"] });
  const page = await withBars.newPage({ viewport: { width: 1280, height: 800 } });
  await open(page, reef);
  await page.request.post(reef.api("/api/bots"), { data: { name: "Scout" } });
  const nav = page.getByRole("navigation", { name: "Bots" });
  await page.getByRole("button", { name: "Show side panel" }).click();
  await nav.getByRole("link", { name: /Scout/ }).click();
  await expect(page.getByRole("complementary", { name: "Scout's work" })).toBeVisible();
  await page.waitForTimeout(600);
  const frames = page.evaluate(
    () =>
      new Promise<{ path: string; box: string; panel: string }[]>((done) => {
        const seen: { path: string; box: string; panel: string }[] = [];
        const across = (el: Element | null | undefined) => {
          const r = el?.getBoundingClientRect();
          return r ? `${r.left} ${r.width}` : "none";
        };
        const until = performance.now() + 3000;
        const step = () => {
          seen.push({
            path: location.pathname,
            box: across(document.querySelector("form:has(textarea)")),
            panel: across(document.querySelector('aside[aria-label$="work"]')),
          });
          if (performance.now() < until) requestAnimationFrame(step);
          else done(seen);
        };
        step();
      }),
  );
  for (const name of [/Reef/, /Scout/, /Reef/, /Scout/]) {
    await nav.getByRole("link", { name }).click();
    await page.waitForTimeout(400);
  }
  const seen = await frames;
  expect(new Set(seen.map((f) => f.path)).size).toBe(2);
  expect([...new Set(seen.map((f) => f.box))]).toHaveLength(1);
  expect([...new Set(seen.map((f) => f.panel))]).toHaveLength(1);
  await withBars.close();
});
