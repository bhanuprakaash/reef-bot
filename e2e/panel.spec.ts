import type { Page } from "@playwright/test";
import { expect, type Reef, test } from "./fixtures";

// backend/e2e/ui_test.go scripts each flow (owner named Sam, the seeded Reef bot
// open) and backend/e2e/ui_jobs_test.go the jobs it starts. Each message the flow sends
// makes the bot start the next job, whatever the message says, and say "On it: <goal>."; when a job
// ends the bot says the wake line. reef.release() lets a held reply go on; reef.hook() runs
// the flow's hook.
//   panel.1: the model script of chat.28: the bot reads a note ("Checking your notes…"), then its
//     reply "Morning. Nothing urgent today." is held until reef.release().
//   panel.2: no model.
//   panel.3: "Job one" and "Job two" in payments-api end with "<goal> is done."; "Job three" works
//     until stopped, after a Bash call; it is model call 16, after six calls for each of the others. reef.hook() gives the newest job a verdict, checks and a pull
//     request while no job works, and checks that an engine works while one does.
//   jobs.82: no model; the fixture seeds 130 ended explore jobs, "Seeded job 001" to "Seeded job 130".
//   panel.5: call 1 is a tool call mcp__timers__schedule_followup, input {"name":"check-ravi","at":<48
//     hours ahead>,"prompt":"Did Ravi reply?"}, and call 2 the text "Follow-up's set.". Then "Job A",
//     "Job B" and "Job C" make a Bash call and work until the session ends; "Job D" is queued behind
//     them.
//   timers.76: two tool calls mcp__timers__schedule_followup, "near" 2 days and "far" 21 days ahead,
//     then the text "Both are set.".
//   panel.7: no model; the fixture leaves a follow-up "check-priya" as a rate limit does, due and
//     waiting an hour to run.
test.use({ viewport: { width: 1280, height: 1000 } });

const crab = { name: "The Reef agent's crab" };
const profileUrl = /\/bots\/\d+\/profile$/;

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

async function makeRoutine(
  page: Page,
  reef: Reef,
  name: string,
  schedule: string,
  paused: boolean,
) {
  const res = await page.request.post(reef.api(`/api/bots/${await botId(page, reef)}/timers`), {
    data: { name, schedule, prompt: "Read #eng since the last brief.", paused },
  });
  expect(res.status()).toBe(201);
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
  await expect(bot(page, `On it: ${goal}.`)).toBeVisible();
  if (wake) {
    await reef.answering(wake[1]);
    await expect(bot(page, wake[0])).toBeVisible();
  }
}

const panel = (page: Page) => page.getByRole("complementary", { name: "Reef's work" });
const section = (page: Page, name: string) =>
  panel(page).getByRole("region", { name, exact: true });
const job = (page: Page) => panel(page).getByRole("region", { name: /^Job j[0-9a-f]{6}$/ });

async function openPanel(page: Page) {
  await page.getByRole("button", { name: "Show side panel" }).click();
  await expect(panel(page)).toBeVisible();
}

test("panel.1 the panel button opens the side panel, 320 px with no tabs, and no status line under the name while the bot runs", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await send(page, "anything urgent?");
  await expect(bot(page, "Checking your notes…")).toBeVisible();

  await openPanel(page);
  expect(Math.round((await panel(page).boundingBox())?.width ?? 0)).toBe(320);
  await expect(panel(page).getByRole("tablist")).toHaveCount(0);
  const header = panel(page).getByRole("link", { name: "Reef, view profile" });
  await expect(header).toContainText("View profile");
  await expect(section(page, "Routines")).toBeVisible();
  await expect(section(page, "Up next")).toBeVisible();
  await expect(section(page, "Now")).toHaveCount(0);
  const down = [header, section(page, "Routines"), section(page, "Up next")];
  await expect
    .poll(async () => {
      const tops = await Promise.all(down.map(async (el) => (await el.boundingBox())?.y ?? -1));
      return tops.every((top, i) => top >= 0 && (i === 0 || top > tops[i - 1]));
    })
    .toBe(true);
  await expect(header.getByRole("img", { name: /, working$/ })).toBeVisible();
  await expect(panel(page).getByRole("status")).toHaveCount(0);
  await expect(panel(page)).not.toContainText("Checking your notes");
  await expect(panel(page)).not.toContainText("Working");
  await page.screenshot({ path: "test-results/panel-running.png" });

  await reef.release();
  await expect(bot(page, "Morning. Nothing urgent today.")).toBeVisible();
  await expect(panel(page)).not.toContainText("Morning");
});

test("panel.2 the side panel's header opens the profile page, and the + beside Routines the routine dialog", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await openPanel(page);
  await panel(page).getByRole("button", { name: "New routine", exact: true }).click();
  const dialog = page.getByRole("dialog", { name: "New routine" });
  await expect(dialog).toBeVisible();
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(dialog).toHaveCount(0);

  await panel(page).getByRole("link", { name: "Reef, view profile" }).click();
  await expect(page).toHaveURL(profileUrl);
});

test("panel.3 Now shows a running job with a turning ring, its title, its step, its repo and time, and Stop; View all jobs lists every job newest first and a row opens it", async ({
  page,
  reef,
}) => {
  test.setTimeout(120_000);
  await open(page, reef);
  await allowCoding(page, reef);
  await expect(section(page, "Now")).toHaveCount(0);
  for (const [goal, call] of [
    ["Job one", 6],
    ["Job two", 12],
  ] as const) {
    await startJob(page, reef, goal, [`${goal} is done.`, call]);
  }
  await reef.hook();
  await startJob(page, reef, "Job three");
  await reef.answering(16);

  await openPanel(page);
  const now = section(page, "Now");
  await expect(now.getByText("Job three", { exact: true })).toBeVisible();
  await expect(now.getByText(/^Bash echo hi > a\.txt/)).toBeVisible();
  await expect(now.locator(".font-mono")).toHaveText(/^echo hi > a\.txt/);
  await expect(now.getByText("payments-api · code", { exact: true })).toBeVisible();
  await expect(now.getByText(/^\d+ (s|min)$/)).toBeVisible();
  await expect(now.locator("svg").first()).toHaveCSS("color", "rgb(79, 179, 232)");
  await expect(now.getByRole("button", { name: "Stop job Job three" })).toBeVisible();
  await expect(panel(page).getByRole("button", { name: "View all jobs (3) →" })).toBeVisible();
  await page.screenshot({ path: "test-results/panel-now.png" });
  await reef.hook();

  await panel(page).getByRole("button", { name: "View all jobs (3) →" }).click();
  const all = section(page, "All jobs");
  const listed = all.getByRole("button").filter({ hasText: /· code ·/ });
  await expect(listed).toHaveCount(3);
  for (const [i, goal] of ["Job three", "Job two", "Job one"].entries()) {
    await expect(listed.nth(i)).toContainText(goal);
  }
  await page.screenshot({ path: "test-results/panel-jobs.png" });

  await listed.nth(1).click();
  const detail = job(page);
  await expect(detail.getByText("Job two", { exact: true })).toBeVisible();
  await expect(detail.getByText(/^Done in /)).toBeVisible();
  await expect(detail.getByText("payments-api · code")).toBeVisible();
  await expect(detail.getByRole("heading", { name: "Status", exact: true })).toBeVisible();
  await expect(detail.getByText("Added a.txt.")).toBeVisible();
  await expect(detail.getByText("pass", { exact: true })).toBeVisible();
  await expect(detail.getByText("npm test")).toBeVisible();
  await expect(detail.getByText("npm run lint")).toBeVisible();
  await expect(detail.getByText("exit 0")).toHaveCount(2);
  await expect(detail.getByRole("link")).toHaveAttribute(
    "href",
    "https://github.com/acme/payments-api/pull/41",
  );
  await expect(detail.getByRole("img", crab)).toBeVisible();
  await expect(detail.getByRole("button", { name: "Stop job" })).toBeHidden();
  await page.screenshot({ path: "test-results/panel-job.png" });

  await detail.getByRole("button", { name: "Reef", exact: true }).click();
  await expect(all).toBeVisible();
  await all.getByRole("button", { name: "Reef", exact: true }).click();
  await expect(now).toBeVisible();

  await now.getByRole("button", { name: "Stop job Job three" }).click();
  await expect(now).toHaveCount(0);
  await panel(page).getByRole("button", { name: "View all jobs (3) →" }).click();
  await expect(all.getByRole("button").filter({ hasText: "Job three" })).toContainText("stopped");
  await all.getByRole("button").filter({ hasText: "Job three" }).click();
  await expect(job(page).getByText("No report from the job (the owner stopped it)")).toBeVisible();
  await expect(job(page).getByRole("button", { name: "Stop job" })).toBeHidden();
});

test("jobs.82 View all jobs counts every job and pages through GET /api/bots/{bot}/jobs; a job the snapshot lacks opens", async ({
  page,
  reef,
}) => {
  const asked: string[] = [];
  page.on("request", (r) => {
    if (/\/api\/bots\/\d+\/jobs\?/.test(r.url()))
      asked.push(new URL(r.url()).searchParams.get("before") ?? "");
  });
  await open(page, reef);
  await openPanel(page);
  await panel(page).getByRole("button", { name: "View all jobs (130) →" }).click();
  const all = section(page, "All jobs");
  const listed = all.getByRole("button").filter({ hasText: "Seeded job" });
  await expect(listed).toHaveCount(50);
  await expect(listed.first()).toContainText("Seeded job 130");
  await expect(listed.last()).toContainText("Seeded job 081");
  expect(asked).toEqual([""]);

  await all.getByRole("button", { name: "Show more" }).click();
  await expect(listed).toHaveCount(100);
  await all.getByRole("button", { name: "Show more" }).click();
  await expect(listed).toHaveCount(130);
  await expect(listed.last()).toContainText("Seeded job 001");
  await expect(all.getByRole("button", { name: "Show more" })).toHaveCount(0);
  expect(asked).toEqual(["", "j000081", "j000031"]);

  await listed.last().click();
  await expect(job(page).getByText("Seeded job 001", { exact: true })).toBeVisible();
  await expect(job(page).getByText(/^Done in /)).toBeVisible();
});

test("panel.5 Up next lists queued jobs and follow-ups; a job opens, a follow-up's menu cancels it, and none says Nothing scheduled", async ({
  page,
  reef,
}) => {
  test.setTimeout(120_000);
  await open(page, reef);
  await allowCoding(page, reef);
  await makeRoutine(page, reef, "Morning brief", "weekdays 08:30", false);
  await makeRoutine(page, reef, "Evening wrap-up", "daily 18:00", true);
  await send(page, "Check on Ravi in two days");
  await expect(bot(page, "Follow-up's set.")).toBeVisible();
  for (const goal of ["Job A", "Job B", "Job C", "Job D"]) await startJob(page, reef, goal);
  await openPanel(page);

  const next = section(page, "Up next");
  await expect(next.getByRole("button", { name: /^Job D/ })).toContainText("Queued");
  await expect(next.getByText("check-ravi", { exact: true })).toBeVisible();
  await expect(next.getByText(/^(today|Mon|Tue|Wed|Thu|Fri|Sat|Sun) \d{1,2}:\d{2}$/)).toBeVisible();
  await expect(section(page, "Now").getByRole("button", { name: /^Open job/ })).toHaveCount(3);
  await expect(section(page, "Now").locator(".font-mono")).toHaveCount(3);
  await page.screenshot({ path: "test-results/panel-up-next.png" });

  await next.getByRole("button", { name: /^Job D/ }).click();
  await expect(job(page).getByText(/^Queued · /)).toBeVisible();
  await job(page).getByRole("button", { name: "Reef", exact: true }).click();

  await next.getByText("check-ravi", { exact: true }).hover();
  await next.getByRole("button", { name: "More for check-ravi" }).click();
  await page.screenshot({ path: "test-results/panel-followup-menu.png" });
  await next.getByRole("menuitem", { name: "Cancel follow-up" }).click();
  await expect(next.getByText("check-ravi", { exact: true })).toHaveCount(0);
  // The follow-up's own card stays the only one.
  await expect(page.locator("[data-card]")).toHaveCount(1);

  await next.getByRole("button", { name: /^Job D/ }).click();
  await job(page).getByRole("button", { name: "Stop job" }).click();
  await expect(job(page).getByText("Stopped by you", { exact: true })).toBeVisible();
  await job(page).getByRole("button", { name: "Reef", exact: true }).click();
  await expect(next).toContainText(
    "Nothing scheduled. Ask Reef in the chat to remind you of something.",
  );

  await reef.answering(16); // each running job is held in its report call, so stopping it leaves no reply unasked
  const stops = section(page, "Now").getByRole("button", { name: /^Stop job/ });
  for (let n = 3; n > 0; n--) {
    await expect(stops).toHaveCount(n);
    await stops.first().click();
  }
  await expect(section(page, "Now")).toHaveCount(0);
});

test("panel.7 Up next keeps a follow-up that is due and waits its turn, and its menu cancels it", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await openPanel(page);
  const next = section(page, "Up next");
  await expect(next.getByText("Due", { exact: true })).toBeVisible();
  await next.getByText("check-priya", { exact: true }).hover();
  await next.getByRole("button", { name: "More for check-priya" }).click();
  await next.getByRole("menuitem", { name: "Cancel follow-up" }).click();
  await expect(next).toContainText("Nothing scheduled.");
});

test("timers.76 a follow-up 6 days off or more shows its date, in its card's line and in Up next", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await send(page, "Check on both, in two days and in three weeks");
  await expect(bot(page, "Both are set.")).toBeVisible();
  await openPanel(page);
  const next = section(page, "Up next");
  const near = /(Mon|Tue|Wed|Thu|Fri|Sat|Sun) \d{1,2}:\d{2}/;
  const far = /(Mon|Tue|Wed|Thu|Fri|Sat|Sun), [A-Z][a-z]{2} \d{1,2} \d{1,2}:\d{2}/;
  await expect(next).toHaveText(new RegExp(`near${near.source}[^]*far${far.source}`));
  for (const at of [near, far]) {
    const card = page.locator("[data-card]").filter({ hasText: at });
    await card.getByRole("button", { name: "Show", exact: true }).click();
    await expect(card.getByText(new RegExp(`^${at.source} · once$`))).toBeVisible();
  }
  await page.screenshot({ path: "test-results/followup-dates.png" });
});

test("panel.6 the side panel's top stays in place while what is under it scrolls", async ({
  page,
  reef,
}) => {
  await page.setViewportSize({ width: 1100, height: 500 });
  await page.goto(reef.url);
  const [{ id }] = await (await page.request.get(reef.api("/api/bots"))).json();
  for (let i = 0; i < 12; i++) {
    const made = await page.request.post(reef.api(`/api/bots/${id}/timers`), {
      data: { name: `Routine ${i}`, schedule: "daily 18:00", prompt: "Say hello.", paused: true },
    });
    expect(made.ok()).toBe(true);
  }
  await page.getByRole("button", { name: "Show side panel" }).click();
  const panel = page.getByRole("complementary", { name: "Reef's work" });
  const last = panel.getByText(/^Nothing scheduled/);
  await expect(last).not.toBeInViewport();
  await panel.evaluate((el) => Promise.all(el.getAnimations().map((a) => a.finished)));
  const close = panel.getByRole("button", { name: "Close side panel" });
  const at = await close.boundingBox();
  await panel
    .getByRole("button", { name: /^Routine 1/ })
    .first()
    .hover();
  await page.mouse.wheel(0, 2000);
  await expect(last).toBeInViewport();
  expect(await close.boundingBox()).toEqual(at);
  await expect(panel.getByRole("link", { name: "Reef, view profile" })).toBeInViewport();
});
