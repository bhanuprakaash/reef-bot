import type { Page } from "@playwright/test";
import { expect, type Reef, test } from "./fixtures";

// backend/e2e/ui_test.go scripts each flow (owner named Sam, fake Slack
// connected, the seeded Reef bot open). These flows need the same model script:
//   call 1: a tool call mcp__send__send_message, input {"channel":"eng","to":"Eng team","text":"Shipping 4.2 today"}
//   call 2: the text "Card's up."
// The message the flow sends ("Tell eng we ship 4.2") is what triggers it.
//
// cards.3 also scripts the send run that Send starts, which must carry the edited text: call 3
// sends "Shipping 4.2 today, 10am" through Slack's send tool, then call 4 is any closing text.
// cards.11 only discards, so it needs no call 3.
//
// cards.46 holds call 3, the send run's, until reef.release().
//
// chat.31 only reads the card. cards.19 sends the first card unedited (call 3 sends "Shipping 4.2
// today" through Slack's send tool, call 4 is any closing text) and discards the second, made by
// calls 5 and 6. Calls 7 and 8 make a third card, whose send run (call 9) sends "Shipping 4.3
// today" instead, then call 10 is any closing text. Call 11 reads #eng, so the persona waits on a
// card, call 12 sets it, call 13 is "Card's up.", and call 14 answers Redraft.

async function botId(page: Page, reef: Reef): Promise<number> {
  const bots: { id: number; name: string }[] = await (
    await page.request.get(reef.api("/api/bots"))
  ).json();
  return bots.filter((b) => b.name === "Reef")[0].id;
}

async function open(page: Page, reef: Reef) {
  await page.goto(reef.url);
  await expect(page.getByRole("textbox", { name: "Message" })).toBeVisible();
}

async function ask(page: Page) {
  await page.getByRole("textbox", { name: "Message" }).fill("Tell eng we ship 4.2");
  await page.getByRole("button", { name: "Send" }).click();
}

const card = (page: Page) => page.locator("[data-card]");

test("cards.3 Edit first sends the edited text, and the card shows Edited and sent", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await ask(page);
  await expect(card(page)).toContainText("Shipping 4.2 today");
  await expect(card(page)).toContainText("Eng team · eng");
  await expect(card(page).getByRole("button", { name: "Send" })).toBeVisible();
  await expect(card(page).getByRole("button", { name: "Discard" })).toBeVisible();

  const type = (el: Element) => {
    const s = getComputedStyle(el);
    return [s.fontSize, s.lineHeight, s.fontFamily];
  };
  const read = await card(page).getByText("Shipping 4.2 today").evaluate(type);
  expect(read.slice(0, 2)).toEqual(["14px", "20px"]);
  await card(page).getByRole("button", { name: "Edit" }).click();
  const box = card(page).getByRole("textbox", { name: "Card text" });
  expect(await box.evaluate(type)).toEqual(read);
  await box.fill("Shipping 4.2 today, 10am");
  await card(page).getByRole("button", { name: "Send" }).click();

  // The card shrinks to its line (cards.19).
  await expect(card(page)).toHaveText(/^Edited and sent · \d{1,2}:\d{2}$/);
  await expect(card(page).getByRole("button")).toHaveCount(0);
});

test("cards.11 a card answered in one tab shows its outcome in the other with no reload", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const other = await page.context().newPage();
  await other.goto(page.url());
  await expect(other.getByRole("textbox", { name: "Message" })).toBeVisible();

  await ask(page);
  await expect(card(page)).toContainText("Shipping 4.2 today");
  await expect(card(other)).toContainText("Shipping 4.2 today");
  await expect(card(other).getByRole("button", { name: "Discard" })).toBeVisible();

  await card(page).getByRole("button", { name: "Discard" }).click();
  await expect(card(page)).toContainText("Discarded");
  await expect(card(other)).toContainText("Discarded");
  await expect(card(other).getByRole("button")).toHaveCount(0);
});

test("cards.50 a send card shows Slack's name for its id, the bot's word when it differs, and says when Slack gave none", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await ask(page);
  await expect(card(page)).toHaveCount(8);
  const [lena, eng, unseen, dm, rahul, rahulDm, priya, priyaDm] = [0, 1, 2, 3, 4, 5, 6, 7].map(
    (n) => card(page).nth(n),
  );
  const unchecked = "Slack hasn’t shown Reef a name for this id, so the name isn’t checked";
  await expect(lena).toContainText("Lena Ortiz · U_LENA");
  await expect(lena.getByText("The bot wrote “Priya Shah”")).toBeVisible();
  await expect(eng).toContainText("#eng · C_ENG");
  await expect(eng.getByText(/The bot wrote/)).toHaveCount(0);
  await expect(eng.getByText(unchecked)).toHaveCount(0);
  await expect(unseen).toContainText("Sam · U_NEW");
  await expect(unseen.getByText(unchecked)).toBeVisible();
  await expect(dm).toContainText("Bhanu; Priya Shah · D_PRIYA");
  await expect(dm.getByText(/The bot wrote|isn’t checked/)).toHaveCount(0);
  for (const wrong of [rahul, rahulDm]) {
    await expect(wrong).toContainText("Shah, Priya · ");
    await expect(wrong.getByText("The bot wrote “Shah, Rahul”")).toBeVisible();
  }
  for (const right of [priya, priyaDm]) {
    await expect(right).toContainText("Shah, Priya · ");
    await expect(right.getByText(/The bot wrote/)).toHaveCount(0);
  }
  await page.screenshot({ path: "test-results/cards-names.png" });

  await lena.getByRole("button", { name: "Send" }).click();
  await expect(lena).toHaveText(/^Sent to Lena Ortiz · \d{1,2}:\d{2}$/);
});

test("cards.78 a send card to the owner's own id says You, and warns only when the bot gave another person's name", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await ask(page);
  await expect(card(page)).toHaveCount(3);
  const [mine, other, unseen] = [0, 1, 2].map((n) => card(page).nth(n));
  const warning = /The bot wrote|isn’t checked/;
  await expect(mine).toContainText("You · U_BHANU");
  await expect(mine.getByText(warning)).toHaveCount(0);
  await expect(other).toContainText("You · U_BHANU");
  await expect(other.getByText("The bot wrote “Priya Shah”")).toBeVisible();
  await expect(unseen).toContainText("Sam · U_NEW");
  await expect(
    unseen.getByText("Slack hasn’t shown Reef a name for this id, so the name isn’t checked"),
  ).toBeVisible();
});

test("cards.56 a job card shows the ref, checks and limits its brief has", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  // backend/e2e/ui_fixtures_test.go seeds the four cards.
  await expect(card(page)).toHaveCount(4);
  const [all, usd, minutes, none] = [0, 1, 2, 3].map((n) => card(page).nth(n));
  const row = (on: typeof all, label: string) =>
    on.getByText(label, { exact: true }).locator("xpath=following-sibling::span");
  await expect(all).toContainText("Not started yet");
  await expect(row(all, "From")).toHaveText("release/4.2");
  await expect(row(all, "Checks")).toHaveText("go test ./...\nmake lint", { useInnerText: true });
  await expect(row(all, "Limits")).toHaveText("60 min · $5");
  await expect(row(usd, "Limits")).toHaveText("$2.5");
  await expect(row(minutes, "Limits")).toHaveText("15 min");
  await expect(usd.getByText(/^(From|Checks)$/)).toHaveCount(0);
  await expect(none).toContainText("Tidy the readme");
  await expect(none.getByText(/^(From|Checks|Limits)$/)).toHaveCount(0);
  await all.screenshot({ path: "test-results/cards-job-brief.png" });
});

test("cards.61 a pending card says it has not happened, under a reply that says it has", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await ask(page);
  const reply = page.locator('[data-from="bot"]').filter({ hasText: "Sent it to the eng team." });
  await expect(reply).toBeVisible();
  await expect(card(page)).toContainText("Not sent yet");
});

test("chat.31 a Slack send card shows the Slack logo before Slack message", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await ask(page);

  const title = card(page).getByText("Slack message", { exact: true });
  await expect(title).toBeVisible();
  const logo = card(page).locator('svg[viewBox="0 0 54 54"]');
  await expect(logo).toBeVisible();
  const [at, over] = [await logo.boundingBox(), await title.boundingBox()];
  expect(at && over && at.x + at.width <= over.x).toBe(true);
  await expect(logo.locator("path").first()).toHaveAttribute("fill", "var(--color-slack-pink)");
  await expect(card(page).getByText("Not sent yet", { exact: true })).toBeVisible();
  await page.screenshot({ path: "test-results/cards-send.png" });
});

test("cards.19 an ended card shrinks to one line; a stale one's Redraft asks the bot again", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await ask(page);
  const sent = card(page).first();
  await sent.getByRole("button", { name: "Send" }).click();
  await expect(sent).toHaveText(/^Sent to Eng team · \d{1,2}:\d{2}$/);
  await expect(sent.getByRole("button")).toHaveCount(0);
  await expect(sent).toHaveCSS("color", "rgb(126, 224, 164)");
  await expect(sent.locator("svg")).toHaveCount(1);
  expect((await sent.boundingBox())?.height).toBeLessThanOrEqual(36);

  await ask(page);
  await expect(card(page)).toHaveCount(2);
  const dropped = card(page).last();
  await dropped.getByRole("button", { name: "Discard" }).click();
  await expect(dropped).toHaveText("Discarded");
  await expect(dropped).toHaveCSS("color", "rgb(163, 163, 168)");

  // The click's run sends other words than the card's, so nothing goes out and the card ends red.
  await ask(page);
  await expect(card(page)).toHaveCount(3);
  const refused = card(page).last();
  await refused.getByRole("button", { name: "Send" }).click();
  await expect(refused).toHaveText(
    "Not done — the send run tried a different channel or text, or made no call; nothing was sent",
  );
  await expect(refused.getByRole("button")).toHaveCount(0);
  await expect(refused).toHaveCSS("color", "rgb(241, 154, 157)");
  await page.screenshot({ path: "test-results/cards-outcomes.png" });

  // A persona card goes stale when the persona changes under it; Redraft asks the bot again.
  const reefBot = await botId(page, reef);
  await page.request.patch(reef.api(`/api/bots/${reefBot}`), {
    data: { persona: "You keep Sam on top of Slack." },
  });
  await page.getByRole("textbox", { name: "Message" }).fill("Track #releases too");
  await page.getByRole("button", { name: "Send" }).click();
  const persona = card(page).filter({ hasText: "Job and voice" });
  await expect(persona.getByRole("button", { name: "Set" })).toBeVisible();
  await page.request.patch(reef.api(`/api/bots/${reefBot}`), {
    data: { persona: "You keep Sam on top of email." },
  });
  await persona.getByRole("button", { name: "Set" }).click();
  const stale = card(page).filter({ hasText: "Stale — redraft?" });
  await expect(stale).toHaveCSS("color", "rgb(245, 199, 106)");
  await stale.getByRole("button", { name: "Redraft" }).click();
  await expect(page.locator('[data-from="owner"]').last()).toHaveText("Redraft it.");
  await expect(
    page.locator('[data-from="bot"]').filter({ hasText: "Okay, redrafting." }),
  ).toBeVisible();
});

test("cards.5 a send reefd stopped on is shown as May have been sent, with no buttons", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const unsure = card(page);
  await expect(unsure).toHaveText("May have been sent — check Slack");
  await expect(unsure.getByRole("button")).toHaveCount(0);
  await expect(unsure).toHaveCSS("color", "rgb(245, 199, 106)");
});

test("cards.20 a persona card highlights what it adds to the persona", async ({ page, reef }) => {
  await open(page, reef);
  const reefBot = await botId(page, reef);
  await page.request.patch(reef.api(`/api/bots/${reefBot}`), {
    data: { persona: "You keep Sam on top of Slack." },
  });
  await page.getByRole("textbox", { name: "Message" }).fill("Track #releases too");
  await page.getByRole("button", { name: "Send" }).click();
  const persona = card(page).filter({ hasText: "Job and voice" });
  await expect(persona.locator("mark")).toHaveText("You also track #releases.");
  await expect(persona.locator("mark")).toHaveCSS("color", "rgb(183, 239, 205)");
  await expect(persona).toContainText("You keep Sam on top of Slack.");
  await expect(persona.locator("mark").filter({ hasText: "You keep Sam" })).toHaveCount(0);
});

test("cards.27 an ended card's line sits centred in the chat column", async ({ page, reef }) => {
  await open(page, reef);
  await ask(page);
  await card(page).getByRole("button", { name: "Discard" }).click();
  const line = page.locator('[data-card][data-state="discarded"]');
  await expect(line).toHaveText("Discarded");
  const middle = async (selector: string) => {
    const box = await page.locator(selector).first().boundingBox();
    return box ? box.x + box.width / 2 : Number.NaN;
  };
  const words = await line.evaluate((el) => {
    const box = el.getBoundingClientRect();
    return box.x + box.width / 2;
  });
  expect(Math.abs(words - (await middle('[role="log"] > div')))).toBeLessThan(1);
  const width = (await line.boundingBox())?.width ?? 0;
  expect(width).toBeLessThan(300);
  await page.screenshot({ path: "test-results/cards-ended-centred.png" });
});

// cards.21 to cards.24 share one model script: three me.md changes (add "Likes oat milk", replace
// "Reviews PRs at 9" with "Reviews PRs at 10", add "Prefers tea"), then a text reply. me.md starts
// with the line "Reviews PRs at 9". cards.23 has reef.hook() rewrite me.md so that line is gone.
// The bot reads #eng first, so the three wait.
const meHead = "# Me: who the owner is and how they like things\n";
const day = String.raw`\d{4}-\d{2}-\d{2}`;

const stack = (page: Page) => page.locator("article[data-card]");

async function askStack(page: Page, reef: Reef) {
  await open(page, reef);
  await page.getByRole("textbox", { name: "Message" }).fill("Update my notes");
  await page.getByRole("button", { name: "Send" }).click();
  await expect(stack(page)).toContainText("1 of 3");
}

async function meText(page: Page, reef: Reef): Promise<string> {
  return (await (await page.request.get(reef.api("/api/shared-memory/me.md"))).json()).text;
}

test("cards.21 pending me.md cards after one message show as one card that steps through them", async ({
  page,
  reef,
}) => {
  await askStack(page, reef);
  await expect(card(page)).toHaveCount(1);
  await expect(stack(page).getByText("Wants to remember this", { exact: true })).toBeVisible();
  await expect(stack(page)).toContainText("Likes oat milk");
  await expect(stack(page).getByRole("button", { name: "Back" })).toBeDisabled();
  await page.screenshot({ path: "test-results/cards-stack.png" });

  await stack(page).getByRole("button", { name: "Next" }).click();
  await expect(stack(page)).toContainText("2 of 3");
  await expect(stack(page)).toContainText("Reviews PRs at 10");
  await expect(stack(page)).toContainText("Replaces: Reviews PRs at 9");
  await expect(
    stack(page).getByText("Wants to change what it remembers", { exact: true }),
  ).toBeVisible();

  await stack(page).getByRole("button", { name: "Edit", exact: true }).click();
  await expect(stack(page).getByRole("textbox", { name: "Card text" })).toHaveValue(
    "Reviews PRs at 10",
  );
  await stack(page).getByRole("button", { name: "Cancel" }).click();

  await stack(page).getByRole("button", { name: "Next" }).click();
  await expect(stack(page)).toContainText("3 of 3");
  await expect(stack(page)).toContainText("Prefers tea");
  await expect(stack(page).getByRole("button", { name: "Next" })).toBeDisabled();
  for (const name of ["Approve", "Edit", "Discard", "Approve all", "Discard all"]) {
    await expect(stack(page).getByRole("button", { name, exact: true })).toBeVisible();
  }

  await stack(page).getByRole("button", { name: "Back" }).click();
  await expect(stack(page)).toContainText("2 of 3");
  await expect(stack(page)).toContainText("Reviews PRs at 10");
  await expect(card(page)).toHaveCount(1);
});

test("cards.22 answering the change on screen ends that card alone and the stack shows the next", async ({
  page,
  reef,
}) => {
  await askStack(page, reef);
  await stack(page).getByRole("button", { name: "Approve", exact: true }).click();
  await expect(card(page).first()).toHaveText("Remembered");
  await expect(stack(page)).toHaveCount(1);
  await expect(stack(page)).toContainText("1 of 2");
  await expect(stack(page)).toContainText("Reviews PRs at 10");

  await stack(page).getByRole("button", { name: "Next" }).click();
  await expect(stack(page)).toContainText("2 of 2");
  await expect(stack(page)).toContainText("Prefers tea");
  await stack(page).getByRole("button", { name: "Discard", exact: true }).click();
  await expect(card(page).nth(2)).toHaveText("Discarded"); // after the change still stacked

  await expect(stack(page)).toContainText("Reviews PRs at 10");
  await expect(stack(page)).not.toContainText(" of ");
  await expect(stack(page).getByRole("button", { name: /Back|Next|all/ })).toHaveCount(0);
  await expect(stack(page).getByRole("button", { name: "Approve", exact: true })).toBeVisible();
  await expect(card(page)).toHaveCount(3);
  expect(await meText(page, reef)).toMatch(
    new RegExp(`^${meHead}- Reviews PRs at 9\\n- ${day}: Likes oat milk\\n$`),
  );
});

test("cards.23 Approve all applies the stacked changes in order, each with its own outcome", async ({
  page,
  reef,
}) => {
  await askStack(page, reef);
  await reef.hook(); // a bot rewrites me.md
  let go = () => {};
  const held = new Promise<void>((resolve) => {
    go = resolve;
  });
  let goLast = () => {};
  const last = new Promise<void>((resolve) => {
    goLast = resolve;
  });
  // The clicks come one after another: me.md can't be written for the first, and can again for
  // the last, which waits until the test lets it go.
  let answered = 0;
  await page.route("**/api/bots/*/cards/*", async (route) => {
    await held;
    if (answered === 0) await reef.hook("break");
    if (answered === 2) {
      await last;
      await reef.hook("mend");
    }
    answered++;
    await route.continue();
  });
  await stack(page).getByRole("button", { name: "Approve all" }).click();
  for (const name of ["Approve", "Edit", "Discard", "Back", "Next"]) {
    await expect(stack(page).getByRole("button", { name, exact: true })).toBeDisabled();
  }
  go();

  // Two changes have ended, so the last one shows alone, while its answer is held.
  await expect(card(page).nth(1)).toContainText("Stale — redraft?");
  await expect(stack(page)).toHaveCount(1);
  await expect(stack(page)).not.toContainText(" of ");
  for (const name of ["Approve", "Edit", "Discard"]) {
    await expect(stack(page).getByRole("button", { name, exact: true })).toBeDisabled();
  }
  goLast();

  await expect(card(page)).toHaveCount(3);
  await expect(card(page).nth(0)).toHaveText("Not done — me.md could not be written");
  await expect(card(page).nth(0)).toHaveCSS("color", "rgb(241, 154, 157)");
  await expect(card(page).nth(1)).toContainText("Stale — redraft?");
  await expect(card(page).nth(2)).toHaveText("Remembered");
  await expect(stack(page)).toHaveCount(0);
  expect(await meText(page, reef)).toMatch(
    new RegExp(`^${meHead}- Reviews PRs at noon\\n- ${day}: Prefers tea\\n$`),
  );
});

test("cards.34 a failed last answer of Approve all shows its error under the card", async ({
  page,
  reef,
}) => {
  await askStack(page, reef);
  let answered = 0;
  await page.route("**/api/bots/*/cards/*", (route) =>
    answered++ < 2
      ? route.continue()
      : route.fulfill({ status: 500, json: { error: "database is locked" } }),
  );
  await stack(page).getByRole("button", { name: "Approve all" }).click();

  await expect(card(page).nth(0)).toHaveText("Remembered");
  await expect(card(page).nth(1)).toHaveText("Remembered");
  await expect(page.getByRole("alert")).toHaveText(
    "Couldn't do that: Something went wrong in Reef. Try again.",
  );
  await expect(stack(page)).toHaveCount(1);
  await expect(stack(page)).not.toContainText(" of ");
  await expect(stack(page).getByRole("button", { name: "Approve", exact: true })).toBeEnabled();
  await expect(stack(page).getByRole("button", { name: "Discard", exact: true })).toBeEnabled();
});

test("cards.24 Discard all discards every stacked change", async ({ page, reef }) => {
  await askStack(page, reef);
  await stack(page).getByRole("button", { name: "Discard all" }).click();

  await expect(card(page)).toHaveCount(3);
  for (const i of [0, 1, 2]) await expect(card(page).nth(i)).toHaveText("Discarded");
  await expect(stack(page)).toHaveCount(0);
  expect(await meText(page, reef)).toBe(`${meHead}- Reviews PRs at 9\n`);
});

test("cards.25 pending me.md cards after different messages stack apart", async ({
  page,
  reef,
}) => {
  // backend/e2e/ui_test.go seeds two waiting changes after each of two messages, past the
  // snapshot's window, so all four follow the chat's end until their messages load.
  await open(page, reef);
  await expect(stack(page)).toHaveCount(2);
  await expect(stack(page).nth(0)).toContainText("1 of 2");
  await expect(stack(page).nth(1)).toContainText("1 of 2");
});

test("cards.45 a card shows under the reply that introduces it, and an edit begun before the reply stays open", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await ask(page);
  await card(page).getByRole("button", { name: "Edit" }).click();
  const text = card(page).getByRole("textbox", { name: "Card text" });
  await text.fill("Shipping 4.2 at noon");
  await reef.release();
  const reply = page.locator('[data-from="bot"]').filter({ hasText: "Card's up." });
  await expect(reply).toBeVisible();
  await expect(text).toHaveValue("Shipping 4.2 at noon");
  await expect(text).toBeFocused();
  const under = async () =>
    ((await card(page).boundingBox())?.y ?? 0) - ((await reply.boundingBox())?.y ?? 0);
  expect(await under()).toBeGreaterThan(0);
  await page.reload();
  await expect(card(page)).toBeVisible();
  expect(await under()).toBeGreaterThan(0);
});

test("cards.46 while a card is sending, Edit and Discard stay in place, disabled", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await ask(page);
  const edit = card(page).getByRole("button", { name: "Edit" });
  const discard = card(page).getByRole("button", { name: "Discard" });
  await expect(discard).toBeEnabled();
  await card(page).getByRole("button", { name: "Send" }).click();
  await expect(card(page).getByRole("button", { name: "Sending…" })).toBeDisabled();
  await expect(edit).toBeDisabled();
  await expect(discard).toBeDisabled();
  await page.screenshot({ path: "test-results/card-sending.png" });
  await reef.release();
  await expect(card(page)).toHaveText(/^Sent to Eng team · \d{1,2}:\d{2}$/);
});

test("cards.79 a card replaced while the owner edits it keeps their text under its line", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await ask(page);
  await card(page).getByRole("button", { name: "Edit" }).click();
  await card(page).getByRole("textbox", { name: "Card text" }).fill("Shipping 4.2, my own words");
  await page.getByRole("textbox", { name: "Message" }).fill("make it noon");
  await page.keyboard.press("Enter");
  await expect(card(page)).toHaveCount(2);
  await expect(card(page).first()).toHaveText("Replaced by a newer card");
  await expect(page.getByText("Your edit, not sent")).toBeVisible();
  await expect(page.getByText("Shipping 4.2, my own words")).toBeVisible();
  await expect(card(page).last()).toContainText("Shipping 4.2 at noon");
  await page.screenshot({ path: "test-results/card-edit-replaced.png" });
});
