import { expect, type Locator, type Page, test } from "@playwright/test";

// backend/e2e/ui_test.go sets REEF_URL and names the owner Sam. claude.1, claude.2 and claude.3
// have a fake claude that REEF_HOOK?state=… makes missing, signed out, too old, unchecked or working;
// settings.8 has the fake Slack connected, and REEF_HOOK takes it down. None calls the model.
const reefUrl = process.env.REEF_URL ?? "";

async function claudeIs(page: Page, state: string) {
  const res = await page.request.get(`${process.env.REEF_HOOK}?state=${state}`);
  expect(res.ok()).toBe(true);
}

async function settings(page: Page, section?: string): Promise<Locator> {
  await page.goto(reefUrl);
  await page.getByRole("button", { name: "Settings" }).click();
  const dialog = page.getByRole("dialog", { name: "Settings" });
  if (section) {
    await dialog
      .getByRole("navigation", { name: "Settings sections" })
      .getByRole("button", { name: section })
      .click();
    await expect(dialog.getByRole("heading", { name: section, level: 2 })).toBeVisible();
  }
  return dialog;
}

test("settings.1 the gear opens Settings with its six sections in order, each opening its page", async ({
  page,
}) => {
  const dialog = await settings(page);
  const nav = dialog.getByRole("navigation", { name: "Settings sections" });
  const names = ["General", "Claude", "Connections", "Coding agent", "Shared memory", "Usage"];
  await expect(nav.getByRole("button")).toHaveText(names);
  await expect(dialog.getByRole("heading", { name: "General", level: 2 })).toBeVisible();
  for (const name of names) {
    await nav.getByRole("button", { name }).click();
    await expect(nav.getByRole("button", { name })).toHaveAttribute("aria-current", "page");
    await expect(dialog.getByRole("heading", { name, level: 2 })).toBeVisible();
  }
});

test("settings.2 General has Your name first, the data folder with Show in Finder, and the version", async ({
  page,
}) => {
  const dialog = await settings(page, "General");
  await expect(dialog.getByRole("textbox", { name: "Your name" })).toHaveValue("Sam");
  await expect(dialog.getByText("Data folder")).toBeVisible();
  await expect(dialog.getByText(/^\/.+|^~\/.+/).first()).toBeVisible();
  await expect(dialog.getByRole("button", { name: "Show in Finder" })).toBeVisible();
  await expect(dialog.getByText(/^Reef \d+\.\d+\.\d+$/)).toBeVisible();
  await expect(dialog.getByText(/import/i)).toHaveCount(0);
  for (const gone of ["Open at login", "Updates", "Check now"]) {
    await expect(dialog.getByText(gone, { exact: true })).toHaveCount(0);
  }
});

test("settings.3 the name saves 500 ms after typing stops and on blur, shows in the sidebar and persona, and survives a reload", async ({
  page,
}) => {
  const puts: { at: number; body: { name: string; from: string } }[] = [];
  page.on("request", (req) => {
    if (req.method() === "PUT" && new URL(req.url()).pathname === "/api/owner") {
      puts.push({ at: Date.now(), body: req.postDataJSON() });
    }
  });
  await page.goto(reefUrl);
  await page.request.patch(new URL("/api/bots/1", reefUrl).href, {
    data: { persona: "You help Sam plan the week." },
  });
  const dialog = await settings(page, "General");
  const name = dialog.getByRole("textbox", { name: "Your name" });
  const sidebar = page.getByRole("navigation", { name: "Bots" });

  await name.selectText();
  await name.pressSequentially("Ale", { delay: 150 });
  const lastKeyAt = Date.now();
  await name.press("x");
  expect(puts).toHaveLength(0);
  await expect.poll(() => puts.length).toBe(1);
  expect(puts[0].at - lastKeyAt).toBeGreaterThanOrEqual(480);
  expect(puts[0].body).toEqual({ name: "Alex", from: "" });
  await expect(sidebar.getByText("Alex", { exact: true })).toBeVisible();

  await name.fill("Robin");
  const blurredAt = Date.now();
  await name.blur();
  await expect.poll(() => puts.length).toBe(3);
  expect(puts[1].at - blurredAt).toBeLessThan(300);
  expect(puts[2].at - blurredAt).toBeLessThan(300);
  expect(puts[2].body).toEqual({ name: "Robin", from: "Sam" });
  await expect(sidebar.getByText("Robin", { exact: true })).toBeVisible();

  await page.keyboard.press("Escape");
  await page.getByRole("button", { name: "Reef" }).click();
  const drawer = page.getByRole("complementary", { name: "Bot", exact: true });
  await expect(drawer.getByRole("textbox", { name: "Persona" })).toHaveValue(
    "You help Robin plan the week.",
  );
  await page.reload();
  await expect(sidebar.getByText("Robin", { exact: true })).toBeVisible();
});

async function persona(page: Page): Promise<string> {
  const res = await page.request.get(new URL("/api/bots", reefUrl).href);
  return (await res.json()).find((b: { id: number }) => b.id === 1).persona;
}

async function nameAndPersona(page: Page, text: string) {
  const api = (path: string) => new URL(path, reefUrl).href;
  await page.goto(reefUrl);
  const put = await page.request.put(api("/api/owner"), { data: { name: "Sam", from: "" } });
  expect(put.ok()).toBe(true);
  await page.request.patch(api("/api/bots/1"), { data: { persona: text } });
}

test("settings.12 a half-typed name leaves the personas alone: typing I, a pause, then an", async ({
  page,
}) => {
  await nameAndPersona(page, "You help Sam. I mean it.");
  const dialog = await settings(page, "General");
  const name = dialog.getByRole("textbox", { name: "Your name" });
  const owner = async () =>
    (await (await page.request.get(new URL("/api/owner", reefUrl).href)).json()).name;

  await name.selectText();
  await name.pressSequentially("I");
  await expect.poll(owner).toBe("I");
  expect(await persona(page)).toBe("You help Sam. I mean it.");
  await name.pressSequentially("an");
  await expect.poll(owner).toBe("Ian");
  expect(await persona(page)).toBe("You help Sam. I mean it.");
  await name.blur();
  await expect.poll(() => persona(page)).toBe("You help Ian. I mean it.");
});

test("settings.12 closing Settings with the name field focused renames the personas", async ({
  page,
}) => {
  await nameAndPersona(page, "You help Sam. Sam's week first.");
  const dialog = await settings(page, "General");
  await dialog.getByRole("textbox", { name: "Your name" }).fill("Alex");
  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
  await expect.poll(() => persona(page)).toBe("You help Alex. Alex's week first.");
});

test("settings.8 Connections shows Slack as a tile with its state, and Check again in its menu shows the new one", async ({
  page,
}) => {
  const dialog = await settings(page, "Connections");
  const tile = dialog.getByRole("region", { name: "Slack" });
  await expect(tile.getByText("Connected")).toBeVisible();
  await page.request.get(process.env.REEF_HOOK ?? ""); // the connector goes down
  await tile.getByRole("button", { name: "More for Slack" }).click();
  await tile.getByRole("menuitem", { name: "Check again" }).click();
  await expect(tile.getByRole("menu")).toHaveCount(0);
  await expect(tile.getByText("Couldn't reach Slack")).toBeVisible();
  for (const gone of ["Manage", "Used by", "Last read"]) {
    await expect(dialog.getByText(gone)).toHaveCount(0);
  }
});

test("settings.9 Shared memory opens me.md in the editor; Save writes it with no card", async ({
  page,
}) => {
  const dialog = await settings(page, "Shared memory");
  await expect(dialog.getByText("people.md")).toBeVisible();
  await expect(dialog.getByText(/Me: who the owner is .* · 1 line$/)).toBeVisible();
  await dialog.getByRole("button", { name: "Edit me.md" }).click();
  const editor = page.getByRole("dialog", { name: "me.md" });
  const text = editor.getByRole("textbox", { name: "me.md" });
  await expect(text).toHaveValue("# Me: who the owner is and how they like things\n");
  await text.fill("# Me: who the owner is and how they like things\n- Prefers DMs\n");
  await editor.getByRole("button", { name: "Save" }).click();
  await expect(editor).toBeHidden();
  await expect(dialog.getByText(/Me: who the owner is .* · 2 lines$/)).toBeVisible();

  await dialog.getByRole("button", { name: "Edit me.md" }).click();
  await expect(text).toHaveValue(
    "# Me: who the owner is and how they like things\n- Prefers DMs\n",
  );
  await editor.getByRole("button", { name: "Cancel" }).click();
  await page.keyboard.press("Escape");
  await expect(page.getByText("Reef wants")).toHaveCount(0);
});

test("settings.13 the editor keeps unsaved text when the file changes; Save says the file changed, and Reload shows its new text", async ({
  page,
}) => {
  const head = "# Me: who the owner is and how they like things\n";
  const dialog = await settings(page, "Shared memory");
  await dialog.getByRole("button", { name: "Edit me.md" }).click();
  const editor = page.getByRole("dialog", { name: "me.md" });
  const text = editor.getByRole("textbox", { name: "me.md" });
  await text.fill(`${head}- Mine\n`);
  await page.request.get(process.env.REEF_HOOK ?? ""); // a bot writes me.md
  await page.evaluate(() => window.dispatchEvent(new Event("visibilitychange")));

  await editor.getByRole("button", { name: "Save" }).click();
  await expect(editor.getByRole("alert")).toHaveText("me.md changed since you opened it");
  await expect(text).toHaveValue(`${head}- Mine\n`);
  await editor.getByRole("button", { name: "Reload" }).click();
  await expect(text).toHaveValue(`${head}- A bot wrote this\n`);
  await expect(editor.getByRole("alert")).toHaveCount(0);
  await expect(editor.getByRole("button", { name: "Reload" })).toHaveCount(0);

  await text.fill(`${head}- A bot wrote this\n- Mine\n`);
  await editor.getByRole("button", { name: "Save" }).click();
  await expect(editor).toBeHidden();
  await dialog.getByRole("button", { name: "Edit me.md" }).click();
  await expect(text).toHaveValue(`${head}- A bot wrote this\n- Mine\n`);
});

test("settings.10 the Daily tidy row shows its time and that it hasn't run yet", async ({
  page,
}) => {
  const dialog = await settings(page, "Shared memory");
  await expect(dialog.getByText("Daily tidy")).toBeVisible();
  await expect(dialog.getByText("03:00 · Not run yet")).toBeVisible();
});

test("claude.1 Settings › Claude is one card: sign-in, then Version and Path, with no model pickers", async ({
  page,
}) => {
  const dialog = await settings(page, "Claude");
  await expect(dialog.getByText("Claude Code", { exact: true })).toBeVisible();
  await expect(dialog.getByText("Signed in · API key")).toBeVisible();
  await expect(dialog.getByText("Ready")).toBeVisible();
  await expect(dialog.getByText("2.1.340")).toBeVisible();
  await expect(dialog.getByText("Needs 2.1.332 or newer")).toBeVisible();
  await expect(dialog.getByText(/\/claude$/)).toBeVisible();
  await expect(dialog.getByRole("radio")).toHaveCount(0);
  await expect(dialog.getByRole("textbox")).toHaveCount(0);
});

test("claude.2 Check again in the card's menu checks claude again and shows its state, no reload", async ({
  page,
}) => {
  const dialog = await settings(page, "Claude");
  await expect(dialog.getByRole("alert")).toContainText(
    "Claude Code 2.1.300 is too old: Reef needs 2.1.332 or newer.",
  );
  await expect(dialog.getByRole("alert").getByText("claude update")).toBeVisible();
  await claudeIs(page, "working");
  await dialog.getByRole("button", { name: "More for Claude Code" }).click();
  await dialog.getByRole("menuitem", { name: "Check again" }).click();
  await expect(dialog.getByText("Ready")).toBeVisible();
  await expect(dialog.getByText("2.1.340")).toBeVisible();
  await expect(dialog.getByRole("alert")).toHaveCount(0);
});

test("claude.3 Settings › Claude says when claude is missing, signed out, too old or couldn't be checked, with the fix", async ({
  page,
}) => {
  const dialog = await settings(page, "Claude");
  const problem = dialog.getByRole("alert");
  const check = async () => {
    await dialog.getByRole("button", { name: "More for Claude Code" }).click();
    await dialog.getByRole("menuitem", { name: "Check again" }).click();
  };
  await expect(dialog.getByText("Not installed")).toBeVisible();
  await expect(problem).toContainText("Claude Code isn't installed on this Mac.");
  await expect(problem.getByText("curl -fsSL https://claude.ai/install.sh | bash")).toBeVisible();

  await claudeIs(page, "signed-out");
  await check();
  await expect(dialog.getByText("Signed out", { exact: true })).toBeVisible();
  await expect(problem).toContainText("Claude Code isn't signed in.");
  await expect(problem.getByText("claude auth login")).toBeVisible();

  await claudeIs(page, "old");
  await check();
  await expect(problem).toContainText(
    "Claude Code 2.1.300 is too old: Reef needs 2.1.332 or newer.",
  );
  await expect(problem.getByText("claude update", { exact: true })).toBeVisible();
  await expect(dialog.getByText("Needs you")).toBeVisible();

  await claudeIs(page, "unchecked");
  await check();
  await expect(dialog.getByText("Couldn't check", { exact: true })).toBeVisible();
  await expect(dialog.getByText("Ready")).toHaveCount(0);
  await expect(problem).toContainText("Reef couldn't check Claude Code (exit status 1).");
  await expect(problem.getByText("claude --version", { exact: true })).toBeVisible();
});

test("usage.1 Usage is labelled as API-equivalent cost, with its tiles, days and bots", async ({
  page,
}) => {
  const dialog = await settings(page, "Usage");
  await expect(
    dialog.getByText(
      "API-equivalent cost, from Claude's own numbers. On a subscription, this isn't what you pay.",
    ),
  ).toBeVisible();
  for (const tile of ["Today", "Last 7 days", "Coding jobs"]) {
    await expect(dialog.getByRole("term").filter({ hasText: tile })).toBeVisible();
  }
  await expect(
    dialog.getByRole("list", { name: "Cost per day" }).getByRole("listitem"),
  ).toHaveCount(7);
  await expect(dialog.getByRole("list", { name: "Cost per bot" }).getByRole("listitem")).toHaveText(
    [/^Reef\s*\$0\.42$/],
  );
});
