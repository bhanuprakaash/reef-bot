import type { Page } from "@playwright/test";
import { expect, type Reef, test } from "./fixtures";

// The replies are scripted in backend/e2e/ui_test.go. reef.answering(n) waits until model call n has
// begun its reply: on a busy machine the engine alone can take longer to start than an expect waits.
const writing = "Draft posts and messages for me";
const jobs = [
  "Brief me every morning on Slack and GitHub",
  "Watch a topic on the web for me",
  "Fix bugs and review pull requests",
  writing,
  "Just chat, no setup",
];

// openNewBot makes a bot with no persona, Scout unless named, and opens its chat.
async function openNewBot(page: Page, reef: Reef, name = "Scout") {
  await page.goto(reef.url);
  await expect(page.getByText("Sam")).toBeVisible();
  const res = await page.request.post(reef.api("/api/bots"), { data: { name } });
  expect(res.status()).toBe(201);
  await page.goto(reef.api(`/bots/${(await res.json()).id}`));
}

const log = (page: Page) => page.getByRole("log", { name: "Messages" });

const firstQuestion = (page: Page) => page.getByRole("region", { name: "First question" });
const job = (page: Page, name: string) => firstQuestion(page).getByRole("button", { name });

test("setup.41 a new bot's chat opens with the greeting and the first question, from its top in a short window", async ({
  page,
  reef,
}) => {
  await openNewBot(page, reef);
  const q = firstQuestion(page);
  await expect(log(page).locator("[data-from]")).toHaveText("Hi, I'm Scout.");
  await expect(q.getByRole("heading", { name: "What should I do for you?" })).toBeVisible();
  await expect(q.locator("button[aria-pressed]")).toHaveText(
    jobs.map((name, i) => `${i + 1}${name}`),
  );
  await expect(q.getByRole("textbox", { name: "Something else" })).toBeVisible();
  for (const name of ["Back", "Skip", "Next"]) {
    await expect(q.getByRole("button", { name })).toHaveCount(0);
  }
  await page.screenshot({ path: "test-results/setup-first-question.png" });

  await page.setViewportSize({ width: 720, height: 460 });
  await page.reload();
  await expect(q.getByRole("heading")).toBeInViewport({ ratio: 1 });
  await expect(q.getByRole("textbox", { name: "Something else" })).not.toBeInViewport();
  await page.screenshot({ path: "test-results/setup-first-question-short.png" });
});

test("setup.42 a click on a job sends its words once, number keys and Something else answer too, and a failed send can go again", async ({
  page,
  reef,
}) => {
  await openNewBot(page, reef);
  const sent = sends(page);
  await page.route("**/api/bots/*/messages", async (route) => {
    if (route.request().method() !== "POST") return route.fallback();
    await route.fulfill({ status: 500, json: { error: "database is locked" } });
  });
  await page.setViewportSize({ width: 720, height: 460 });
  await job(page, writing).click();
  const problem = firstQuestion(page).getByRole("alert");
  await expect(problem).toHaveText("Something went wrong in Reef. Try again.");
  await expect(problem).toBeInViewport({ ratio: 1 });
  await page.unroute("**/api/bots/*/messages");
  await job(page, writing).dblclick();
  await expect(owner(page)).toHaveText(writing);
  await expect(firstQuestion(page)).toHaveCount(0);
  await reef.answering(1);
  await expect(log(page)).toContainText("What do you write most?");
  expect(sent.map((s) => s.text)).toEqual([writing, writing]);

  await openNewBot(page, reef, "Ada");
  await expect(firstQuestion(page)).toBeVisible();
  await page.keyboard.press("5");
  await expect(job(page, "Just chat, no setup")).toHaveAttribute("aria-pressed", "true");
  await expect(owner(page)).toHaveCount(0);
  await page.keyboard.press("Enter");
  await expect(owner(page)).toHaveText("Just chat, no setup");
  await expect(log(page)).toContainText("Sure.");

  await openNewBot(page, reef, "Kit");
  await firstQuestion(page).getByRole("textbox", { name: "Something else" }).fill("Plan my trips");
  await expect(firstQuestion(page).getByRole("button", { name: "Next" })).toBeEnabled();
  await page.keyboard.press("Enter");
  await expect(owner(page)).toHaveText("Plan my trips");
  await expect(log(page)).toContainText("Where to?");
});

const ink = "rgb(237, 237, 237)";
const card = (page: Page, n: number) => page.getByRole("region", { name: `Question ${n}` });
const answered = (page: Page) => page.locator('[data-setup-question="answered"]');
const owner = (page: Page) => log(page).locator('[data-from="owner"]');

test("setup.43 the first question shows until the bot asks a setup question or the owner sends, then stays gone", async ({
  page,
  reef,
}) => {
  test.setTimeout(60_000); // two engine starts, each slow on a busy machine
  await openNewBot(page, reef);
  await page.reload();
  await expect(firstQuestion(page)).toBeVisible();

  await reef.hook("ask");
  await page.reload();
  await expect(card(page, 1)).toBeVisible();
  await expect(owner(page)).toHaveCount(0);
  await expect(firstQuestion(page)).toHaveCount(0);

  await card(page, 1)
    .getByRole("button", { name: /Emails/ })
    .click();
  await card(page, 1).getByRole("button", { name: "Next" }).click();
  await expect(owner(page)).toHaveText("Emails");
  await expect(answered(page)).toHaveCount(1);
  await reef.answering(1);
  await expect(log(page)).toContainText("Got it.");
  await expect(firstQuestion(page)).toHaveCount(0);
  await page.reload();
  await expect(answered(page)).toHaveCount(1);
  await expect(firstQuestion(page)).toHaveCount(0);

  await openNewBot(page, reef, "Ada");
  await job(page, writing).click();
  await reef.answering(2);
  await expect(log(page)).toContainText("Got it.");
  await page.reload();
  await expect(log(page)).toContainText("Got it.");
  await expect(firstQuestion(page)).toHaveCount(0);
});

test("setup.44 an ask shows as a setup question under the bot's message, also after a reload", async ({
  page,
  reef,
}) => {
  await openNewBot(page, reef);
  await job(page, writing).click();
  for (const reload of [false, true]) {
    if (reload) await page.reload();
    const q = card(page, 1);
    await expect(q).toBeVisible();
    await expect(q.getByRole("heading", { name: "What do you write most?" })).toBeVisible();
    await expect(q).not.toContainText("1 of 3");
    await expect(q).toContainText("Pick one");
    const options = q.locator("button[aria-pressed]");
    await expect(options).toHaveCount(3);
    for (const [i, name] of ["Emails", "Slack replies", "Docs"].entries()) {
      await expect(options.nth(i)).toHaveText(`${i + 1}${name}`);
    }
    await expect(q.getByRole("textbox", { name: "Something else" })).toBeVisible();
    await expect(q.getByRole("button", { name: "Back" })).toBeDisabled();
    await expect(q.getByRole("button", { name: "Skip" })).toBeEnabled();
    await expect(q.getByRole("button", { name: "Next" })).toBeDisabled();
    await expect(page.getByPlaceholder("Or type your answer")).toBeVisible();
  }
  await page.screenshot({ path: "test-results/setup-question.png" });
});

test("setup.20 while a setup question is open, keys typed in a dialog stay in it: no option is picked, nothing is sent", async ({
  page,
  reef,
}) => {
  await openNewBot(page, reef);
  await job(page, writing).click();
  await expect(card(page, 1)).toBeVisible();

  // Keys typed in a dialog are the dialog's: a digit in an empty box types, Enter adds a line.
  await page.getByRole("button", { name: "Show side panel" }).click();
  await page
    .getByRole("complementary", { name: "Scout's work" })
    .getByRole("button", { name: "New routine", exact: true })
    .click();
  const what = page.getByRole("dialog").getByRole("textbox", { name: "What to do" });
  await what.click();
  await page.keyboard.press("2");
  await page.keyboard.press("Enter");
  await expect(what).toHaveValue("2\n");
  await page.keyboard.press("Escape");
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(card(page, 1).locator('button[aria-pressed="true"]')).toHaveCount(0);
  await expect(owner(page)).toHaveCount(1);
});

test("setup.12 an option and Next send its words and fold the question; number keys and Enter do the same", async ({
  page,
  reef,
}) => {
  await openNewBot(page, reef);
  await job(page, writing).click();
  const q1 = card(page, 1);
  await q1.getByRole("button", { name: /Slack replies/ }).click();
  const picked = q1.getByRole("button", { name: /Slack replies/ });
  await expect(picked).toHaveAttribute("aria-pressed", "true");
  await expect(picked).toHaveCSS("border-color", ink);
  await q1.getByRole("button", { name: "Next" }).click();
  await expect(owner(page).last()).toHaveText("Slack replies");
  await expect(card(page, 1)).toHaveCount(0);
  await expect(answered(page)).toHaveCount(1);
  await expect(answered(page)).toContainText("What do you write most?");
  await expect(answered(page)).toContainText("Slack replies");
  const change = answered(page).getByRole("button", { name: "Change" });
  await expect(change).toBeVisible();
  await expect(change).toHaveCSS("height", "28px");
  await expect(change).toHaveCSS("font-size", "13px");
  await expect(change).toHaveCSS("color", "rgb(163, 163, 168)");

  const q2 = card(page, 2);
  await expect(q2).toBeVisible();
  const composer = page.getByPlaceholder("Or type your answer");
  await composer.click();
  await page.keyboard.press("1");
  await expect(composer).toHaveValue("");
  await expect(q2.getByRole("button", { name: /Short and warm/ })).toHaveAttribute(
    "aria-pressed",
    "true",
  );
  await expect(q2.getByRole("button", { name: /Short and warm/ })).toHaveCSS("border-color", ink);
  await expect(q2.getByRole("button", { name: /Short and warm/ })).toHaveCSS(
    "background-color",
    "rgb(44, 44, 44)",
  );
  await page.screenshot({ path: "test-results/setup-question-picked.png" });
  await page.keyboard.press("Enter");
  await expect(owner(page).last()).toHaveText("Short and warm");
  await expect(answered(page)).toHaveCount(2);

  const q3 = card(page, 3);
  await expect(q3).toBeVisible();
  await page.evaluate(() => (document.activeElement as HTMLElement | null)?.blur());
  await page.keyboard.press("3");
  await expect(q3.getByRole("button", { name: /Only when something is due/ })).toHaveAttribute(
    "aria-pressed",
    "true",
  );
  await expect(owner(page)).toHaveCount(3);
});

test("setup.13 Something else sends the typed words, Skip sends Skip, the composer answers too", async ({
  page,
  reef,
}) => {
  await openNewBot(page, reef);
  await job(page, writing).click();
  await card(page, 1).getByRole("textbox", { name: "Something else" }).fill("Weekly digests");
  await card(page, 1).getByRole("button", { name: "Next" }).click();
  await expect(owner(page).last()).toHaveText("Weekly digests");
  await expect(answered(page).first()).toContainText("Weekly digests");

  await card(page, 2).getByRole("button", { name: "Skip" }).click();
  await expect(owner(page).last()).toHaveText("Skip");
  await expect(answered(page)).toHaveCount(2);

  await expect(card(page, 3)).toBeVisible();
  const composer = page.getByPlaceholder("Or type your answer");
  await composer.fill("Only on Fridays");
  await composer.press("Enter");
  await expect(owner(page).last()).toHaveText("Only on Fridays");
  await expect(answered(page)).toHaveCount(3);
  await expect(answered(page).last()).toContainText("Only on Fridays");
  await expect(page.getByRole("heading", { name: "Anything else?" })).toBeVisible();
});

test("setup.14 Change and Back reopen a question; Next sends the new answer", async ({
  page,
  reef,
}) => {
  await openNewBot(page, reef);
  await job(page, writing).click();
  await card(page, 1)
    .getByRole("button", { name: /Emails/ })
    .click();
  await card(page, 1).getByRole("button", { name: "Next" }).click();
  await expect(card(page, 2)).toBeVisible();

  await card(page, 2).getByRole("button", { name: "Back" }).click();
  const q1 = card(page, 1);
  await expect(q1).toBeVisible();
  await expect(card(page, 2)).toHaveCount(0);
  await expect(q1.getByRole("button", { name: /Emails/ })).toHaveAttribute("aria-pressed", "true");
  await q1.getByRole("button", { name: /Docs/ }).click();
  await q1.getByRole("button", { name: "Next" }).click();
  await expect(owner(page).last()).toHaveText("Docs");
  await expect(answered(page).first()).toContainText("Docs");
  await expect(card(page, 3)).toBeVisible();

  await answered(page).first().getByRole("button", { name: "Change" }).click();
  await expect(card(page, 1)).toBeVisible();
  await expect(card(page, 3)).toHaveCount(0);
  await card(page, 1)
    .getByRole("button", { name: /Slack replies/ })
    .click();
  await card(page, 1).getByRole("button", { name: "Next" }).click();
  await expect(owner(page).last()).toHaveText("Slack replies");
  await expect(card(page, 1)).toHaveCount(0);
  await expect(answered(page).first()).toContainText("Slack replies");
  const more = card(page, 3);
  await expect(more.getByRole("heading", { name: "Anything else?" })).toBeVisible();

  // Back, then the answer typed in the composer: it answers the reopened question, not the newest.
  await more.getByRole("button", { name: "Back" }).click();
  await expect(page.getByRole("heading", { name: "How often should I remind you?" })).toBeVisible();
  await page.getByRole("textbox", { name: "Message" }).fill("Only on Fridays");
  await page.getByRole("button", { name: "Send" }).click();
  await expect(owner(page).last()).toHaveText("Only on Fridays");
  await expect(answered(page).filter({ hasText: "How often should I remind you?" })).toContainText(
    "Only on Fridays",
  );
  await expect(answered(page).filter({ hasText: "Only on Fridays" })).toHaveCount(1);
  await expect(page.getByRole("heading", { name: "Is that all?" })).toBeVisible();
});

test("setup.21 a reopened setup question stays open while an older page loads, and the next message answers it", async ({
  page,
  reef,
}) => {
  await page.goto(reef.url);
  await expect(answered(page)).toContainText("Question 025");
  await answered(page).getByRole("button", { name: "Change" }).click();
  const q = card(page, 1);
  await expect(q).toBeVisible();

  await log(page).evaluate(
    (el) =>
      new Promise<void>((done) => {
        el.addEventListener("scroll", () => done(), { once: true });
        el.scrollTop = 0;
      }),
  );
  await expect(log(page).locator("[data-from]")).toHaveCount(50);
  await expect(q).toBeVisible();

  await q.getByRole("button", { name: /Docs/ }).click();
  await q.getByRole("button", { name: "Next" }).click();
  await expect(owner(page).last()).toHaveText("Docs");
  await expect(q).toHaveCount(0);
  await expect(answered(page)).toHaveCount(1);
  await expect(answered(page)).toContainText("Docs");
  await expect(log(page)).toContainText("Got it.");
});

test("setup.22 a setup answer whose send fails after switching bots is picked again with its sentence", async ({
  page,
  reef,
}) => {
  await openNewBot(page, reef);
  await job(page, writing).click();
  const q = card(page, 1);
  await expect(q).toBeVisible();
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
  await q.getByRole("button", { name: /Docs/ }).click();
  await q.getByRole("button", { name: "Next" }).click();
  await sending;
  const nav = page.getByRole("navigation", { name: "Bots" });
  await nav.getByRole("link", { name: /Reef/ }).click();
  await expect(page.getByRole("textbox", { name: "Message Reef" })).toBeVisible();
  fail();
  await page.waitForResponse((r) => r.url().includes("/messages") && r.status() === 500);

  await nav.getByRole("link", { name: /Scout/ }).click();
  await expect(q.getByRole("button", { name: /Docs/ })).toHaveAttribute("aria-pressed", "true");
  await expect(q.getByRole("alert")).toHaveText("Something went wrong in Reef. Try again.");

  // Taken once: opened again, the question shows no old failure.
  await page.unroute("**/api/bots/*/messages");
  await nav.getByRole("link", { name: /Reef/ }).click();
  await expect(page.getByRole("textbox", { name: "Message Reef" })).toBeVisible();
  await nav.getByRole("link", { name: /Scout/ }).click();
  await expect(q).toBeVisible();
  await expect(q.getByRole("alert")).toHaveCount(0);
  await q.getByRole("button", { name: /Emails/ }).click();
  await q.getByRole("button", { name: "Next" }).click();
  await expect(owner(page).last()).toHaveText("Emails");
  await expect(log(page)).toContainText("Noted.");
});

test("setup.27 number keys pick an option after one was clicked, and Enter sends the last picked", async ({
  page,
  reef,
}) => {
  await openNewBot(page, reef);
  await job(page, writing).click();
  const options = card(page, 1).locator("button[aria-pressed]");
  await options.nth(0).click();
  const second = (await options.nth(1).locator("span").nth(1).textContent()) ?? "";
  await page.keyboard.press("2");
  await expect(options.nth(1)).toHaveAttribute("aria-pressed", "true");
  await expect(options.nth(0)).toHaveAttribute("aria-pressed", "false");
  await page.keyboard.press("Enter");
  await expect(owner(page).last()).toHaveText(second);
  await expect(answered(page)).toHaveCount(1);
  await expect(card(page, 2)).toBeVisible();
});

test("setup.28 a bot waiting on a setup question shows the question as its line in the sidebar", async ({
  page,
  reef,
}) => {
  await openNewBot(page, reef);
  await job(page, writing).click();
  await expect(card(page, 1)).toBeVisible();
  const row = page
    .getByRole("navigation", { name: "Bots" })
    .getByRole("link")
    .filter({ hasText: /^Scout/ });
  await expect(row).toContainText("What do you write most?");
  await page.screenshot({ path: "test-results/setup-sidebar-line.png" });
});

const sends = (page: Page) => {
  const bodies: { text: string; question?: number }[] = [];
  page.on("request", (r) => {
    if (r.method() === "POST" && r.url().endsWith("/messages")) bodies.push(r.postDataJSON());
  });
  return bodies;
};

test("setup.29 Skip on a question gone back to shows the open one again, with no run, also after a reload", async ({
  page,
  reef,
}) => {
  await openNewBot(page, reef);
  await job(page, writing).click();
  await card(page, 1)
    .getByRole("button", { name: /Emails/ })
    .click();
  await card(page, 1).getByRole("button", { name: "Next" }).click();
  await expect(card(page, 2)).toBeVisible();
  const sent = sends(page);
  await card(page, 2).getByRole("button", { name: "Back" }).click();
  await card(page, 1).getByRole("button", { name: "Skip" }).click();
  // The app's own first question is the oldest the bot asked. The model has no reply left to give.
  const first = answered(page).filter({ hasText: "What do you write most?" });
  await expect.poll(() => sent.map((s) => [s.text, s.question])).toEqual([["Skip", 1]]);
  const row = page
    .getByRole("navigation", { name: "Bots" })
    .getByRole("link")
    .filter({ hasText: /^Scout/ });
  for (const reload of [false, true]) {
    if (reload) await page.reload();
    await expect(first).toContainText("Skip");
    await expect(card(page, 2).getByRole("heading")).toHaveText("How should you sound?");
    await expect(page.locator("[data-setup-question]")).toHaveCount(2);
    await expect(row).toContainText("How should you sound?");
    await expect(row.getByRole("img", { name: "Needs you" })).toBeVisible();
    await expect(page.getByRole("button", { name: "Stop" })).toHaveCount(0);
  }
});

test("setup.30 answering a question as it was answered sends nothing, also after the brief and a reload", async ({
  page,
  reef,
}) => {
  await openNewBot(page, reef);
  await job(page, writing).click();
  await card(page, 1)
    .getByRole("button", { name: /Emails/ })
    .click();
  await card(page, 1).getByRole("button", { name: "Next" }).click();
  await card(page, 2).getByRole("button", { name: "Skip" }).click();
  await expect(log(page)).toContainText("You draft Sam's emails. Right?");
  const sent = sends(page);
  const change = (question: string) =>
    answered(page).filter({ hasText: question }).getByRole("button", { name: "Change" }).click();
  for (const reload of [false, true]) {
    if (reload) await page.reload();
    for (let press = 0; press < 3; press++) {
      await change("How should you sound?");
      await card(page, 2).getByRole("button", { name: "Skip" }).click();
      await expect(card(page, 2)).toHaveCount(0);
      await expect(answered(page)).toHaveCount(2);
    }
    await change("What do you write most?");
    await card(page, 1).getByRole("button", { name: "Next" }).click();
    await expect(answered(page)).toHaveCount(2);
  }
  expect(sent).toEqual([]);
  await expect(owner(page)).toHaveText([writing, "Emails", "Skip"]);
});

test("setup.31 a setup question takes no answer while the bot works, and one whose answer was stopped opens again, also after Change", async ({
  page,
  reef,
}) => {
  await openNewBot(page, reef);
  await job(page, writing).click();
  await card(page, 1).getByRole("button", { name: "Skip" }).click();
  // The app's third model call: the first two asked the question.
  await reef.answering(3);
  await expect(answered(page).getByRole("button", { name: "Change" })).toBeDisabled();
  await page.getByRole("button", { name: "Stop" }).click();
  const skip = card(page, 1).getByRole("button", { name: "Skip" });
  const next = card(page, 1).getByRole("button", { name: "Next" });
  await expect(skip).toBeEnabled();
  await expect(answered(page)).toHaveCount(0);

  // Reopened, it stays on screen, taking no answer, while a run about something else works.
  await card(page, 1)
    .getByRole("button", { name: /Emails/ })
    .click();
  await next.click();
  await expect(log(page)).toContainText("Noted.");
  await answered(page).getByRole("button", { name: "Change" }).click();
  // Sent elsewhere: text typed here would answer the question.
  const bot = new URL(page.url()).pathname.split("/")[2];
  await page.request.post(reef.api(`/api/bots/${bot}/messages`), {
    data: { id: "elsewhere", text: "One moment" },
  });
  await reef.answering(5);
  await card(page, 1).getByRole("button", { name: /Docs/ }).click();
  await expect(skip).toBeDisabled();
  await expect(next).toBeDisabled();
  const sent = sends(page);
  await page.keyboard.press("Enter");
  await page.waitForTimeout(300);
  expect(sent).toEqual([]);
  await page.getByRole("button", { name: "Stop" }).click();

  // The answer whose run was stopped is not taken for sent, though an earlier one was.
  await next.click();
  await reef.answering(6);
  await expect(card(page, 1)).toHaveCount(0);
  await page.getByRole("button", { name: "Stop" }).click();
  await expect(next).toBeEnabled();
  await expect(answered(page)).toHaveCount(0);
});

const lacks = (page: Page) => page.getByRole("list", { name: "What this job needs" });
const turnOn = (page: Page, name: string) => page.getByRole("button", { name: `Turn on ${name}` });

test("setup.38 the job's card has Turn on for each source the job uses that is off, also after Set while that job is the bot's", async ({
  page,
  reef,
}) => {
  await openNewBot(page, reef);
  const bot = reef.api(`/api${new URL(page.url()).pathname}`);
  const settings = async () => {
    const id = Number(bot.split("/").at(-1));
    const bots = await (await page.request.get(reef.api("/api/bots"))).json();
    return bots.find((b: { id: number }) => b.id === id);
  };
  await page.getByRole("textbox", { name: "Message" }).fill("Write my weekly update.");
  await page.getByRole("button", { name: "Send" }).click();
  const card = page.locator('[data-card][data-state="pending"]');
  await expect(card.getByRole("listitem")).toHaveText([
    /^Slack is off/,
    /^Coding is off/,
    /^Web search is off/,
  ]);
  await page.screenshot({ path: "test-results/setup-needs.png" });

  await turnOn(page, "Slack").click();
  await expect(card.getByRole("listitem")).toHaveCount(2);
  expect((await settings()).connections).toEqual(["slack"]);
  await turnOn(page, "Coding").click();
  await expect(card.getByRole("listitem")).toHaveText([/^Web search is off/]);
  expect((await settings()).coding).toBe("explore");

  await card.getByRole("button", { name: "Set", exact: true }).click();
  await expect(page.getByText("Job and voice set")).toBeVisible();
  await expect(log(page)).toContainText("Here's a first draft.");
  await expect(lacks(page).getByRole("listitem")).toHaveText([/^Web search is off/]);
  await page.screenshot({ path: "test-results/setup-needs-set.png" });
  await turnOn(page, "Web search").click();
  await expect(lacks(page)).toHaveCount(0);
  expect((await settings()).web).toBe(true);

  await page.request.patch(bot, { data: { web: false } });
  await expect(turnOn(page, "Web search")).toBeEnabled();
  await page.request.patch(bot, { data: { persona: "You plan Sam's week." } });
  await expect(lacks(page)).toHaveCount(0);
});

test("setup.40 a source with no working sign-in has no Turn on: the card says to sign in first, Open Settings opens Connections, and once signed in Turn on is there", async ({
  page,
  reef,
}) => {
  await openNewBot(page, reef);
  await page.getByRole("textbox", { name: "Message" }).fill("Write my weekly update.");
  await page.getByRole("button", { name: "Send" }).click();
  await expect(lacks(page)).toContainText("Slack is off. Sign in first, then turn it on here.");
  await expect(turnOn(page, "Slack")).toHaveCount(0);
  await page.screenshot({ path: "test-results/setup-needs-signed-out.png" });
  await lacks(page).getByRole("button", { name: "Open Settings" }).click();
  const slack = page
    .getByRole("dialog", { name: "Settings" })
    .getByRole("region", { name: "Slack" });
  await slack.getByRole("button", { name: "Connect Slack" }).click();
  await slack.getByRole("textbox", { name: "Client ID" }).fill("1111111111.2222222222");
  await slack.getByRole("button", { name: "Connect", exact: true }).click();
  const link = slack.getByRole("link", { name: "Page didn't open?" });
  await page.request.get((await link.getAttribute("href")) ?? "");
  await expect(slack.getByText("Signed in to Example")).toBeVisible();
  await page.keyboard.press("Escape");
  await turnOn(page, "Slack").click();
  await expect(lacks(page)).toHaveCount(0);
});

test("setup.45 when the sign-ins can't be loaded, the card says so and has Open Settings, not a dead Turn on", async ({
  page,
  reef,
}) => {
  await page.route("**/api/connections", (route) => route.fulfill({ status: 500, body: "down" }));
  await openNewBot(page, reef);
  await page.getByRole("textbox", { name: "Message" }).fill("Write my weekly update.");
  await page.getByRole("button", { name: "Send" }).click();
  await expect(lacks(page)).toContainText("Couldn't check the Slack sign-in", {
    timeout: 20_000, // the app asks four times first
  });
  await expect(turnOn(page, "Slack")).toHaveCount(0);
  await expect(turnOn(page, "Coding")).toBeEnabled();
  await page.screenshot({ path: "test-results/setup-needs-unchecked.png" });
  await page.unroute("**/api/connections");
  await lacks(page).getByRole("button", { name: "Open Settings" }).click();
  await expect(page.getByRole("dialog", { name: "Settings" })).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(turnOn(page, "Slack")).toBeEnabled();
});
