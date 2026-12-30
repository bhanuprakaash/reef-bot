import type { Locator, Page } from "@playwright/test";
import { expect, type Reef, test } from "./fixtures";

// backend/e2e/ui_test.go scripts each flow (owner named Sam, the seeded Reef bot
// open) and backend/e2e/ui_jobs_test.go the jobs it starts. Each message the flow sends
// makes the bot start the next job, whatever the message says, and say "On it: <goal>."; when the
// job ends the bot says the wake line. A repo's folder is named for it. reef.release()
// lets a held job end; reef.hook() runs the flow's hook; reef.answering(n) waits until model call
// n has begun its reply. A code job takes six model calls up to its wake (start, "On it", commit,
// report, verdict, wake), an explore or research job four, and one that reads Slack first one more.
//   jobs.57: "Fix the payments retry backoff" in payments-api; the bot ends with
//     "Your retry fix is **done**."; then an explore job and a research job, each ending with its own
//     "Your … is **done**."
//   jobs.58: "Fix the flaky timer test" in payments-api ends with "The timer test is fixed."; then
//     "Job A", "Job B" and "Job C" make a Bash call and work until the session ends, and "Job D" and
//     "Job E" are queued behind them. reef.hook(state) with state done|failed|needs_input|stuck|stopped has the
//     first job read as that state, with the checks, verdict, PR, cost and runs a job in it leaves.
//   jobs.111: as jobs.85, but reef.hook() has the job read as one with a PR whose last run was not pushed.
//   jobs.117: as jobs.85, but reef.hook() gives the job a report written in Markdown.
//   jobs.116: "Research A" and "Research B" work until the session ends; "Research C" is queued.
//   jobs.107: "Fix the payments retry backoff" in payments-api leaves the folder site and ends with "Your
//     retry fix is done.", one model call more than a code job's six. reef.hook() has it read as
//     followed up, its second run having left trace.log.
//   jobs.85: "Fix the payments retry backoff" in payments-api ends with "Your retry fix is done.";
//     reef.hook() has it read as a failed job whose report says success and whose error says its check
//     exited 1.
//   settings.18: no jobs; the repos payments-api and billing are saved in its fixture.
//   jobs.45: no jobs; the bot answers "Hi." then "Hi again."
test.use({ viewport: { width: 1280, height: 1200 } });

const crab = { name: "The Reef agent's crab" };
const usd = { codeUSD: 5, exploreUSD: 2, researchUSD: 1, verifierUSD: 2 };
const sameModel = "Checks the work needs a different model than Does the work.";

async function open(page: Page, reef: Reef) {
  await page.goto(reef.url);
  await expect(page.getByRole("textbox", { name: "Message" })).toBeVisible();
}

async function botId(page: Page, reef: Reef): Promise<number> {
  const bots: { id: number; name: string }[] = await (
    await page.request.get(reef.api("/api/bots"))
  ).json();
  return bots.filter((b) => b.name === "Reef")[0].id;
}

async function allowCoding(page: Page, reef: Reef) {
  const res = await page.request.patch(reef.api(`/api/bots/${await botId(page, reef)}`), {
    data: { coding: "code" },
  });
  expect(res.status()).toBe(200);
}

async function allowWeb(page: Page, reef: Reef) {
  const res = await page.request.patch(reef.api(`/api/bots/${await botId(page, reef)}`), {
    data: { web: true },
  });
  expect(res.status()).toBe(200);
}

async function send(page: Page, text: string) {
  await page.getByRole("textbox", { name: "Message" }).fill(text);
  await page.getByRole("button", { name: "Send" }).click();
}

const bot = (page: Page, text: string) =>
  page.locator('[data-from="bot"]').filter({ hasText: text });

// startJob has the bot start the job whose goal it says and, when the job ends, say the wake line in
// its model call. The wake comes after the job's and the verifier's claude runs, so the wait for it
// starts once that call has begun.
async function startJob(page: Page, reef: Reef, goal: string, wake?: [line: string, call: number]) {
  await send(page, `Please do this: ${goal}`);
  // claude starts before the bot can answer, which takes over 10 s on a busy machine.
  await expect(bot(page, `On it: ${goal}.`)).toBeVisible({ timeout: 60_000 });
  if (wake) {
    await reef.answering(wake[1]);
    await expect(bot(page, wake[0])).toBeVisible();
  }
}

const panel = (page: Page) => page.getByRole("complementary", { name: "Reef's work" });
const jobRegion = (page: Page) => panel(page).getByRole("region", { name: /^Job j[0-9a-f]{6}$/ });

async function settings(page: Page): Promise<Locator> {
  await page.getByRole("button", { name: "Settings" }).click();
  const dialog = page.getByRole("dialog", { name: "Settings" });
  await dialog.getByRole("button", { name: "Reef agent" }).click();
  await expect(dialog.getByRole("heading", { name: "Reef agent", level: 2 })).toBeVisible();
  return dialog;
}

async function coding(page: Page, reef: Reef) {
  return (await page.request.get(reef.api("/api/coding"))).json();
}

test("jobs.57 a job-end reply carries a badge with the job's goal, its state and the crab, which opens the job in the side panel", async ({
  page,
  reef,
}) => {
  test.setTimeout(300_000); // three jobs one after another, each slow on a busy machine
  await open(page, reef);
  await allowCoding(page, reef);
  await startJob(page, reef, "Fix the payments retry backoff", ["Your retry fix is done.", 6]);

  const reply = bot(page, "Your retry fix is done.");
  await expect(reply.locator("strong")).toHaveText("done");
  const badge = reply.getByRole("button", {
    name: "Open job Fix the payments retry backoff, done",
  });
  await expect(badge).toHaveText("Fix the payments retry backoff· done");
  await expect(badge.getByRole("img", crab)).toBeVisible();

  await expect(panel(page)).toBeHidden();
  await badge.click();
  const detail = jobRegion(page);
  await expect(detail.getByText("Fix the payments retry backoff")).toBeVisible();
  await expect(detail.getByRole("img", crab)).toBeVisible();
  await page.screenshot({ path: "test-results/jobs-badge.png" });

  await allowWeb(page, reef);
  for (const [goal, wake, call] of [
    ["Explore the payments retry code", "Your exploring is done.", 10],
    ["Research retry backoff advice", "Your research is done.", 14],
  ] as const) {
    await startJob(page, reef, goal, [wake, call]);
    const other = bot(page, wake).getByRole("button", { name: `Open job ${goal}, done` });
    await expect(other).toHaveText(`${goal}· done`);
    await expect(other.getByRole("img", crab)).toBeVisible();
  }

  await reef.hook();
  await page.reload();
  for (const name of ["coding", "explore", "research"]) {
    await expect(page.getByRole("button", { name: `Open job ${name} job, done` })).toBeVisible();
  }
});

test("jobs.107 a job open in the side panel lists each run's files not saved, with Show in Finder", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await allowCoding(page, reef);
  await startJob(page, reef, "Fix the payments retry backoff", ["Your retry fix is done.", 7]);

  const badge = bot(page, "Your retry fix is done.").getByRole("button", {
    name: "Open job Fix the payments retry backoff, done",
  });
  await badge.click();
  const detail = jobRegion(page);
  await expect(detail.getByText("Not saved", { exact: true })).toBeVisible();
  await expect(detail.getByText("site", { exact: true })).toBeVisible();
  const show = detail.getByRole("button", { name: "Show in Finder" });
  await Promise.all([page.waitForResponse(/\/not-saved\/1\/show$/), show.click()]);
  await expect(detail.getByRole("alert")).toBeHidden();
  await page.screenshot({ path: "test-results/jobs-not-saved.png" });

  await reef.hook();
  await page.reload();
  await expect(badge).toBeVisible();
  if (await detail.isHidden()) await badge.click();
  await expect(detail.getByText("Not saved · run 2", { exact: true })).toBeVisible();
  await expect(detail.getByText("Not saved · run 1", { exact: true })).toBeVisible();
  await expect(detail.getByText("trace.log", { exact: true })).toBeVisible();
  await expect(show).toHaveCount(2);
  await Promise.all([page.waitForResponse(/\/not-saved\/2\/show$/), show.first().click()]);
});

async function centreX(loc: Locator): Promise<number> {
  const box = await loc.boundingBox();
  return box ? box.x + box.width / 2 : Number.NaN;
}
const column = (page: Page) => page.getByRole("log", { name: "Messages" }).locator("> div");

test("jobs.63 a job's badge sits centred above its reply, as a brief's does, in the bot's own colour", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await allowCoding(page, reef);
  await startJob(page, reef, "Fix the payments retry backoff", ["Your retry fix is done.", 6]);

  const badge = bot(page, "Your retry fix is done.").getByRole("button", {
    name: "Open job Fix the payments retry backoff, done",
  });
  expect(Math.abs((await centreX(badge)) - (await centreX(column(page))))).toBeLessThan(1);
  const [colour, own] = await badge.evaluate((el) => [
    getComputedStyle(el).color,
    getComputedStyle(el).getPropertyValue("--bot").trim(),
  ]);
  const hex = (rgb: string) =>
    `#${(rgb.match(/\d+/g) ?? []).map((n) => Number(n).toString(16).padStart(2, "0")).join("")}`;
  expect(hex(colour)).toBe(own.toLowerCase());
  expect(colour).not.toBe("rgb(217, 119, 87)");
  await page.screenshot({ path: "test-results/jobs-badge-centred.png" });
});

test("jobs.61 a job card names its kind with the crab and Start, and Start starts the job", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await allowCoding(page, reef);
  await send(page, "Please do this: Fix the payments retry backoff");
  const card = page.locator("article[data-card]");
  await expect(card).toContainText("Fix the payments retry backoff");
  await expect(card.getByText("Code job", { exact: true })).toBeVisible();
  await expect(card.getByRole("img", crab)).toBeVisible();
  await expect(card.getByRole("button")).toHaveText(["Start", "Discard"]);
  await page.screenshot({ path: "test-results/jobs-card.png" });

  await card.getByRole("button", { name: "Start" }).click();
  await reef.answering(7);
  await expect(bot(page, "The retry fix is done.")).toBeVisible();
  const ended = page.locator('[data-card][data-state="done"]');
  await expect(ended).toHaveText("Started: Fix the payments retry backoff");
  await expect(
    bot(page, "The retry fix is done.").getByRole("button", {
      name: "Open job Fix the payments retry backoff, done",
    }),
  ).toBeVisible();

  await allowWeb(page, reef);
  await send(page, "Please do this: Research retry backoff advice");
  const pending = page.locator('article[data-card][data-state="pending"]');
  await expect(pending).toContainText("Research retry backoff advice");
  await expect(pending.getByText("Research job", { exact: true })).toBeVisible();
  await expect(pending.getByRole("img", crab)).toBeVisible();
  await expect(pending.getByRole("button")).toHaveText(["Start", "Discard"]);
  await pending.getByRole("button", { name: "Discard" }).click();
  await expect(page.locator('[data-card][data-state="discarded"]')).toHaveText("Discarded");
  await expect(ended).toHaveCount(1);
});

test("jobs.62 a follow-up card says it continues its research job, with Send", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const cards = page.locator('article[data-card][data-state="pending"]');
  await expect(cards).toHaveCount(2);
  const [pending, code] = [cards.first(), cards.last()];
  await expect(pending.getByText("More work for a research job", { exact: true })).toBeVisible();
  await expect(code.getByText("More work for a coding job", { exact: true })).toBeVisible();
  const goal = pending.getByText(/^Find the cheapest fares/);
  const oneLine = (await code.getByText("Fix the retry").boundingBox())?.height ?? 0;
  expect((await goal.boundingBox())?.height).toBeCloseTo(2 * oneLine, 0);
  await expect(pending.getByRole("img", crab)).toBeVisible();
  await expect(pending).toContainText("Not sent yet");
  await expect(pending.getByRole("button")).toHaveText(["Send", "Discard"]);

  const sent = page.locator('[data-card][data-state="done"]');
  await expect(sent).toHaveText(["Sent to the research job", /^Sent to: Find the cheapest fares/]);
  expect((await sent.last().boundingBox())?.height).toBeLessThanOrEqual(36);
  const failed = page.locator('[data-card][data-state="failed"]');
  await expect(failed).toContainText("send more once it runs.");
  const why = failed.getByText(/^Not done — /);
  expect(await why.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true);

  await pending.getByRole("button", { name: "Discard" }).click();
  await expect(page.locator('[data-card][data-state="discarded"]')).toHaveText("Discarded");
});

const colours = {
  running: "rgb(79, 179, 232)",
  done: "rgb(126, 224, 164)",
  needs: "rgb(245, 199, 106)",
  failed: "rgb(241, 154, 157)",
  label: "rgb(163, 163, 168)",
};

test("jobs.58 a job open in the side panel shows its state: queued with how many ahead, needs your answer, failed, stuck, stopped or done, with the crab still; Stop stops a queued or running job, and there is no push card", async ({
  page,
  reef,
}) => {
  test.setTimeout(120_000);
  await page.setViewportSize({ width: 1440, height: 900 });
  await open(page, reef);
  await allowCoding(page, reef);
  const goal = "Fix the flaky timer test";
  await startJob(page, reef, goal, ["The timer test is fixed.", 6]);
  for (const g of ["Job A", "Job B", "Job C", "Job D", "Job E"]) await startJob(page, reef, g);

  const side = panel(page);
  const section = (name: string) => side.getByRole("region", { name, exact: true });
  const openPanel = async () => {
    await page.getByRole("button", { name: "Show side panel" }).click();
    await expect(side).toBeVisible();
  };
  const crabStill = async () => {
    const mark = jobRegion(page).getByRole("img", crab);
    await expect(mark).toBeVisible();
    for (const el of await mark
      .locator("xpath=ancestor-or-self::* | descendant-or-self::*")
      .all()) {
      await expect(el).toHaveCSS("animation-name", "none");
    }
  };
  const noPush = async () => {
    await expect(jobRegion(page).getByRole("button", { name: /push|approve/i })).toHaveCount(0);
    await expect(page.locator("[data-card]")).toHaveCount(0);
  };

  // Queued: the queue is global, so a job's place is how many queued jobs start before it.
  await openPanel();
  await section("Up next")
    .getByRole("button", { name: /^Job E/ })
    .click();
  let job = jobRegion(page);
  await expect(job.getByText("Job E", { exact: true })).toBeVisible();
  const queued = job.getByText("Queued · 1 ahead", { exact: true });
  await expect(queued).toHaveCSS("color", colours.label);
  await expect(
    job.getByText("Starts when a slot frees: at most 3 code jobs run at once."),
  ).toBeVisible();
  await expect(job.getByText("payments-api · code · Sonnet", { exact: true })).toBeVisible();
  await crabStill();
  await noPush();
  await page.screenshot({ path: "test-results/jobs-queued.png" });

  // Stopping the job ahead moves it up; both stop while queued, and nothing starts in their place.
  await job.getByRole("button", { name: "Reef", exact: true }).click();
  await section("Up next")
    .getByRole("button", { name: /^Job D/ })
    .click();
  await expect(job.getByText("Queued · next", { exact: true })).toBeVisible();
  await job.getByRole("button", { name: "Stop job" }).click();
  await expect(job.getByText("Stopped by you", { exact: true })).toBeVisible();
  await expect(job.getByRole("button", { name: "Stop job" })).toBeHidden();
  await job.getByRole("button", { name: "Reef", exact: true }).click();
  await section("Up next")
    .getByRole("button", { name: /^Job E/ })
    .click();
  await expect(job.getByText("Queued · next", { exact: true })).toBeVisible();
  await job.getByRole("button", { name: "Stop job" }).click();
  await expect(job.getByText("Stopped by you", { exact: true })).toBeVisible();
  await job.getByRole("button", { name: "Reef", exact: true }).click();

  // Running: the step it is on, and Stop.
  await reef.answering(22); // each running job is held in its report call, so stopping it leaves no reply unasked
  await section("Now")
    .getByRole("button", { name: /^Open job Job A/ })
    .click();
  await expect(job.getByText(/^Running · /)).toHaveCSS("color", colours.running);
  await expect(job.getByText(/^Bash /)).toBeVisible();
  await expect(job.getByRole("button", { name: "Stop job" })).toBeVisible();
  await crabStill();
  await noPush();
  await page.screenshot({ path: "test-results/jobs-running.png" });
  await job.getByRole("button", { name: "Stop job" }).click();
  await expect(job.getByText("Stopped by you", { exact: true })).toBeVisible();
  await job.getByRole("button", { name: "Reef", exact: true }).click();
  for (const g of ["Job B", "Job C"]) {
    await section("Now")
      .getByRole("button", { name: `Stop job ${g}` })
      .click();
  }
  await expect(section("Now")).toHaveCount(0);

  const ended = [
    {
      state: "done",
      line: "Done in 6 min",
      colour: colours.done,
      has: [
        ["make test · exit 0", colours.done],
        ["pass", colours.done],
        ["Draft PR #41"],
        ["6 min · $0.42 · 1 run"],
        ["Waits on the fake clock instead of sleeping; 212 tests pass."],
      ],
      links: 1,
    },
    {
      state: "failed",
      line: "Failed · checks",
      colour: colours.failed,
      has: [
        ["make test · exit 1", colours.failed],
        ["fail", colours.failed],
        ["12 min · $0.84 · 1 run"],
        ["No report from the job (stopped by its checks). Last activity: Ran make test."],
      ],
      links: 0,
    },
    {
      state: "needs_input",
      line: "Needs your answer",
      colour: colours.needs,
      has: [
        ["Which retry limit should I use: 3 like the queue, or 5 like the docs say?"],
        ["Answer in the chat; the job picks up from here."],
      ],
      links: 0,
    },
    {
      state: "stuck",
      line: "Stuck · stopped when it went quiet",
      colour: colours.needs,
      has: [
        ["41 min · $1.92 · 2 runs"],
        [
          "No report from the job (stuck). Last activity: Read importer/legacy.go. This run took 41 min.",
        ],
      ],
      links: 0,
    },
    {
      state: "stopped",
      line: "Stopped by you",
      colour: colours.label,
      has: [
        ["2 min · $0.11 · 1 run"],
        ["Ask again in the chat to start a new one."],
        ["No report from the job (the owner stopped it). Last activity: Ran make test."],
      ],
      links: 0,
    },
  ];
  for (const e of ended) {
    await reef.hook(e.state);
    await page.reload();
    await openPanel();
    await side.getByRole("button", { name: /^View all jobs/ }).click();
    await section("All jobs").getByRole("button").filter({ hasText: goal }).click();
    job = jobRegion(page);
    await expect(job.getByText(goal, { exact: true })).toBeVisible();
    await expect(job.getByText(e.line, { exact: true })).toHaveCSS("color", e.colour);
    for (const [text, colour] of e.has) {
      const line = job.getByText(text, { exact: true });
      await expect(line).toBeVisible();
      if (colour) await expect(line).toHaveCSS("color", colour);
    }
    await expect(job.getByRole("link")).toHaveCount(e.links);
    await expect(job.getByRole("button", { name: "Stop job" })).toBeHidden();
    await crabStill();
    await noPush();
    await page.screenshot({ path: `test-results/jobs-${e.state}.png` });
  }
  await reef.hook("done");
  await page.reload();
  await openPanel();
  await side.getByRole("button", { name: /^View all jobs/ }).click();
  await section("All jobs").getByRole("button").filter({ hasText: goal }).click();
  await expect(jobRegion(page).getByRole("link")).toHaveAttribute(
    "href",
    "https://github.com/acme/payments-api/pull/41",
  );
});

test("jobs.111 a job that was not pushed as Coding is off says so in the side panel, beside the PR an earlier run opened", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await allowCoding(page, reef);
  await startJob(page, reef, "Fix the payments retry backoff", ["Your retry fix is done.", 6]);
  await reef.hook("unpushed");
  await page.reload();
  await page.getByRole("button", { name: /^Open job / }).click();
  await expect(jobRegion(page).getByText("Draft PR #41", { exact: true })).toBeVisible();
  await expect(
    jobRegion(page).getByText("not pushed: Coding is off for this bot", { exact: true }),
  ).toBeVisible();
});

test("jobs.116 a queued research job's panel names the limit of its own kind", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await allowWeb(page, reef);
  for (const g of ["Research A", "Research B", "Research C"]) await startJob(page, reef, g);

  await page.getByRole("button", { name: "Show side panel" }).click();
  await panel(page)
    .getByRole("region", { name: "Up next", exact: true })
    .getByRole("button", { name: /^Research C/ })
    .click();
  await expect(
    jobRegion(page).getByText(
      "Starts when a slot frees: at most 2 explore and research jobs run at once.",
    ),
  ).toBeVisible();
});

test("jobs.117 a job's report shows in the side panel as formatted text, with its line breaks kept, no image and no raw HTML", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await allowCoding(page, reef);
  await startJob(page, reef, "Fix the payments retry backoff", ["Your retry fix is done.", 6]);
  await reef.hook("markdown");
  await page.reload();
  await page.getByRole("button", { name: /^Open job / }).click();

  const job = jobRegion(page);
  await expect(job.getByRole("heading", { name: "Status", exact: true })).toBeVisible();
  await expect(job.getByRole("code").filter({ hasText: "retry.go" })).toBeVisible();
  await expect(job.getByRole("strong")).toHaveText("double");
  const items = job.getByRole("listitem");
  await expect(items.filter({ hasText: "go test" })).toHaveJSProperty(
    "innerText",
    "go test passes\nin 3 s",
  );
  await expect(items.filter({ hasText: "tests" }).getByRole("checkbox")).toBeChecked();
  await expect(items.filter({ hasText: "docs" }).getByRole("checkbox")).not.toBeChecked();
  await expect(job.getByRole("cell", { name: "2 s", exact: true })).toBeVisible();
  // A table wider than the panel scrolls; its words are never cut in two to make it fit.
  const heads = await job.getByRole("columnheader").all();
  expect(heads).toHaveLength(4);
  for (const head of heads) expect((await head.boundingBox())?.height).toBeLessThan(45);
  await expect(job.getByRole("link", { name: "the notes" })).toHaveAttribute(
    "href",
    "https://example.com/notes",
  );
  await expect(job.getByRole("paragraph").filter({ hasText: "Retries in" })).toHaveJSProperty(
    "innerText",
    "Retries in retry.go now double.\nThe cap is 30 s.\nNo jitter.",
  );
  await expect(job.locator("img, b")).toHaveCount(0);
  await expect(job).not.toContainText(/##|\*\*|`/);
  await page.screenshot({ path: "test-results/jobs-report.png" });
});

test("jobs.85 a job that failed its checks shows why in the side panel, beside the report it wrote", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await allowCoding(page, reef);
  const goal = "Fix the payments retry backoff";
  await startJob(page, reef, goal, ["Your retry fix is done.", 6]);

  await reef.hook("failed");
  await page.reload();
  await page.getByRole("button", { name: "Show side panel" }).click();
  await panel(page)
    .getByRole("button", { name: /^View all jobs/ })
    .click();
  await panel(page)
    .getByRole("region", { name: "All jobs", exact: true })
    .getByRole("button")
    .filter({ hasText: goal })
    .click();
  const job = jobRegion(page);
  const why = job.getByText('check "make test" exited 1; verifier verdict fail', { exact: true });
  await expect(why).toBeVisible();
  await expect(why).toHaveCSS("color", colours.failed);
  await expect(job.getByText("Backoff now doubles up to 30 s; 212 tests pass.")).toBeVisible();
  await page.screenshot({ path: "test-results/jobs-failed-why.png" });
});

test("settings.18 Reef agent shows the crab, sets the job and verifier models refusing the same one, and lists the repos one line each, each removed from its menu", async ({
  page,
  reef,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await open(page, reef);

  const dialog = await settings(page);
  await expect(dialog.getByRole("img", crab)).toBeVisible();
  const job = dialog.getByRole("radiogroup", { name: "Job model" });
  const verifier = dialog.getByRole("radiogroup", { name: "Verifier model" });
  await expect(dialog.getByText("Does the work", { exact: true })).toBeVisible();
  await expect(dialog.getByText("Checks the work", { exact: true })).toBeVisible();
  await expect(job.getByRole("radio", { name: "Sonnet" })).toBeChecked();
  await expect(verifier.getByRole("radio", { name: "Opus" })).toBeChecked();
  await page.screenshot({ path: "test-results/settings-coding-agent.png" });

  await job.getByRole("radio", { name: "Opus" }).click();
  await expect(dialog.getByRole("alert")).toHaveText(sameModel);
  await expect(job.getByRole("radio", { name: "Sonnet" })).toBeChecked();
  expect(await coding(page, reef)).toEqual({ ...usd, jobModel: "sonnet", verifierModel: "opus" });
  await page.screenshot({ path: "test-results/settings-coding-agent-refused.png" });

  await verifier.getByRole("radio", { name: "Haiku" }).click();
  await expect(verifier.getByRole("radio", { name: "Haiku" })).toBeChecked();
  await job.getByRole("radio", { name: "Opus" }).click();
  await expect(job.getByRole("radio", { name: "Opus" })).toBeChecked();
  await expect(dialog.getByRole("alert")).toBeHidden();
  expect(await coding(page, reef)).toEqual({ ...usd, jobModel: "opus", verifierModel: "haiku" });

  const repos: { name: string; path: string }[] = await (
    await page.request.get(reef.api("/api/repos"))
  ).json();
  expect(repos.map((r) => r.name).sort()).toEqual(["billing", "payments-api"]);
  const lines = dialog.getByRole("listitem");
  await expect(lines).toHaveCount(2);
  for (const r of repos) {
    const line = lines.filter({ hasText: r.name });
    await expect(line).toContainText(r.path);
    expect((await line.boundingBox())?.height).toBeLessThan(48);
    await expect(line.getByText(r.path, { exact: true })).toHaveCSS("font-family", /Mono/);
  }
  for (const gone of [/limit/i, /joins the list/, /Jobs can't reach/]) {
    await expect(dialog.getByText(gone)).toHaveCount(0);
  }

  await dialog.getByRole("button", { name: "More for billing" }).click();
  await page.screenshot({ path: "test-results/settings-coding-agent-menu.png" });
  await expect(dialog.getByRole("menuitem", { name: "Remove" })).toHaveCSS(
    "color",
    "rgb(241, 154, 157)",
  );
  await dialog.getByRole("menuitem", { name: "Remove" }).click();
  await expect(lines).toHaveCount(1);
  await expect(dialog.getByRole("button", { name: "More for billing" })).toBeHidden();
  await dialog.getByRole("button", { name: "More for payments-api" }).click();
  await dialog.getByRole("menuitem", { name: "Remove" }).click();
  await expect(dialog.getByText("No repos yet")).toBeVisible();
  expect(await (await page.request.get(reef.api("/api/repos"))).json()).toEqual([]);
  await page.screenshot({ path: "test-results/settings-coding-agent-empty.png" });
});

test("jobs.45 Profile's Coding choice saves and changes the bot's tools from its next run", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await send(page, "hello");
  await expect(bot(page, "Hi.")).toBeVisible();

  await page.getByRole("link", { name: "Open Reef's profile" }).click();
  const profile = page.getByRole("tabpanel");
  const choice = profile.getByRole("radiogroup", { name: "Coding" });
  await expect(choice.getByRole("radio", { name: "Off" })).toBeChecked();
  const pushes = profile.getByText("Finished work is pushed as a draft PR without asking you.");
  await expect(pushes).toHaveCount(0);
  await choice.getByRole("radio", { name: "Code and explore" }).click();
  await expect(choice.getByRole("radio", { name: "Code and explore" })).toBeChecked();
  await expect(pushes).toBeVisible();
  await page.screenshot({ path: "test-results/profile-coding.png" });
  await page.reload();
  await expect(page.getByRole("radio", { name: "Code and explore" })).toBeChecked();
  await page.getByRole("link", { name: "Back to chat" }).click();

  await send(page, "hello again");
  await expect(bot(page, "Hi again.")).toBeVisible();
});
