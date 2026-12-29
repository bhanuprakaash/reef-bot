// Uses the running app as the owner does, in one browser that stays open between calls:
//   chat.mjs say "<message>"            types it in the open chat, sends it and waits for the reply
//   chat.mjs click "<name>" ["<text>"]  presses the newest button or link of that name, on the newest
//                                       card with that text when one is given
//   chat.mjs wait                       waits until no job is running and the bot has said so
//   chat.mjs look                       changes nothing
// Each prints what is new in the chat, or the whole page when nothing is, and saves a picture. hold is
// the browser itself; app start runs it.
import { appendFileSync, existsSync, readdirSync, readFileSync, writeFileSync } from "node:fs";
import { createRequire } from "node:module";
import { createServer } from "node:net";
import { fileURLToPath } from "node:url";

const root = new URL("../../../../", import.meta.url);
const { chromium } = createRequire(new URL("e2e/package.json", root))("@playwright/test");
const dir = fileURLToPath(new URL(".dev/verify/", root));
const [action, text, on] = process.argv.slice(2);
const sleep = (ms) => new Promise((done) => setTimeout(done, ms));

const freePort = () =>
  new Promise((done) => {
    const s = createServer().listen(0, "127.0.0.1", () => {
      const { port } = s.address();
      s.close(() => done(port));
    });
  });

async function hold() {
  const port = await freePort();
  const cloud = "/opt/pw-browsers/chromium";
  const browser = await chromium.launch({
    executablePath: existsSync(cloud) ? cloud : undefined,
    args: [`--remote-debugging-port=${port}`],
  });
  const context = await browser.newContext({
    viewport: { width: 1280, height: 1400 },
    deviceScaleFactor: 2,
  });
  const page = await context.newPage();
  await page.goto(JSON.parse(readFileSync(`${dir}app.json`, "utf8")).url);
  await page.getByRole("textbox", { name: /^Message / }).waitFor();
  writeFileSync(`${dir}browser`, `http://127.0.0.1:${port}`);
  // The app removes "on" when it ends; the time is for an app that was killed.
  const end = Date.now() + 2 * 3_600_000;
  while (existsSync(`${dir}on`) && Date.now() < end) await sleep(300);
  await browser.close();
}

// idle waits until no run and no pressed button has been at work for 2 s: a job's end starts a run of
// its own, which can come just before or after the one a message started.
async function idle(page) {
  const working = page
    .getByRole("button", { name: "Stop", exact: true })
    .or(page.locator("[aria-busy=true]"));
  const end = Date.now() + 600_000;
  for (let quiet = 0; quiet < 10; await sleep(200)) {
    quiet = (await working.count()) ? 0 : quiet + 1;
    if (Date.now() > end) throw new Error("still working after 10 minutes");
  }
}

async function press(page) {
  const place = on ? page.locator("[data-card]").filter({ hasText: on }).last() : page;
  const button = place.getByRole("button", { name: text, exact: true, disabled: false });
  const target = button.or(place.getByRole("link", { name: text, exact: true })).last();
  await target.click({ timeout: 5000 }).catch(async () => {
    const names = await page
      .locator("button:enabled, a")
      .evaluateAll((els) =>
        els.map((el) => el.getAttribute("aria-label") ?? el.textContent.trim()),
      );
    throw new Error(
      `can't press "${text}"${on ? ` on "${on}"` : ""}; there are: ${names.join(" | ")}`,
    );
  });
}

const jobRuns = (page) =>
  page.evaluate(async () => {
    const get = async (path) => (await fetch(path)).json();
    const jobs = await Promise.all(
      (await get("/api/bots")).map((b) => get(`/api/bots/${b.id}/jobs`)),
    );
    return JSON.stringify(jobs).match(/"state":"(queued|running|interrupted)"/) !== null;
  });

async function jobsEnd(page) {
  const end = Date.now() + 540_000;
  while (await jobRuns(page)) {
    if (Date.now() > end) throw new Error("a job is still running after 9 minutes: wait again");
    await sleep(1000);
  }
}

async function act() {
  const browser = await chromium.connectOverCDP(readFileSync(`${dir}browser`, "utf8"));
  const page = browser.contexts()[0].pages()[0];
  if (action === "say") {
    await idle(page);
    await page.getByRole("textbox", { name: /^Message / }).fill(text, { timeout: 5000 });
    await page.getByRole("button", { name: "Send", exact: true }).last().click({ timeout: 5000 });
    appendFileSync(`${dir}said.txt`, `${text}\n`);
    await page.getByRole("button", { name: "Stop", exact: true }).waitFor({ timeout: 15_000 });
  } else if (action === "click") await press(page);
  else if (action === "wait") await jobsEnd(page);
  await idle(page);

  const last = `${dir}last.json`;
  const before = existsSync(last) ? JSON.parse(readFileSync(last, "utf8")) : [];
  const chat = page.getByRole("log", { name: "Messages" });
  // biome-ignore lint/performance/useDomNodeTextContent: the text as the owner sees it, line by line
  const now = (await chat.count()) ? (await chat.innerText()).split("\n") : [];
  writeFileSync(last, JSON.stringify(now));
  const from = now.findIndex((line, i) => line !== before[i]);
  const open = await page.getByRole("dialog").count();
  console.log(
    from < 0 || open || action === "look"
      ? // biome-ignore lint/performance/useDomNodeTextContent: as above
        await page.locator("body").innerText()
      : now.slice(from).join("\n"),
  );
  const picture = `${dir}${readdirSync(dir).filter((f) => f.endsWith(".png")).length + 1}.png`;
  await page.screenshot({ path: picture });
  console.log(`\npicture: ${picture}`);
  await browser.close();
}

const usable =
  action === "look" || action === "wait" || (["say", "click"].includes(action) && text);
if (action === "hold") await hold();
else if (usable)
  await act().catch((err) => {
    console.error(`verify: ${err.message}`);
    process.exit(1);
  });
else {
  console.error(
    'usage: chat.mjs say "<message>" | click "<name>" ["<text on its card>"] | wait | look',
  );
  process.exit(2);
}
