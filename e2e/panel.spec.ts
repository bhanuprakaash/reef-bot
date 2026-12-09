import { expect, type Page, test } from "@playwright/test";

// backend/e2e/ui_test.go sets REEF_URL and scripts each flow (owner named Sam, the seeded Reef bot
// open) and backend/e2e/ui_jobs_test.go the jobs it starts. Each message the flow sends
// makes the bot start the next job, whatever the message says, and say "On it: <goal>."; when a job
// ends the bot says the wake line. Fetching REEF_RELEASE lets a held reply go on; REEF_HOOK runs
// the flow's hook.
//   panel.1: the model script of chat.28: the bot reads a note ("Checking your notes…"), then its
//     reply "Morning. Nothing urgent today." is held until REEF_RELEASE.
//   panel.2: no model.
//   panel.3: "Job one" and "Job two" in payments-api end with "<goal> is done."; "Job three" works
//     until stopped, after a Bash call; it is model call 16, after six calls for each of the others. REEF_HOOK gives the newest job a verdict, checks and a pull
//     request while no job works, and checks that an engine works while one does.
//   panel.5: call 1 is a tool call mcp__timers__schedule_followup, input {"name":"check-ravi","at":<48
//     hours ahead>,"prompt":"Did Ravi reply?"}, and call 2 the text "Follow-up's set.". Then "Job A",
//     "Job B" and "Job C" make a Bash call and work until the session ends; "Job D" is queued behind
//     them.
test.use({ viewport: { width: 1280, height: 1000 } });

const reefUrl = process.env.REEF_URL ?? "";
const api = (path: string) => new URL(path, reefUrl).href;
const release = () => fetch(process.env.REEF_RELEASE ?? "");
const hook = () => fetch(process.env.REEF_HOOK ?? "");
const answering = (call: number) => fetch(`${process.env.REEF_ANSWERING}?call=${call}`);
const crab = { name: "The Reef agent's crab" };
const profileUrl = /\/bots\/\d+\/profile$/;

async function open(page: Page) {
  await page.goto(reefUrl);
  await expect(page.getByRole("textbox", { name: "Message" })).toBeVisible();
}

async function botId(page: Page): Promise<number> {
  const bots: { id: number; name: string }[] = await (
    await page.request.get(api("/api/bots"))
  ).json();
  return bots.filter((b) => b.name === "Reef")[0].id;
}

async function allowCoding(page: Page) {
  const res = await page.request.patch(api(`/api/bots/${await botId(page)}`), {
    data: { coding: "code" },
  });
  expect(res.status()).toBe(200);
}

async function makeRoutine(page: Page, name: string, schedule: string, paused: boolean) {
  const res = await page.request.post(api(`/api/bots/${await botId(page)}/timers`), {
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
async function startJob(page: Page, goal: string, wake?: [line: string, call: number]) {
  await send(page, `Please do this: ${goal}`);
  await expect(bot(page, `On it: ${goal}.`)).toBeVisible();
  if (wake) {
    await answering(wake[1]);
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
}) => {
  await open(page);
  await send(page, "anything urgent?");
  await expect(bot(page, "Checking your notes…")).toBeVisible();

  await openPanel(page);
  expect(Math.round((await panel(page).boundingBox())?.width ?? 0)).toBe(320);
  await expect(panel(page).getByRole("tablist")).toHaveCount(0);
  await expect(panel(page).getByRole("link", { name: "Reef", exact: true })).toBeVisible();
  await expect(panel(page).getByRole("link", { name: "Profile", exact: true })).toBeVisible();
  await expect(panel(page).getByRole("button", { name: "Routine", exact: true })).toBeVisible();
  await expect(section(page, "Routines")).toBeVisible();
  await expect(section(page, "Up next")).toBeVisible();
  await expect(section(page, "Now")).toHaveCount(0);
  const profile = panel(page).getByRole("link", { name: "Profile", exact: true });
  const routine = panel(page).getByRole("button", { name: "Routine", exact: true });
  const down = [
    panel(page).getByRole("img", { name: /, working$/ }),
    panel(page).getByRole("link", { name: "Reef", exact: true }),
    profile,
    section(page, "Routines"),
    section(page, "Up next"),
  ];
  await expect
    .poll(async () => {
      const tops = await Promise.all(down.map(async (el) => (await el.boundingBox())?.y ?? -1));
      return tops.every((top, i) => top >= 0 && (i === 0 || top > tops[i - 1]));
    })
    .toBe(true);
  await expect
    .poll(
      async () =>
        ((await profile.boundingBox())?.x ?? 1e9) < ((await routine.boundingBox())?.x ?? -1),
    )
    .toBe(true);
  await expect(panel(page).getByRole("status")).toHaveCount(0);
  await expect(panel(page)).not.toContainText("Checking your notes");
  await expect(panel(page)).not.toContainText("Working");
  await page.screenshot({ path: "test-results/panel-running.png" });

  await release();
  await expect(bot(page, "Morning. Nothing urgent today.")).toBeVisible();
  await expect(panel(page)).not.toContainText("Morning");
});

test("panel.2 Profile in the side panel opens the profile page, and Routine opens the routine dialog", async ({
  page,
}) => {
  await open(page);
  await openPanel(page);
  await panel(page).getByRole("button", { name: "Routine", exact: true }).click();
  const dialog = page.getByRole("dialog", { name: "New routine" });
  await expect(dialog).toBeVisible();
  await dialog.getByRole("button", { name: "Cancel" }).click();
  await expect(dialog).toHaveCount(0);

  await panel(page).getByRole("link", { name: "Profile", exact: true }).click();
  await expect(page).toHaveURL(profileUrl);
});

test("panel.3 Now shows a running job with a pulsing dot, its title, its step and Stop; View all jobs lists every job newest first and a row opens it", async ({
  page,
}) => {
  test.setTimeout(120_000);
  await open(page);
  await allowCoding(page);
  await expect(section(page, "Now")).toHaveCount(0);
  for (const [goal, call] of [
    ["Job one", 6],
    ["Job two", 12],
  ] as const) {
    await startJob(page, goal, [`${goal} is done.`, call]);
  }
  await hook();
  await startJob(page, "Job three");
  await answering(16);

  await openPanel(page);
  const now = section(page, "Now");
  await expect(now.getByText("Job three", { exact: true })).toBeVisible();
  await expect(now.locator(".font-mono")).toHaveText(/^Bash echo hi > a\.txt/);
  await expect(now.locator('span[aria-hidden="true"]').first()).toHaveCSS(
    "background-color",
    "rgb(242, 107, 46)",
  );
  await expect(now.getByRole("button", { name: "Stop job Job three" })).toBeVisible();
  await expect(panel(page).getByRole("button", { name: "View all jobs (3) →" })).toBeVisible();
  await page.screenshot({ path: "test-results/panel-now.png" });
  await hook();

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
  await expect(detail.getByText("## Status")).toBeVisible();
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

test("panel.5 Up next lists queued jobs and follow-ups; a job opens, a follow-up's menu cancels it, and none says Nothing scheduled", async ({
  page,
}) => {
  test.setTimeout(120_000);
  await open(page);
  await allowCoding(page);
  await makeRoutine(page, "Morning brief", "weekdays 08:30", false);
  await makeRoutine(page, "Evening wrap-up", "daily 18:00", true);
  await send(page, "Check on Ravi in two days");
  await expect(bot(page, "Follow-up's set.")).toBeVisible();
  for (const goal of ["Job A", "Job B", "Job C", "Job D"]) await startJob(page, goal);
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
  await expect(page.locator("[data-card]")).toHaveCount(0);

  await next.getByRole("button", { name: /^Job D/ }).click();
  await job(page).getByRole("button", { name: "Stop job" }).click();
  await expect(job(page).getByText("Stopped by you", { exact: true })).toBeVisible();
  await job(page).getByRole("button", { name: "Reef", exact: true }).click();
  await expect(next).toContainText(
    "Nothing scheduled. Ask Reef in the chat to remind you of something.",
  );

  await answering(16); // each running job is held in its report call, so stopping it leaves no reply unasked
  const stops = section(page, "Now").getByRole("button", { name: /^Stop job/ });
  for (let n = 3; n > 0; n--) {
    await expect(stops).toHaveCount(n);
    await stops.first().click();
  }
  await expect(section(page, "Now")).toHaveCount(0);
});
