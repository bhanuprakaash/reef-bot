import { expect, type Locator, type Page, test } from "@playwright/test";

// backend/e2e/ui_test.go sets REEF_URL and scripts each flow (owner named Sam, the seeded Reef bot
// open) and backend/e2e/ui_jobs_test.go the coding jobs it starts. Each message the flow sends
// makes the bot start the next job, whatever the message says, and say "On it: <goal>."; when the
// job ends the bot says the wake line. A repo's folder is named for it. Fetching REEF_RELEASE
// lets a held job end; REEF_HOOK runs the flow's hook.
//   jobs.22: "Fix the payments retry backoff" in payments-api; the bot ends with
//     "Your retry fix is done."
//   jobs.42: "Job one" to "Job five" in payments-api, each ending with "Job <n> is done."; the fifth
//     is held until REEF_RELEASE. REEF_HOOK gives the newest job a verdict, checks and a pull request.
//   jobs.43: "Cap the retry ceiling" works until stopped; it is model call 3, after the bot's two.
//   settings.18: "Fix the payments retry backoff" in payments-api, "Add a dry-run flag" in billing.
//   jobs.45: no jobs; the bot answers "Hi." then "Hi again."
test.use({ viewport: { width: 1280, height: 1200 } });

const reefUrl = process.env.REEF_URL ?? "";
const api = (path: string) => new URL(path, reefUrl).href;
const release = () => fetch(process.env.REEF_RELEASE ?? "");
const hook = () => fetch(process.env.REEF_HOOK ?? "");
const answering = (call: number) => fetch(`${process.env.REEF_ANSWERING}?call=${call}`);
const crab = { name: "The coding agent's crab" };
const sameModel = "invalid request: the verifier must run on a different model than the job";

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

async function send(page: Page, text: string) {
  await page.getByRole("textbox", { name: "Message" }).fill(text);
  await page.getByRole("button", { name: "Send" }).click();
}

const bot = (page: Page, text: string) =>
  page.locator('[data-from="bot"]').filter({ hasText: text });

// startJob has the bot start the job whose goal it says and, when the job ends, say wake.
async function startJob(page: Page, goal: string, wake?: string) {
  await send(page, `Please do this: ${goal}`);
  await expect(bot(page, `On it: ${goal}.`)).toBeVisible();
  if (wake) await expect(bot(page, wake)).toBeVisible();
}

async function drawer(page: Page, tab: string): Promise<Locator> {
  await page.getByRole("button", { name: "Reef" }).click();
  const panel = page.getByRole("complementary", { name: "Bot", exact: true });
  await panel.getByRole("tab", { name: tab }).click();
  return panel;
}

const row = (scope: Locator, goal: string) => scope.getByRole("button", { name: goal });

async function settings(page: Page): Promise<Locator> {
  await page.getByRole("button", { name: "Settings" }).click();
  const dialog = page.getByRole("dialog", { name: "Settings" });
  await dialog.getByRole("button", { name: "Reef coding agent" }).click();
  await expect(dialog.getByRole("heading", { name: "Reef coding agent", level: 2 })).toBeVisible();
  return dialog;
}

async function coding(page: Page) {
  return (await page.request.get(api("/api/coding"))).json();
}

test("jobs.22 a job-end reply carries the badge Job N · state, which opens the job and shows the crab", async ({
  page,
}) => {
  await open(page);
  await allowCoding(page);
  await startJob(page, "Fix the payments retry backoff", "Your retry fix is done.");

  const reply = bot(page, "Your retry fix is done.");
  const badge = reply.getByRole("button", { name: /^Open job j[0-9a-f]{6}$/ });
  await expect(badge).toHaveText(/^Job j[0-9a-f]{6} · done$/);
  await expect(badge.getByRole("img", crab)).toBeVisible();
  const id = (await badge.textContent())?.match(/j[0-9a-f]{6}/)?.[0] ?? "";

  await badge.click();
  const dialog = page.getByRole("dialog", { name: `Job ${id}` });
  await expect(dialog.getByText("Fix the payments retry backoff")).toBeVisible();
  await expect(dialog.getByRole("img", crab)).toBeVisible();
  await expect(page.getByRole("tab", { name: "Work" })).toHaveAttribute("aria-selected", "true");
  await page.screenshot({ path: "test-results/jobs-badge.png" });
});

test("jobs.42 Work › Jobs lists running and queued jobs, then the last 3 that ended, live; View all lists every job, newest first; a row opens the job dialog", async ({
  page,
}) => {
  test.setTimeout(120_000);
  await open(page);
  await allowCoding(page);
  const goals = ["Job one", "Job two", "Job three", "Job four", "Job five"];
  for (const goal of goals.slice(0, 4)) await startJob(page, goal, `${goal} is done.`);
  await hook();
  await startJob(page, "Job five");

  // The page is never reloaded: the running job is on the list, and so is its end.
  const panel = await drawer(page, "Work");
  const jobs = panel.getByRole("button").filter({ hasText: /· code ·/ });
  await expect(jobs).toHaveCount(4);
  await expect(row(panel, "Job five")).toContainText("running");
  await expect(row(panel, "Job four")).toContainText("done");
  await expect(row(panel, "Job three")).toContainText("done");
  await expect(row(panel, "Job two")).toContainText("done");
  await expect(row(panel, "Job one")).toBeHidden();
  await expect(panel.getByRole("button", { name: "View all 5" })).toBeVisible();
  await page.screenshot({ path: "test-results/jobs-work-running.png" });

  await release();
  await expect(row(panel, "Job five")).toContainText("done");
  await expect(bot(page, "Job five is done.")).toBeVisible();
  await expect(jobs).toHaveCount(3);
  await expect(row(panel, "Job two")).toBeHidden();
  await expect(panel.getByRole("button", { name: "View all 5" })).toBeVisible();
  await page.screenshot({ path: "test-results/jobs-work.png" });

  await panel.getByRole("button", { name: "View all 5" }).click();
  const all = page.getByRole("dialog", { name: "All coding jobs" });
  await expect(all.getByRole("img", crab)).toBeVisible();
  const listed = all.getByRole("button").filter({ hasText: /· code ·/ });
  await expect(listed).toHaveCount(5);
  for (const [i, goal] of [...goals].reverse().entries()) {
    await expect(listed.nth(i)).toContainText(goal);
  }
  await page.screenshot({ path: "test-results/jobs-all.png" });

  await row(all, "Job four").click();
  const dialog = page.getByRole("dialog", { name: /^Job j[0-9a-f]{6}$/ });
  await expect(dialog.getByText("Job four", { exact: true })).toBeVisible();
  await expect(dialog.getByText("done", { exact: true })).toBeVisible();
  await expect(dialog.getByText("payments-api · code")).toBeVisible();
  await expect(dialog.getByText("## Status")).toBeVisible();
  await expect(dialog.getByText("Added a.txt.")).toBeVisible();
  await expect(dialog.getByText("pass", { exact: true })).toBeVisible();
  await expect(dialog.getByText("npm test")).toBeVisible();
  await expect(dialog.getByText("npm run lint")).toBeVisible();
  await expect(dialog.getByText("exit 0")).toHaveCount(2);
  await expect(dialog.getByRole("link")).toHaveAttribute(
    "href",
    "https://github.com/acme/payments-api/pull/41",
  );
  await expect(dialog.getByRole("button", { name: "Stop job" })).toBeHidden();
  await page.screenshot({ path: "test-results/jobs-dialog.png" });
});

test("jobs.43 Stop in the job dialog stops a running job", async ({ page }) => {
  await open(page);
  await allowCoding(page);
  await startJob(page, "Cap the retry ceiling");
  const panel = await drawer(page, "Work");
  await expect(row(panel, "Cap the retry ceiling")).toContainText("running");
  await answering(3);
  await hook();

  await row(panel, "Cap the retry ceiling").click();
  const dialog = page.getByRole("dialog", { name: /^Job j[0-9a-f]{6}$/ });
  await expect(dialog.getByText("running", { exact: true })).toBeVisible();
  await page.screenshot({ path: "test-results/jobs-running.png" });
  await dialog.getByRole("button", { name: "Stop job" }).click();

  await expect(dialog.getByText("stopped", { exact: true })).toBeVisible();
  await expect(dialog.getByRole("button", { name: "Stop job" })).toBeHidden();
  await expect(dialog.getByText("No report from the job (the owner stopped it)")).toBeVisible();
  await dialog.getByRole("button", { name: "Close" }).click();
  await expect(row(panel, "Cap the retry ceiling")).toContainText("stopped");
});

test("settings.18 Reef coding agent shows the crab, sets the job and verifier models refusing the same one, and lists the repos one line each, each removed from its menu", async ({
  page,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await open(page);
  await allowCoding(page);
  await startJob(page, "Fix the payments retry backoff", "The retry fix is done.");
  await startJob(page, "Add a dry-run flag", "The dry-run flag is done.");

  const dialog = await settings(page);
  await expect(dialog.getByRole("img", crab)).toBeVisible();
  await expect(
    dialog.getByText("Codes in a sandbox; another model checks the work."),
  ).toBeVisible();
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
  expect(await coding(page)).toEqual({ jobModel: "sonnet", verifierModel: "opus" });
  await page.screenshot({ path: "test-results/settings-coding-agent-refused.png" });

  await verifier.getByRole("radio", { name: "Haiku" }).click();
  await expect(verifier.getByRole("radio", { name: "Haiku" })).toBeChecked();
  await job.getByRole("radio", { name: "Opus" }).click();
  await expect(job.getByRole("radio", { name: "Opus" })).toBeChecked();
  await expect(dialog.getByRole("alert")).toBeHidden();
  expect(await coding(page)).toEqual({ jobModel: "opus", verifierModel: "haiku" });

  const repos: { name: string; path: string }[] = await (
    await page.request.get(api("/api/repos"))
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
  await dialog.getByRole("menuitem", { name: "Remove" }).click();
  await expect(lines).toHaveCount(1);
  await expect(dialog.getByRole("button", { name: "More for billing" })).toBeHidden();
  await dialog.getByRole("button", { name: "More for payments-api" }).click();
  await dialog.getByRole("menuitem", { name: "Remove" }).click();
  await expect(dialog.getByText("None yet")).toBeVisible();
  expect(await (await page.request.get(api("/api/repos"))).json()).toEqual([]);
  await page.screenshot({ path: "test-results/settings-coding-agent-empty.png" });
});

test("jobs.45 Profile's Coding choice saves and changes the bot's tools from its next run", async ({
  page,
}) => {
  await open(page);
  await send(page, "hello");
  await expect(bot(page, "Hi.")).toBeVisible();

  const panel = await drawer(page, "Profile");
  const choice = panel.getByRole("radiogroup", { name: "Coding" });
  await expect(choice.getByRole("radio", { name: "Off" })).toBeChecked();
  await expect(panel.getByText("This bot can't start jobs. It has no job tools.")).toBeVisible();
  await choice.getByRole("radio", { name: "Code and explore" }).click();
  await expect(choice.getByRole("radio", { name: "Code and explore" })).toBeChecked();
  await expect(
    panel.getByText("It can ask questions and hand code changes to a job."),
  ).toBeVisible();
  await page.screenshot({ path: "test-results/profile-coding.png" });
  await page.reload();
  await page.getByRole("button", { name: "Reef" }).click();
  await expect(page.getByRole("radio", { name: "Code and explore" })).toBeChecked();

  await send(page, "hello again");
  await expect(bot(page, "Hi again.")).toBeVisible();
});
