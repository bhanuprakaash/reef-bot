import type { Locator, Page } from "@playwright/test";
import { expect, opened, type Reef, test } from "./fixtures";

// backend/e2e/ui_test.go names the owner Sam. claude.1, claude.2 and claude.3
// have a fake claude that reef.hook(state) makes missing, signed out, too old, unchecked or working;
// settings.37 and settings.38 have a fake Slack, not signed in. None calls the model.
// settings.23 has a job running and a held reply, so a run is open; reef.release() lets it go.
// usage.6 has the seeded bot with a run of 0.42 and a job of 2.50 (its session 2.00, its verifier 0.50).
test.use({ viewport: { width: 1440, height: 900 } });

const shot = (page: Page, name: string) =>
  page.screenshot({ path: `test-results/settings-${name}.png` });

// Shoot a dialog once its open motion and the chips' colour transitions have ended.
const settled = (el: Locator) =>
  el.evaluate((node) => Promise.all(node.getAnimations({ subtree: true }).map((a) => a.finished)));

async function settings(page: Page, reef: Reef, section?: string): Promise<Locator> {
  await page.goto(reef.url);
  await page.getByRole("button", { name: "Settings" }).click();
  const dialog = page.getByRole("dialog", { name: "Settings" });
  await opened(dialog);
  if (section) {
    await dialog
      .getByRole("navigation", { name: "Settings sections" })
      .getByRole("button", { name: section })
      .click();
    await expect(dialog.getByRole("heading", { name: section, level: 2 })).toBeVisible();
  }
  return dialog;
}

test("settings.39 Settings is a 1040×760 dialog with icons in its nav: General, Claude, Connections, Reef agent, Shared memory, Usage, Backups", async ({
  page,
  reef,
}) => {
  const dialog = await settings(page, reef);
  const box = await dialog.boundingBox();
  expect(box?.width).toBe(1040);
  expect(box?.height).toBe(760);
  const nav = dialog.getByRole("navigation", { name: "Settings sections" });
  expect((await nav.boundingBox())?.width).toBe(232);
  const names = [
    "General",
    "Claude",
    "Connections",
    "Reef agent",
    "Shared memory",
    "Usage",
    "Backups",
  ];
  await expect(nav.getByRole("button")).toHaveText(names);
  await expect(nav.getByRole("button").locator("svg")).toHaveCount(names.length);
  await expect(dialog.getByRole("heading", { name: "General", level: 2 })).toBeVisible();
  for (const name of names) {
    await nav.getByRole("button", { name }).click();
    await expect(nav.getByRole("button", { name })).toHaveAttribute("aria-current", "page");
    const title = dialog.getByRole("heading", { name, level: 2 });
    await expect(title).toBeVisible();
    await expect(title.locator("xpath=../..").locator("p")).toHaveCount(0);
    await expect(dialog.getByText("Coding agent", { exact: true })).toHaveCount(0);
    await shot(page, `settings-title-${name.replace(" ", "-").toLowerCase()}`);
  }
  await dialog.getByRole("button", { name: "Close settings" }).click();
  await expect(dialog).toBeHidden();
});

test("settings.15 General has Your name as text beside the avatar slot with Edit, then the data folder with Show in Finder, then the version", async ({
  page,
  reef,
}) => {
  const dialog = await settings(page, reef, "General");
  await expect(dialog.getByText("Your name", { exact: true })).toBeVisible();
  await expect(dialog.getByText("Sam", { exact: true })).toBeVisible();
  await expect(dialog.getByRole("textbox")).toHaveCount(0);
  await expect(dialog.getByRole("button", { name: "Edit" })).toBeVisible();
  await expect(dialog.getByText("Data folder")).toBeVisible();
  const path = dialog.getByText(/^\/.+|^~\/.+/).first();
  await expect(path).toBeVisible();
  await expect(path).toHaveCSS("font-family", /Mono/);
  await expect(dialog.getByRole("button", { name: "Show in Finder" })).toBeVisible();
  await expect(dialog.getByText(/^Reef \d+\.\d+\.\d+$/)).toBeVisible();
  const picker = dialog.getByRole("radiogroup", { name: "Avatar" });
  await expect(picker).toBeVisible();
  const down = [
    dialog.getByText("Your name", { exact: true }),
    picker,
    dialog.getByText("Data folder", { exact: true }),
    dialog.getByText(/^Reef \d+\.\d+\.\d+$/),
  ];
  await expect
    .poll(async () => {
      const tops = await Promise.all(down.map(async (el) => (await el.boundingBox())?.y ?? -1));
      return tops.every((top, i) => top >= 0 && (i === 0 || top > tops[i - 1]));
    })
    .toBe(true);
  await expect
    .poll(async () => {
      const slot = await dialog.locator("[data-avatar]").first().boundingBox();
      const name = await dialog.getByText("Sam", { exact: true }).boundingBox();
      return (
        slot !== null &&
        name !== null &&
        slot.x + slot.width <= name.x &&
        slot.y < name.y + name.height &&
        name.y < slot.y + slot.height
      );
    })
    .toBe(true);
  await expect(dialog.getByText(/import/i)).toHaveCount(0);
  for (const gone of ["Open at login", "Updates", "Check now"]) {
    await expect(dialog.getByText(gone, { exact: true })).toHaveCount(0);
  }
  await shot(page, "general");
});

test("settings.19 In the app, General shows Open at login with its hint and a switch for the login item, still off after a reload", async ({
  page,
  reef,
}) => {
  // Stands in for Tauri: the login item is a value in localStorage, so it outlives a reload.
  await page.addInitScript(() => {
    const flag = "reef-test-login-item";
    (window as unknown as { __TAURI_INTERNALS__: object }).__TAURI_INTERNALS__ = {
      invoke: async (cmd: string) => {
        if (cmd === "plugin:autostart|enable") localStorage.setItem(flag, "on");
        if (cmd === "plugin:autostart|disable") localStorage.setItem(flag, "off");
        return (localStorage.getItem(flag) ?? "on") === "on";
      },
    };
  });
  let dialog = await settings(page, reef, "General");
  await expect(dialog.getByText("Open at login", { exact: true })).toBeVisible();
  await expect(dialog.getByText("Routines only run while Reef is running.")).toBeVisible();
  const toggle = () => dialog.getByRole("switch", { name: "Open at login" });
  await expect(toggle()).toHaveAttribute("aria-checked", "true");
  await toggle().click();
  await expect(toggle()).toHaveAttribute("aria-checked", "false");
  dialog = await settings(page, reef, "General");
  await expect(toggle()).toHaveAttribute("aria-checked", "false");
  await shot(page, "open-at-login");
});

declare global {
  interface Window {
    updater: {
      checks: number;
      installs: number;
      relaunches: number;
      found: string;
      failWith: string;
      finish: () => void;
    };
  }
}

// Stands in for Tauri's updater and process plugins. A check finds `found` (none when empty) or
// fails with `failWith`; an install waits for window.updater.finish().
async function updater(page: Page, found = "", failWith = "") {
  await page.addInitScript(
    (start) => {
      const state = { checks: 0, installs: 0, relaunches: 0, ...start, finish: () => {} };
      window.updater = state;
      (window as unknown as { __TAURI_INTERNALS__: object }).__TAURI_INTERNALS__ = {
        transformCallback: () => 0,
        invoke: async (cmd: string) => {
          if (cmd === "plugin:updater|check") {
            state.checks++;
            if (state.failWith) throw state.failWith;
            if (!state.found) return null;
            return { rid: 1, currentVersion: "0.1.0", version: state.found, rawJson: {} };
          }
          if (cmd === "plugin:updater|download_and_install") {
            state.installs++;
            await new Promise<void>((done) => {
              state.finish = done;
            });
          }
          if (cmd === "plugin:process|restart") state.relaunches++;
          return false;
        },
      };
    },
    { found, failWith },
  );
}

const updates = (page: Page) => page.evaluate(() => window.updater);
const busy = async (page: Page, reef: Reef) =>
  (await page.request.get(new URL("/api/busy", reef.url).href)).json();

test("settings.20 In the app, the Version row says Up to date and when it checked; a check runs at start and every 24 h, and Check now checks again", async ({
  page,
  reef,
}) => {
  await updater(page);
  await page.clock.install();
  await page.goto(reef.url);
  await expect.poll(async () => (await updates(page)).checks).toBe(1);
  await page.clock.fastForward(24 * 60 * 60 * 1000);
  await expect.poll(async () => (await updates(page)).checks).toBe(2);

  await page.getByRole("button", { name: "Settings" }).click();
  const dialog = page.getByRole("dialog", { name: "Settings" });
  await expect(dialog.getByText(/^Reef \d+\.\d+\.\d+$/)).toBeVisible();
  const status = dialog.getByText(/^Up to date · checked today \d+:\d\d$/);
  await expect(status).toBeVisible();
  const was = (await status.textContent()) ?? "";
  await shot(page, "version");
  await page.clock.fastForward(2 * 60 * 1000);
  await dialog.getByRole("button", { name: "Check now" }).click();
  await expect.poll(async () => (await updates(page)).checks).toBe(3);
  await expect(status).not.toHaveText(was);
});

test("settings.21 A newer version shows Reef x.y.z is ready with Install; Install says Downloading… and then the app relaunches", async ({
  page,
  reef,
}) => {
  await updater(page, "0.2.0");
  const dialog = await settings(page, reef, "General");
  await expect(dialog.getByText("Reef 0.2.0 is ready")).toBeVisible();
  await dialog.getByRole("button", { name: "Install" }).click();
  await expect(dialog.getByText("Downloading…")).toBeVisible();
  await expect(dialog.getByRole("button", { name: "Install" })).toBeDisabled();
  await expect(dialog.getByText("will stop")).toHaveCount(0);
  expect((await updates(page)).relaunches).toBe(0);
  await page.evaluate(() => window.updater.finish());
  await expect.poll(async () => (await updates(page)).relaunches).toBe(1);
});

test("settings.22 A failed check shows Couldn't check with the error, and Check now checks again", async ({
  page,
  reef,
}) => {
  await updater(page, "", "network unreachable");
  const dialog = await settings(page, reef, "General");
  await expect(dialog.getByText("Couldn't check: network unreachable")).toBeVisible();
  await shot(page, "version-failed");
  await page.evaluate(() => {
    window.updater.failWith = "";
  });
  await dialog.getByRole("button", { name: "Check now" }).click();
  await expect(dialog.getByText(/^Up to date · checked today \d+:\d\d$/)).toBeVisible();
  expect((await updates(page)).checks).toBe(2);
});

test("settings.23 Install with a run and a job running asks first and names them; Cancel installs nothing and leaves them running", async ({
  page,
  reef,
}) => {
  await updater(page, "0.2.0");
  await page.goto(reef.url);
  await page.getByRole("textbox", { name: "Message" }).fill("anything new?");
  await page.getByRole("button", { name: "Send" }).click();
  await expect.poll(() => busy(page, reef)).toEqual({ runs: 1, jobs: 1 });

  await page.getByRole("button", { name: "Settings" }).click();
  const dialog = page.getByRole("dialog", { name: "Settings" });
  const confirm = page.getByRole("dialog", { name: "Install update" });
  await dialog.getByRole("button", { name: "Install" }).click();
  await expect(confirm.getByText("1 job and 1 run will stop")).toBeVisible();
  await shot(page, "version-confirm");
  await confirm.getByRole("button", { name: "Cancel" }).click();
  await expect(confirm).toHaveCount(0);
  await expect(dialog.getByText("Reef 0.2.0 is ready")).toBeVisible();
  expect((await updates(page)).installs).toBe(0);
  expect(await busy(page, reef)).toEqual({ runs: 1, jobs: 1 });

  await dialog.getByRole("button", { name: "Install" }).click();
  await confirm.getByRole("button", { name: "Install" }).click();
  await expect(dialog.getByText("Downloading…")).toBeVisible();
  expect((await updates(page)).installs).toBe(1);
  await page.evaluate(() => window.updater.finish());
  await reef.release();
  await expect.poll(() => busy(page, reef)).toEqual({ runs: 0, jobs: 1 });
});

test("settings.16 Edit turns the name into a focused field; Enter or leaving the field shows text again", async ({
  page,
  reef,
}) => {
  const dialog = await settings(page, reef, "General");
  const name = dialog.getByRole("textbox", { name: "Your name" });
  await dialog.getByRole("button", { name: "Edit" }).click();
  await expect(name).toBeFocused();
  await shot(page, "general-editing");
  await name.fill("Alex");
  await name.press("Enter");
  await expect(name).toHaveCount(0);
  await expect(dialog.getByText("Alex", { exact: true })).toBeVisible();
  await expect(dialog.getByRole("button", { name: "Edit" })).toBeVisible();

  await dialog.getByRole("button", { name: "Edit" }).click();
  await name.fill("Robin");
  await dialog.getByRole("heading", { name: "General", level: 2 }).click();
  await expect(name).toHaveCount(0);
  await expect(dialog.getByText("Robin", { exact: true })).toBeVisible();
});

test("settings.3 the name saves 500 ms after typing stops and on blur, shows in the sidebar, and survives a reload", async ({
  page,
  reef,
}) => {
  const puts: { at: number; body: { name: string; from: string } }[] = [];
  page.on("request", (req) => {
    if (req.method() === "PUT" && new URL(req.url()).pathname === "/api/owner") {
      puts.push({ at: Date.now(), body: req.postDataJSON() });
    }
  });
  await page.goto(reef.url);
  const dialog = await settings(page, reef, "General");
  const name = await editName(dialog);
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
  await page.reload();
  await expect(sidebar.getByText("Robin", { exact: true })).toBeVisible();
});

async function editName(dialog: Locator): Promise<Locator> {
  await dialog.getByRole("button", { name: "Edit" }).click();
  return dialog.getByRole("textbox", { name: "Your name" });
}

async function persona(page: Page, reef: Reef): Promise<string> {
  const res = await page.request.get(new URL("/api/bots", reef.url).href);
  return (await res.json()).find((b: { id: number }) => b.id === 1).persona;
}

async function nameAndPersona(page: Page, reef: Reef, text: string) {
  await page.goto(reef.url);
  const put = await page.request.put(reef.api("/api/owner"), { data: { name: "Sam", from: "" } });
  expect(put.ok()).toBe(true);
  await page.request.patch(reef.api("/api/bots/1"), { data: { persona: text } });
}

test("settings.12 a half-typed name leaves the personas alone: typing I, a pause, then an", async ({
  page,
  reef,
}) => {
  await nameAndPersona(page, reef, "You help Sam. I mean it.");
  const dialog = await settings(page, reef, "General");
  const name = await editName(dialog);
  const owner = async () =>
    (await (await page.request.get(new URL("/api/owner", reef.url).href)).json()).name;

  await name.selectText();
  await name.pressSequentially("I");
  await expect.poll(owner).toBe("I");
  expect(await persona(page, reef)).toBe("You help Sam. I mean it.");
  await name.pressSequentially("an");
  await expect.poll(owner).toBe("Ian");
  expect(await persona(page, reef)).toBe("You help Sam. I mean it.");
  await name.blur();
  await expect.poll(() => persona(page, reef)).toBe("You help Ian. I mean it.");
});

test("settings.12 closing Settings with the name field focused renames the personas", async ({
  page,
  reef,
}) => {
  await nameAndPersona(page, reef, "You help Sam. Sam's week first.");
  const dialog = await settings(page, reef, "General");
  await (await editName(dialog)).fill("Alex");
  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
  await expect.poll(() => persona(page, reef)).toBe("You help Alex. Alex's week first.");
});

test("settings.37 Connections signs Slack in from its 64 px row with its logo and what it reads, shows the team, and signs it out", async ({
  page,
  reef,
}) => {
  let dialog = await settings(page, reef, "Connections");
  const card = dialog.getByRole("region", { name: "Slack" });
  await expect(card.locator("svg").first()).toBeVisible();
  await expect(card.getByText("Channels, DMs, threads")).toBeVisible();
  await expect(dialog.getByRole("region")).toHaveCount(2);
  const height = async () => (await card.boundingBox())?.height;
  await expect(card.getByText("Not signed in")).toBeVisible();
  expect(await height()).toBe(64);
  await shot(page, "connections-signed-out");

  await card.getByRole("button", { name: "Connect Slack" }).click();
  await card.getByRole("textbox", { name: "Client ID" }).fill("1111111111.2222222222");
  await card.getByRole("button", { name: "Connect", exact: true }).click();
  await expect(card.getByText("Finish in your browser")).toBeVisible();
  const link = card.getByRole("link", { name: "Page didn't open?" });
  await page.request.get((await link.getAttribute("href")) ?? "");
  await expect(card.getByText("Signed in to Example")).toBeVisible();
  expect(await height()).toBe(64);
  await shot(page, "connections");

  // Signing in again takes no Client ID, so the row has no form under it while it waits.
  const more = card.getByRole("button", { name: "More for Slack" });
  await more.click();
  await expect(page.getByRole("menuitem")).toHaveText(["Sign in again", "Sign out"]);
  await page.getByRole("menuitem", { name: "Sign in again" }).click();
  await expect(card.getByText("Finish in your browser")).toBeVisible();
  expect(await height()).toBe(64);
  await shot(page, "connections-signing-in");
  await page.request.get((await link.getAttribute("href")) ?? "");
  await expect(card.getByText("Signed in to Example")).toBeVisible();

  // The owner's Slack app may be gone, so a sign-in under way can be signed out of.
  await more.click();
  await page.getByRole("menuitem", { name: "Sign in again" }).click();
  await expect(card.getByText("Finish in your browser")).toBeVisible();
  await more.click();
  await expect(page.getByRole("menuitem")).toHaveText(["Sign out"]);
  await page.getByRole("menuitem", { name: "Sign out" }).click();
  await expect(card.getByText("Not signed in")).toBeVisible();
  await card.getByRole("button", { name: "Connect Slack" }).click();
  await expect(card.getByRole("link", { name: "Create your Slack app" })).toHaveAttribute(
    "href",
    /^https:\/\/api\.slack\.com\/apps\?new_app=1&manifest_json=/,
  );

  await dialog.getByRole("textbox", { name: "Search connections" }).fill("gmail");
  await expect(card).toHaveCount(0);
  for (const gone of ["Manage", "Used by", "Last read", "Gmail"]) {
    await expect(dialog.getByText(gone, { exact: true })).toHaveCount(0);
  }

  // A sign-in Slack dropped, and one that can't be read, are the page's own request, answered here.
  for (const [status, words] of [
    ["needs-auth", "The sign-in expired"],
    ["failed", "Couldn't check Slack"],
  ]) {
    await page.unroute("**/api/connections");
    await page.route("**/api/connections", (route) =>
      route.fulfill({ json: [{ name: "slack", status }] }),
    );
    dialog = await settings(page, reef, "Connections");
    await expect(card.getByText(words)).toBeVisible();
    expect(await height()).toBe(64);
    await shot(page, `connections-${status}`);
  }
});

test("settings.38 Connect Slack takes the Client ID of the owner's own app, with a link that creates it, and a wrong one is corrected", async ({
  page,
  reef,
}) => {
  const dialog = await settings(page, reef, "Connections");
  const card = dialog.getByRole("region", { name: "Slack" });
  const posts: string[] = [];
  page.on("request", (r) => {
    if (r.url().endsWith("/slack/sign-in")) posts.push(r.url());
  });
  await card.getByRole("button", { name: "Connect Slack" }).click();
  const create = card.getByRole("link", { name: "Create your Slack app" });
  await expect(create).toHaveAttribute(
    "href",
    /^https:\/\/api\.slack\.com\/apps\?new_app=1&manifest_json=%7B/,
  );
  await expect(create).toHaveAttribute("target", "_blank");
  const field = card.getByRole("textbox", { name: "Client ID" });
  const connect = card.getByRole("button", { name: "Connect", exact: true });
  await expect(connect).toBeDisabled();
  expect(posts).toEqual([]);
  await shot(page, "connections-client-id");

  await field.fill("not-a-client-id");
  await field.press("Enter");
  await expect(card.getByRole("alert")).toHaveText(
    "That isn't a Slack Client ID. It looks like 1234567890.1234567890.",
  );
  await expect(field).toHaveValue("not-a-client-id");
  await shot(page, "connections-wrong-id");

  // An id Slack doesn't know leaves its page open: the form stays, to press Connect again.
  await field.fill("9999999999.8888888888");
  await connect.click();
  await expect(card.getByText("Finish in your browser")).toBeVisible();
  await expect(card.getByRole("alert")).toHaveCount(0);
  await expect(create).toHaveCount(0);
  await expect(field).toHaveValue("9999999999.8888888888");
  await shot(page, "connections-client-id-signing-in");
  await field.fill(" 1111111111.2222222222 ");
  await field.press("Enter");
  const link = card.getByRole("link", { name: "Page didn't open?" });
  await expect(link).toHaveAttribute("href", /client_id=1111111111\.2222222222&/);

  // Back on the page later, the waiting first sign-in still has its form.
  await settings(page, reef, "Connections");
  await expect(card.getByText("Finish in your browser")).toBeVisible();
  await expect(field).toBeVisible();
  await field.fill("not-a-client-id");
  await field.press("Enter");
  await expect(card.getByRole("alert")).toHaveText(
    "That isn't a Slack Client ID. It looks like 1234567890.1234567890.",
  );
  await page.request.get((await link.getAttribute("href")) ?? "");
  await expect(card.getByText("Signed in to Example")).toBeVisible();
  await expect(field).toHaveCount(0);
  await expect(dialog.getByRole("alert")).toHaveCount(0);

  await card.getByRole("button", { name: "More for Slack" }).click();
  await page.getByRole("menuitem", { name: "Sign out" }).click();
  await expect(card.getByRole("button", { name: "Connect Slack" })).toBeVisible();
  await expect(field).toHaveCount(0);
});

test("settings.9 Shared memory opens me.md and people.md in the editor; Save writes the file with no card", async ({
  page,
  reef,
}) => {
  const dialog = await settings(page, reef, "Shared memory");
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

  const peopleHead = "# People: who's who and how to reach them\n";
  await expect(dialog.getByText(/People: who's who and how to reach them · 1 line$/)).toBeVisible();
  await dialog.getByRole("button", { name: "Edit people.md" }).click();
  const people = page.getByRole("dialog", { name: "people.md" });
  const peopleText = people.getByRole("textbox", { name: "people.md" });
  await expect(peopleText).toHaveValue(peopleHead);
  await peopleText.fill(`${peopleHead}- Priya Rao leads infra\n`);
  await people.getByRole("button", { name: "Save" }).click();
  await expect(people).toBeHidden();
  await expect(
    dialog.getByText(/People: who's who and how to reach them · 2 lines$/),
  ).toBeVisible();
  await expect(dialog.getByText(/Me: who the owner is .* · 2 lines$/)).toBeVisible();

  await dialog.getByRole("button", { name: "Edit people.md" }).click();
  await expect(peopleText).toHaveValue(`${peopleHead}- Priya Rao leads infra\n`);
  await people.getByRole("button", { name: "Cancel" }).click();
  await dialog.getByRole("button", { name: "Edit me.md" }).click();
  await expect(text).toHaveValue(
    "# Me: who the owner is and how they like things\n- Prefers DMs\n",
  );
  await editor.getByRole("button", { name: "Cancel" }).click();
  await page.keyboard.press("Escape");
  await expect(page.getByText("Wants to")).toHaveCount(0);
});

test("memory.26 me.md opens to edit, saying who shares it and that Save leaves no card", async ({
  page,
  reef,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  const dialog = await settings(page, reef, "Shared memory");
  await dialog.getByRole("button", { name: "Edit me.md" }).click();
  const editor = page.getByRole("dialog", { name: "me.md" });
  await expect(editor.getByText("Shared by every bot")).toBeVisible();
  await expect(editor.getByText("Saved as it is, with no card.")).toBeVisible();
  await expect(editor.getByText("read-only")).toHaveCount(0);
  await expect(editor.getByRole("textbox", { name: "me.md" })).toBeEditable();
  await expect(editor.getByRole("button", { name: "Cancel" })).toBeVisible();
  await expect(editor.getByRole("button", { name: "Save" })).toBeVisible();
  await settled(editor);
  await page.screenshot({ path: "test-results/memory-file-editable.png" });
  await editor.getByRole("button", { name: "Cancel" }).click();
  await expect(editor).toBeHidden();

  await dialog.getByRole("button", { name: "Edit people.md" }).click();
  const people = page.getByRole("dialog", { name: "people.md" });
  await expect(people.getByText("Shared by every bot")).toBeVisible();
  await expect(people.getByText("Saved as it is, with no card.")).toBeVisible();
  await expect(people.getByText("read-only")).toHaveCount(0);
  await expect(people.getByRole("textbox", { name: "people.md" })).toBeEditable();
  await expect(people.getByRole("button", { name: "Cancel" })).toBeVisible();
  await expect(people.getByRole("button", { name: "Save" })).toBeVisible();
});

test("settings.13 the editor keeps unsaved text when the file changes; Save says the file changed, and Reload shows its new text", async ({
  page,
  reef,
}) => {
  const head = "# Me: who the owner is and how they like things\n";
  const dialog = await settings(page, reef, "Shared memory");
  await dialog.getByRole("button", { name: "Edit me.md" }).click();
  const editor = page.getByRole("dialog", { name: "me.md" });
  const text = editor.getByRole("textbox", { name: "me.md" });
  await text.fill(`${head}- Mine\n`);
  await reef.hook(); // a bot writes me.md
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
  reef,
}) => {
  const dialog = await settings(page, reef, "Shared memory");
  await expect(dialog.getByText("Daily tidy")).toBeVisible();
  await expect(dialog.getByText("Every night at 3:00 · Not run yet")).toBeVisible();
  await shot(page, "memory");
});

test("settings.24 the Daily tidy row names the bot whose latest tidy failed, with its error, and not the one waiting out a rate limit", async ({
  page,
  reef,
}) => {
  const dialog = await settings(page, reef, "Shared memory");
  await expect(dialog.getByText("Scout's last tidy failed: took too long")).toBeVisible();
  await expect(dialog.getByText(/Every night at 3:00 · last ran/)).toBeVisible();
  await expect(dialog.getByText("Ada")).toHaveCount(0);
  await expect(dialog.getByText("Not run yet")).toHaveCount(0);
});

test("settings.27 Reef agent has a Default budgets section: a dollar field each for Code job, Explore job, Research job and Verifier, at $5, $2, $1 and $2 at first", async ({
  page,
  reef,
}) => {
  const dialog = await settings(page, reef, "Reef agent");
  await expect(dialog.getByText("Default budgets", { exact: true })).toBeVisible();
  const fields = [
    ["Code job", "5"],
    ["Explore job", "2"],
    ["Research job", "1"],
    ["Verifier", "2"],
  ];
  for (const [name, value] of fields) {
    await expect(dialog.getByRole("spinbutton", { name: `${name} budget in dollars` })).toHaveValue(
      value,
    );
  }
  await shot(page, "budgets");
});

test("settings.28 leaving a budget field saves it and a reload shows it; a field left empty or at zero shows the saved value again", async ({
  page,
  reef,
}) => {
  const dialog = await settings(page, reef, "Reef agent");
  const code = dialog.getByRole("spinbutton", { name: "Code job budget in dollars" });
  const saved = async () =>
    (await (await page.request.get(reef.api("/api/coding"))).json()).codeUSD;
  await code.fill("7.5");
  await code.press("Enter");
  await expect.poll(saved).toBe(7.5);
  await expect(code).toHaveValue("7.5");

  await code.fill("0");
  await code.press("Enter");
  await expect(code).toHaveValue("7.5");
  await code.fill("");
  await code.press("Enter");
  await expect(code).toHaveValue("7.5");
  expect(await saved()).toBe(7.5);

  await page.reload();
  await page.getByRole("button", { name: "Settings" }).click();
  await page
    .getByRole("dialog", { name: "Settings" })
    .getByRole("button", { name: "Reef agent" })
    .click();
  await expect(page.getByRole("spinbutton", { name: "Code job budget in dollars" })).toHaveValue(
    "7.5",
  );
});

test("claude.1 Settings › Claude is one card: sign-in, then Version and Path, with no model pickers", async ({
  page,
  reef,
}) => {
  const dialog = await settings(page, reef, "Claude");
  await expect(dialog.getByText("Claude Code", { exact: true })).toBeVisible();
  await expect(dialog.getByText("Signed in · API key")).toBeVisible();
  await expect(dialog.getByText("Ready")).toBeVisible();
  await expect(dialog.getByText("2.1.340")).toBeVisible();
  await expect(dialog.getByText(/\/claude$/)).toBeVisible();
  await expect(dialog.getByRole("radio")).toHaveCount(0);
  await expect(dialog.getByRole("textbox")).toHaveCount(0);
});

test("claude.2 Check again in the card's menu checks claude again and shows its state, no reload", async ({
  page,
  reef,
}) => {
  const dialog = await settings(page, reef, "Claude");
  await expect(dialog.getByRole("alert")).toContainText(
    "Claude Code 2.1.300 is too old: Reef needs 2.1.332 or newer.",
  );
  await expect(dialog.getByRole("alert").getByText("claude update")).toBeVisible();
  await reef.hook("working");
  await dialog.getByRole("button", { name: "More for Claude Code" }).click();
  await dialog.getByRole("menuitem", { name: "Check again" }).click();
  await expect(dialog.getByText("Ready")).toBeVisible();
  await expect(dialog.getByText("2.1.340")).toBeVisible();
  await expect(dialog.getByRole("alert")).toHaveCount(0);
});

test("claude.3 Settings › Claude says when claude is missing, signed out, too old or couldn't be checked, with the fix", async ({
  page,
  reef,
}) => {
  const dialog = await settings(page, reef, "Claude");
  const problem = dialog.getByRole("alert");
  const check = async () => {
    await dialog.getByRole("button", { name: "More for Claude Code" }).click();
    await dialog.getByRole("menuitem", { name: "Check again" }).click();
  };
  await expect(dialog.getByText("Not installed")).toBeVisible();
  await expect(problem).toContainText("Claude Code isn't installed on this Mac.");
  await expect(problem.getByText("curl -fsSL https://claude.ai/install.sh | bash")).toBeVisible();

  await reef.hook("signed-out");
  await check();
  await expect(dialog.getByText("Signed out", { exact: true })).toBeVisible();
  await expect(problem).toContainText("Claude Code isn't signed in.");
  await expect(problem.getByText("claude auth login")).toBeVisible();

  await reef.hook("old");
  await check();
  await expect(problem).toContainText(
    "Claude Code 2.1.300 is too old: Reef needs 2.1.332 or newer.",
  );
  await expect(problem.getByText("claude update", { exact: true })).toBeVisible();
  await expect(dialog.getByText("Needs you")).toBeVisible();

  await reef.hook("unchecked");
  await check();
  await expect(dialog.getByText("Couldn't check", { exact: true })).toBeVisible();
  await expect(dialog.getByText("Ready")).toHaveCount(0);
  await expect(problem).toContainText("Reef couldn't check Claude Code (exit status 1).");
  await expect(problem.getByText("claude --version", { exact: true })).toBeVisible();
});

test("claude.10 Settings › Claude has Ready or Needs you beside its title, Check again in the header's menu, the rows Sign-in, Version and Path, and the fix for a problem", async ({
  page,
  reef,
}) => {
  const dialog = await settings(page, reef, "Claude");
  const title = dialog.getByRole("heading", { name: "Claude", level: 2 });
  const ready = dialog.getByText("Ready", { exact: true });
  const menu = dialog.getByRole("button", { name: "More for Claude Code" });
  const [t, r, m] = [
    await title.boundingBox(),
    await ready.boundingBox(),
    await menu.boundingBox(),
  ];
  expect(r && t && r.x > t.x + t.width - 1 && Math.abs(r.y - t.y) < 12).toBe(true);
  expect(m && r && m.x > r.x + r.width).toBe(true);
  for (const label of ["Sign-in", "Version", "Path"]) {
    await expect(dialog.getByText(label, { exact: true })).toBeVisible();
  }
  await expect(dialog.getByText("2.1.340")).not.toHaveCSS("color", "rgb(245, 199, 106)");
  await expect(dialog.getByText(/\/claude$/)).toHaveCSS("font-family", /Mono/);
  await expect(dialog.getByRole("alert")).toHaveCount(0);
  await shot(page, "claude");

  await reef.hook("old");
  await menu.click();
  await shot(page, "claude-menu");
  await dialog.getByRole("menuitem", { name: "Check again" }).click();
  await expect(dialog.getByText("Needs you", { exact: true })).toBeVisible();
  await expect(dialog.getByText("Ready", { exact: true })).toHaveCount(0);
  await expect(dialog.getByText("2.1.300", { exact: true })).toHaveCSS(
    "color",
    "rgb(245, 199, 106)",
  );
  await expect(dialog.getByRole("alert")).toContainText(
    "Run claude update in Terminal, then Check again.",
  );
  await shot(page, "claude-problem");
});

test("usage.1 Usage says its costs are priced as API use, with its tiles, days and bots", async ({
  page,
  reef,
}) => {
  const dialog = await settings(page, reef, "Usage");
  await expect(
    dialog.getByText("Priced as API use. On a subscription, this isn't what you pay."),
  ).toBeVisible();
  await expect(dialog.getByRole("term")).toHaveText(["Today", "Last 7 days", "Jobs, last 7 days"]);
  await expect(
    dialog.getByRole("list", { name: "Cost per day" }).getByRole("listitem"),
  ).toHaveCount(7);
  await expect(dialog.getByRole("list", { name: "Cost per bot" }).getByRole("listitem")).toHaveText(
    [/^Reef\s*\$0\.42$/],
  );
  await shot(page, "usage-plain");
});

test("usage.6 a bot's row shows its jobs' cost under its name", async ({ page, reef }) => {
  const dialog = await settings(page, reef, "Usage");
  const row = dialog.getByRole("list", { name: "Cost per bot" }).getByRole("listitem");
  await expect(row).toHaveText([/^Reef\s*Jobs \$2\.50\s*\$2\.92$/]);
  await expect(dialog.getByRole("term").filter({ hasText: "Jobs" })).toBeVisible();
  await expect(dialog.getByText("$2.50", { exact: true }).first()).toBeVisible();
  await shot(page, "usage");
});

test("chat.70 a failed check before Install shows its sentence in the Version row", async ({
  page,
  reef,
}) => {
  await updater(page, "0.2.0");
  await page.route("**/api/busy", (route) =>
    route.fulfill({ status: 500, json: { error: "database is locked" } }),
  );
  const dialog = await settings(page, reef, "General");
  await dialog.getByRole("button", { name: "Install" }).click();
  await expect(page.getByText("Something went wrong in Reef. Try again.")).toHaveCount(1);
  await expect(dialog.getByText("Something went wrong in Reef. Try again.")).toBeVisible();
  expect((await updates(page)).installs).toBe(0);
});

test("chat.70 a failed Open at login shows its sentence in its row", async ({ page, reef }) => {
  await page.addInitScript(() => {
    (window as unknown as { __TAURI_INTERNALS__: object }).__TAURI_INTERNALS__ = {
      invoke: async (cmd: string) => {
        if (cmd === "plugin:autostart|enable") throw "login items are off limits";
        return false;
      },
    };
  });
  const dialog = await settings(page, reef, "General");
  await dialog.getByRole("switch", { name: "Open at login" }).click();
  await expect(page.getByText("Something went wrong in Reef. Try again.")).toHaveCount(1);
  await expect(dialog.getByText("Something went wrong in Reef. Try again.")).toBeVisible();
  await expect(dialog.getByRole("switch", { name: "Open at login" })).toHaveAttribute(
    "aria-checked",
    "false",
  );
});

test("settings.29 Reef agent and Shared memory say why they couldn't load, with a Try again that loads them", async ({
  page,
  reef,
}) => {
  const urls = ["**/api/coding", "**/api/repos", "**/api/shared-memory"];
  for (const url of urls)
    await page.route(url, (route) => route.fulfill({ status: 500, json: { error: "locked" } }));
  const dialog = await settings(page, reef, "Reef agent");
  for (const what of ["the models and budgets", "the repos"])
    await expect(dialog.getByText(`Couldn't load ${what}`)).toBeVisible({ timeout: 20_000 });
  await page.screenshot({ path: "test-results/settings-not-loaded.png" });
  await dialog.getByRole("button", { name: "Shared memory" }).click();
  await expect(dialog.getByText("Couldn't load shared memory")).toBeVisible({ timeout: 20_000 });
  for (const url of urls) await page.unroute(url);
  await dialog.getByRole("button", { name: "Try again" }).click();
  await expect(dialog.getByRole("button", { name: "Edit me.md" })).toBeVisible();
  await expect(dialog.getByRole("alert")).toHaveCount(0);
});

test("settings.30 a repo's menu closes on a click elsewhere, on Escape alone and when another opens", async ({
  page,
  reef,
}) => {
  await page.route("**/api/repos", (route) =>
    route.fulfill({
      json: [
        { id: 1, name: "reef-app", path: "/tmp/reef-app" },
        { id: 2, name: "reef-site", path: "/tmp/reef-site" },
        { id: 3, name: "payments", path: "/tmp/payments" },
      ],
    }),
  );
  const dialog = await settings(page, reef, "Reef agent");
  const menus = dialog.getByRole("menu");
  await dialog.getByRole("button", { name: "More for payments" }).click();
  await expect(menus).toHaveCount(1);
  await dialog.getByRole("button", { name: "More for reef-app" }).click();
  await expect(menus).toHaveCount(1);
  await expect(dialog.getByRole("menu", { name: "More for reef-app" })).toBeVisible();
  await dialog.getByRole("heading", { name: "Reef agent" }).click();
  await expect(menus).toHaveCount(0);
  await dialog.getByRole("button", { name: "More for payments" }).click();
  await page.keyboard.press("Escape");
  await expect(menus).toHaveCount(0);
  await expect(dialog).toBeVisible();
  await dialog.getByRole("button", { name: "More for reef-app" }).focus();
  await page.keyboard.press("Enter");
  await expect(menus).toHaveCount(1);
  await dialog.getByRole("button", { name: "More for reef-site" }).focus();
  await expect(menus).toHaveCount(0);
  await page.keyboard.press("Enter");
  await expect(dialog.getByRole("menu", { name: "More for reef-site" })).toBeVisible();
  await expect(menus).toHaveCount(1);
});

test("settings.31 the last repo's menu opens upwards where it would run past the end of the page", async ({
  page,
  reef,
}) => {
  await page.route("**/api/repos", (route) =>
    route.fulfill({
      json: Array.from({ length: 3 }, (_, i) => ({ id: i + 1, name: `repo-${i}`, path: "/tmp" })),
    }),
  );
  await page.setViewportSize({ width: 1032, height: 744 });
  const dialog = await settings(page, reef, "Reef agent");
  const button = dialog.getByRole("button", { name: "More for repo-2" });
  await button.click();
  const menu = await dialog.getByRole("menu").boundingBox();
  const box = await dialog.boundingBox();
  if (!menu || !box) throw new Error("no menu");
  expect(menu.y + menu.height).toBeLessThanOrEqual(box.y + box.height);
  expect(menu.y + menu.height).toBeLessThanOrEqual((await button.boundingBox())?.y ?? 0);
});

test("settings.32 every Settings page sits in the same place, also where only one of them scrolls", async ({
  reef,
  browser,
}) => {
  const withBars = await browser.browserType().launch({ ignoreDefaultArgs: ["--hide-scrollbars"] });
  const page = await withBars.newPage({ viewport: { width: 1280, height: 560 } });
  const long = `repo-${"x".repeat(120)}`;
  await page.route("**/api/repos", (route) =>
    route.fulfill({ json: [{ id: 1, name: long, path: "/Users/sam/code/long" }] }),
  );
  const dialog = await settings(page, reef, "Reef agent");
  // Where the page's top and what scrolls under it sit, which must line up.
  const place = async () => {
    const [top, body] = await Promise.all(
      [
        dialog.getByRole("heading", { level: 2 }).locator("xpath=../.."),
        dialog.locator("[data-scrolls] > div"),
      ].map((el) => el.boundingBox()),
    );
    expect([top?.x, top?.width]).toEqual([body?.x, body?.width]);
    return body?.x;
  };
  const first = await place();
  const path = await dialog.getByText("/Users/sam/code/long").boundingBox();
  expect(path?.width).toBeGreaterThan(120);
  const scrolls = () =>
    dialog.locator("[data-scrolls]").evaluate((el) => el.scrollHeight > el.clientHeight);
  expect(await scrolls()).toBe(true);
  await dialog.getByRole("button", { name: "Shared memory" }).click();
  await expect(dialog.getByRole("heading", { name: "Files" })).toBeVisible();
  expect(await scrolls()).toBe(false);
  expect(await place()).toBe(first);
  await withBars.close();
});

test("settings.33 Connections lists Slack and GitHub from the first check on", async ({
  page,
  reef,
}) => {
  let go = () => {};
  const held = new Promise<void>((done) => {
    go = done;
  });
  await page.route("**/api/connections", async (route) => {
    await held;
    await route.continue();
  });
  const dialog = await settings(page, reef, "Connections");
  for (const name of ["Slack", "GitHub"])
    await expect(dialog.getByRole("region", { name }).getByText("Checking…")).toBeVisible();
  const list = async () => (await dialog.getByRole("region", { name: "GitHub" }).boundingBox())?.y;
  const at = await list();
  go();
  await expect(dialog.getByRole("button", { name: "Connect GitHub" })).toBeVisible();
  expect(await list()).toBe(at);
});

test("settings.34 a shared file that is gone says so at once, and one still loading shows its shape", async ({
  page,
  reef,
}) => {
  let asked = 0;
  let go = () => {};
  const held = new Promise<void>((done) => {
    go = done;
  });
  await page.route("**/api/shared-memory/me.md", async (route) => {
    asked++;
    await held;
    await route.fulfill({ status: 404, json: { error: "no such file" } });
  });
  const dialog = await settings(page, reef, "Shared memory");
  await dialog.getByRole("button", { name: "Edit me.md" }).click();
  await expect(page.getByRole("status", { name: "Loading me.md" })).toBeVisible();
  go();
  await expect(page.getByRole("alert")).toHaveText("Couldn't open me.md. It may be gone.", {
    timeout: 900,
  });
  expect(asked).toBe(1);
});

test("settings.35 a blank name for the owner stays in its field with what to do, and is never sent", async ({
  page,
  reef,
}) => {
  const sent: { name: string; from: string }[] = [];
  page.on("request", (r) => {
    if (r.method() === "PUT" && r.url().endsWith("/api/owner")) sent.push(r.postDataJSON());
  });
  const dialog = await settings(page, reef);
  await dialog.getByRole("button", { name: "Edit" }).click();
  const field = dialog.getByRole("textbox", { name: "Your name" });
  await field.fill(" ");
  await page.keyboard.press("Enter");
  await expect(dialog.getByRole("alert")).toHaveText("Enter your name. Your bots call you by it.");
  await expect(field).toBeVisible();
  await page.waitForTimeout(700);
  expect(sent).toEqual([]);
  await page.screenshot({ path: "test-results/owner-blank.png" });
  await field.fill("Kim");
  await field.press("Enter");
  await expect(field).toBeHidden();
  await expect(dialog.getByRole("alert")).toHaveCount(0);
  await expect.poll(() => sent.at(-1)).toEqual({ name: "Kim", from: "Sam" });
});

test("settings.36 Connections shows Slack's error and GitHub's", async ({ page, reef }) => {
  await page.route("**/api/connections", (route) =>
    route.fulfill({
      json: [
        { name: "slack", status: "failed", error: "Slack didn't allow the sign-in." },
        { name: "github", status: "missing", error: "GitHub's code ran out." },
      ],
    }),
  );
  const dialog = await settings(page, reef, "Connections");
  const problem = dialog.getByRole("alert");
  await expect(problem).toContainText("Slack didn't allow the sign-in.");
  await expect(problem).toContainText("GitHub's code ran out.");
});
