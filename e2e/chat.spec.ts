import { expect, type Page, test } from "@playwright/test";

// The replies are scripted in backend/e2e/ui_test.go, which sets REEF_URL. Fetching REEF_RELEASE
// lets a held reply go on; REEF_ANSWERING waits until model call n has begun its reply;
// REEF_HOOK?state=… puts the fake claude of claude.9 in a state.
const reefUrl = process.env.REEF_URL ?? "";
const release = () => fetch(process.env.REEF_RELEASE ?? "");
const answering = (call: number) => fetch(`${process.env.REEF_ANSWERING}?call=${call}`);

async function open(page: Page) {
  await page.goto(reefUrl);
  await expect(page.getByRole("textbox", { name: "Message" })).toBeVisible();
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
}) => {
  await open(page);
  await send(page, "anything urgent?");
  await expect(owner(page, "anything urgent?")).toBeVisible();

  await expect(bot(page, "Checking your notes…")).toBeVisible();
  await expect(page.getByRole("button", { name: "Stop" })).toBeVisible();
  await answering(2);
  await expect(bot(page, "Let me look")).toBeHidden();
  await expect(bot(page, "Morning")).toBeHidden();
  await release();

  await expect(bot(page, "Morning. Nothing urgent today.")).toBeVisible();
  await expect(page.getByRole("button", { name: "Stop" })).toBeHidden();
  await expect(bot(page, "Let me look")).toBeHidden();
  await page.screenshot({ path: "test-results/chat.png" });
});

test("chat.12 reload keeps the history", async ({ page }) => {
  await open(page);
  await send(page, "hi");
  await expect(bot(page, "Kept.")).toBeVisible();

  await page.reload();
  await expect(owner(page, "hi")).toBeVisible();
  await expect(bot(page, "Kept.")).toBeVisible();
});

test("chat.15 Stop ends the run", async ({ page }) => {
  await open(page);
  await send(page, "talk");
  await answering(1);

  await page.getByRole("button", { name: "Stop" }).click();
  await expect(bot(page, "This go")).toBeHidden();
  await expect(owner(page, "talk")).toContainText("stopped");
  await expect(page.getByRole("button", { name: "Stop" })).toBeHidden();
  await page.getByRole("textbox", { name: "Message" }).fill("again");
  await expect(page.getByRole("button", { name: "Send" })).toBeEnabled();
});

test("chat.22 Enter sends, Shift+Enter adds a line, Send needs text, Stop while working", async ({
  page,
}) => {
  await open(page);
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

  await release();
  await expect(bot(page, "Got both lines.")).toBeVisible();
  await expect(stop).toBeHidden();
});

test("chat.26 a waiting message says when it is tried again, then the reply comes", async ({
  page,
}) => {
  await open(page);
  await send(page, "hello");
  const waiting = owner(page, "hello").getByText(/^Waiting to try again at /);
  await expect(waiting).toBeVisible();
  await expect(bot(page, "Back.")).toBeVisible();
  await expect(waiting).toBeHidden();
});

test("memory.9 each save shows as a notice, also after a reload", async ({ page }) => {
  await open(page);
  await send(page, "Tomas Ruiz leads infra");
  const notice = page.locator("[data-notice]").filter({ hasText: "Updated people.md" });
  await expect(notice).toBeVisible();
  await expect(page.getByRole("button", { name: "Stop" })).toBeVisible();
  await release();
  await expect(bot(page, "Noted.")).toBeVisible();
  await expect(notice).toHaveCount(1);

  await page.reload();
  await expect(bot(page, "Noted.")).toBeVisible();
  await expect(notice).toHaveCount(1);
});

test("chat.32 while a chat run works the chat shows three dots in the bot's own colour with the status line", async ({
  page,
}) => {
  await open(page);
  const res = await page.request.post(new URL("/api/bots", reefUrl).href, {
    data: { name: "Tide", look: "octopus", colour: "sky" },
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
    await expect(dots.nth(i)).toHaveCSS("background-color", "rgb(79, 179, 232)");
    await expect(dots.nth(i)).toHaveCSS("width", "7px");
  }
  await page.getByRole("button", { name: "Show side panel" }).click();
  await expect(page.getByRole("complementary", { name: "Tide's work" })).not.toContainText(
    "Checking your notes",
  );
  await page.screenshot({ path: "test-results/chat-thinking.png" });
  await release();
  await expect(bot(page, "Morning. Nothing urgent today.")).toBeVisible();
  await expect(status).toHaveCount(0);
});

test("claude.9 while runs are blocked a thin banner above the chat says why, with Check again, and it goes once claude works", async ({
  page,
}) => {
  await open(page);
  const banner = page.getByRole("alert").filter({ hasText: "Bots are paused" });
  const box = page.getByRole("textbox", { name: "Message" });
  await expect(banner).toContainText("Bots are paused: Claude Code is too old.");
  expect((await banner.boundingBox())?.height).toBeLessThanOrEqual(44);
  await expect(box).toHaveAttribute("placeholder", "Bots are paused until Claude Code works");
  await page.screenshot({ path: "test-results/claude-banner.png" });

  await fetch(`${process.env.REEF_HOOK}?state=working`);
  await banner.getByRole("button", { name: "Check again" }).click();
  await expect(banner).toHaveCount(0);
  await expect(box).toHaveAttribute("placeholder", "Message Reef");
});

test("chat.33 a notice says what was saved with an icon, and opens the file, skill or profile", async ({
  page,
}) => {
  await open(page);
  const bots: { id: number; name: string }[] = await (
    await page.request.get(new URL("/api/bots", reefUrl).href)
  ).json();
  const reef = bots.filter((b) => b.name === "Reef")[0].id;
  // An empty persona puts the bot in setup, where set_persona saves at once with a notice.
  await page.request.patch(new URL(`/api/bots/${reef}`, reefUrl).href, { data: { persona: "" } });
  await send(page, "Tomas Ruiz leads infra");
  await expect(bot(page, "Done.")).toBeVisible();

  const notices = page.locator("[data-notice]");
  await expect(notices).toHaveText([
    "Updated people.md",
    "Saved progress: Draft DM to Sam: on-call swap",
    "Saved skill status-update",
    "Set Reef's job and voice",
  ]);
  for (const i of [0, 1, 2, 3]) await expect(notices.nth(i).locator("svg")).toHaveCount(1);
  await expect(notices.nth(1)).not.toHaveRole("button");

  await notices.nth(0).click();
  const file = page.getByRole("dialog", { name: "people.md" });
  await expect(file.getByRole("textbox")).toHaveValue(/Tomas Ruiz leads infra/);
  await page.keyboard.press("Escape");
  await expect(file).toHaveCount(0);

  await notices.nth(2).click();
  await expect(page.getByRole("dialog", { name: "Edit skill" }).getByLabel("Name")).toHaveValue(
    "status-update",
  );
  await page.keyboard.press("Escape");

  await notices.nth(3).click();
  await expect(page).toHaveURL(/\/bots\/\d+\/profile$/);
});

test("chat.34 a brief's status lines sit above its text with an icon each", async ({ page }) => {
  await open(page);
  const lines = page
    .locator('[data-from="bot"]')
    .filter({ hasText: "Two PRs wait." })
    .locator("span > svg");
  await expect(lines).toHaveCount(2, { timeout: 30_000 });
  await expect(
    page.locator('[data-from="bot"]').filter({ hasText: "Two PRs wait." }).locator("strong"),
  ).toHaveText("Two PRs");
  const late = page.getByText(/^Late: ran at \d{1,2}:\d{2}, the Mac was asleep at \d{1,2}:\d{2}$/);
  await expect(late).toBeVisible();
  await expect(late.locator("svg path")).toHaveAttribute("d", /^M3\.5 12a8\.5/);
  const failed = page.getByText(/^Couldn't read Slack this time/);
  await expect(failed.locator("svg path")).toHaveAttribute("d", /^M9\.5 4L7\.5 20/);
});

test("chat.35 a bot's message draws its formatting; headings, tables and HTML stay as typed", async ({
  page,
}) => {
  await open(page);
  await send(page, "**plain** from me");
  await expect(owner(page, "**plain** from me")).toBeVisible();

  const reply = bot(page, "Here is bold");
  await expect(reply.locator("strong")).toHaveText("bold");
  await expect(reply.locator("em")).toHaveText("italic");
  await expect(reply.locator("p code")).toHaveText("inline code");
  await expect(reply.locator("pre code")).toHaveText('fmt.Println("fenced")');
  const link = reply.getByRole("link", { name: "the docs" });
  await expect(link).toHaveAttribute("href", "https://example.com/docs");
  await expect(link).toHaveAttribute("target", "_blank");
  await expect(reply.locator("a")).toHaveCount(1);
  await expect(reply.locator("ul > li")).toHaveText(["first bullet", "second bullet"]);
  await expect(reply.locator("ol > li")).toHaveText(["step one", "step two"]);
  await expect(reply.locator("ul")).toHaveCSS("list-style-type", "disc");
  await expect(reply.locator("ol")).toHaveCSS("list-style-type", "decimal");
  await expect(reply.locator("blockquote")).toHaveText("a quoted line");
  await expect(reply.locator("h1, h2, table, hr, b, img")).toHaveCount(0);

  const text = await reply.innerText();
  for (const raw of ["**", "`", "](", "\n>", "Hard\n\nbreak"]) expect(text).not.toContain(raw);
  for (const kept of [
    "this or that",
    "Hard\nbreak\n",
    "# Not a heading",
    "|---|---|",
    "\n---\n",
    "<b>raw</b> <img src=x",
  ])
    expect(text).toContain(kept);
  await page.screenshot({ path: "test-results/markdown.png" });
});
