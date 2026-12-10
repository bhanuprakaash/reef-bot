import type { Locator, Page } from "@playwright/test";
import { expect, type Reef, test } from "./fixtures";

// backend/e2e/ui_test.go scripts each flow (owner named Sam, the seeded Reef bot
// open, no model). profile.7 finds loops.md and done.md in Reef's memory folder. A flow makes its
// bots, skills and routines through the API, with the page's own cookie.
test.use({ viewport: { width: 1440, height: 900 } });

const profileUrl = /\/bots\/\d+\/profile$/;
const described = "Writes Sam's weekly status update.";

const colours = ["brown", "orange", "amber", "green", "teal", "sky", "blue", "purple", "pink"];
const looks = [
  "jellyfish",
  "octopus",
  "whale",
  "starfish",
  "sponge",
  "coral",
  "turtle",
  "clam",
  "seal",
];

// The design's "Profile cover per colour" board, colour by colour.
const board: Record<string, string> = {
  brown:
    "radial-gradient(60% 140% at 15% 0%, rgba(190,152,123,0.3) 0%, transparent 65%), radial-gradient(55% 130% at 90% 100%, rgba(178,132,97,0.14) 0%, transparent 65%), linear-gradient(115deg, #463527 0%, #31271f 50%, #1f1b18 100%)",
  orange:
    "radial-gradient(60% 140% at 15% 0%, rgba(245,144,98,0.3) 0%, transparent 65%), radial-gradient(55% 130% at 90% 100%, rgba(243,122,67,0.14) 0%, transparent 65%), linear-gradient(115deg, #5f311c 0%, #402518 50%, #251a15 100%)",
  amber:
    "radial-gradient(60% 140% at 15% 0%, rgba(244,184,101,0.3) 0%, transparent 65%), radial-gradient(55% 130% at 90% 100%, rgba(242,170,70,0.14) 0%, transparent 65%), linear-gradient(115deg, #5e431e 0%, #3f2f19 50%, #251e15 100%)",
  green:
    "radial-gradient(60% 140% at 15% 0%, rgba(129,209,154,0.3) 0%, transparent 65%), radial-gradient(55% 130% at 90% 100%, rgba(104,200,134,0.14) 0%, transparent 65%), linear-gradient(115deg, #2a4e35 0%, #213627 50%, #18211b 100%)",
  teal: "radial-gradient(60% 140% at 15% 0%, rgba(113,202,190,0.3) 0%, transparent 65%), radial-gradient(55% 130% at 90% 100%, rgba(85,191,177,0.14) 0%, transparent 65%), linear-gradient(115deg, #234b46 0%, #1c3431 50%, #17201f 100%)",
  sky: "radial-gradient(60% 140% at 15% 0%, rgba(123,198,238,0.3) 0%, transparent 65%), radial-gradient(55% 130% at 90% 100%, rgba(97,187,234,0.14) 0%, transparent 65%), linear-gradient(115deg, #27495b 0%, #1f333e 50%, #182024 100%)",
  blue: "radial-gradient(60% 140% at 15% 0%, rgba(111,162,250,0.3) 0%, transparent 65%), radial-gradient(55% 130% at 90% 100%, rgba(82,143,249,0.14) 0%, transparent 65%), linear-gradient(115deg, #223961 0%, #1c2941 50%, #171c25 100%)",
  purple:
    "radial-gradient(60% 140% at 15% 0%, rgba(171,133,248,0.3) 0%, transparent 65%), radial-gradient(55% 130% at 90% 100%, rgba(154,108,246,0.14) 0%, transparent 65%), linear-gradient(115deg, #3d2c60 0%, #2c2240 50%, #1d1925 100%)",
  pink: "radial-gradient(60% 140% at 15% 0%, rgba(241,123,179,0.3) 0%, transparent 65%), radial-gradient(55% 130% at 90% 100%, rgba(238,97,164,0.14) 0%, transparent 65%), linear-gradient(115deg, #5d2741 0%, #3e1f2e 50%, #24181e 100%)",
};

async function open(page: Page, reef: Reef) {
  await page.goto(reef.url);
  await expect(page.getByRole("textbox", { name: "Message" })).toBeVisible();
}

async function makeBot(page: Page, reef: Reef, data: Record<string, string>): Promise<number> {
  const res = await page.request.post(reef.api("/api/bots"), { data });
  expect(res.status()).toBe(201);
  return (await res.json()).id;
}

async function botId(page: Page, reef: Reef, name = "Reef"): Promise<number> {
  const bots: { id: number; name: string }[] = await (
    await page.request.get(reef.api("/api/bots"))
  ).json();
  return bots.filter((b) => b.name === name)[0].id;
}

async function bot(page: Page, reef: Reef, id: number) {
  const bots = await (await page.request.get(reef.api("/api/bots"))).json();
  return bots.find((b: { id: number }) => b.id === id);
}

// toProfile opens a bot's profile page the way the owner does and gives the tab's panel.
async function toProfile(page: Page, name = "Reef", tab = "General"): Promise<Locator> {
  await page.getByRole("link", { name: `Open ${name}'s profile` }).click();
  await expect(page).toHaveURL(profileUrl);
  await page.getByRole("tab", { name: tab }).click();
  return page.getByRole("tabpanel");
}

const cover = (page: Page) => page.locator("[data-cover]");

test("profile.1 the island, the panel's Profile and a row's Open profile open the profile page; a reload stays on it; Back and Escape return to the chat", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const id = await botId(page, reef);
  const chat = new RegExp(`/bots/${id}$`);
  const heading = page.getByRole("heading", { name: "Reef", level: 1 });

  await toProfile(page);
  await expect(heading).toBeVisible();
  await page.reload();
  await expect(page).toHaveURL(profileUrl);
  await expect(heading).toBeVisible();
  await page.getByRole("link", { name: "Back to chat" }).click();
  await expect(page).toHaveURL(chat);
  await expect(page.getByRole("textbox", { name: "Message" })).toBeVisible();

  await page.getByRole("button", { name: "Show side panel" }).click();
  const panel = page.getByRole("complementary", { name: "Reef's work" });
  await panel.getByRole("link", { name: "Profile", exact: true }).click();
  await expect(page).toHaveURL(profileUrl);
  await expect(heading).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(page).toHaveURL(chat);
  await expect(panel).toBeVisible();

  const row = page
    .getByRole("navigation", { name: "Bots" })
    .getByRole("link")
    .filter({ hasText: /^Reef/ });
  await row.hover();
  await page.getByRole("button", { name: "More for Reef", exact: true }).click();
  await page.getByRole("menuitem", { name: "Open profile" }).click();
  await expect(page).toHaveURL(profileUrl);

  // Escape closes a row's menu, a dialog, or ends editing, and stays on the page.
  await row.click({ button: "right" });
  await expect(page.getByRole("menu")).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(page.getByRole("menu")).toBeHidden();
  await expect(page).toHaveURL(profileUrl);
  await page.getByRole("button", { name: "Change look" }).click();
  const dialog = page.getByRole("dialog", { name: "Change look" });
  await expect(dialog).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(dialog).toBeHidden();
  await expect(page).toHaveURL(profileUrl);
  await page.getByRole("button", { name: "Edit" }).click();
  await expect(page.getByRole("textbox", { name: "Job and voice" })).toBeFocused();
  await page.keyboard.press("Escape");
  await expect(page.getByRole("textbox", { name: "Job and voice" })).toHaveCount(0);
  await expect(page).toHaveURL(profileUrl);
  await page.keyboard.press("Escape");
  await expect(page).toHaveURL(chat);
});

test("profile.2 the cover is computed from the bot's colour by the formula, for all nine colours; nothing about it is stored", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const ids: Record<string, number> = {};
  for (const colour of colours) {
    ids[colour] = await makeBot(page, reef, { name: `Bot ${colour}`, look: "octopus", colour });
  }

  for (const colour of colours) {
    await page.goto(reef.api(`/bots/${ids[colour]}/profile`));
    await expect(cover(page)).toBeVisible();
    const { got, want } = await page.evaluate((c) => {
      const token = getComputedStyle(document.documentElement)
        .getPropertyValue(`--color-bot-${c}`)
        .trim();
      const rgb = [1, 3, 5].map((i) => Number.parseInt(token.slice(i, i + 2), 16));
      // A channel that lands halfway goes to the even number, as the board's numbers do.
      const round = (v: number) => (v % 1 === 0.5 ? 2 * Math.round(v / 2) : Math.round(v));
      const mix = (t: number) => rgb.map((v) => round(v * t + 19 * (1 - t))).join(", ");
      const lift = (k: number) => rgb.map((v) => round(v + (255 - v) * k)).join(", ");
      const formula =
        `radial-gradient(60% 140% at 15% 0%, rgba(${lift(0.25)}, 0.3) 0%, transparent 65%), ` +
        `radial-gradient(55% 130% at 90% 100%, rgba(${lift(0.1)}, 0.14) 0%, transparent 65%), ` +
        `linear-gradient(115deg, rgb(${mix(0.34)}) 0%, rgb(${mix(0.2)}) 50%, rgb(${mix(0.08)}) 100%)`;
      // The browser writes a gradient its own way; set the formula on a bare element to read it so.
      const probe = document.createElement("div");
      probe.style.backgroundImage = formula;
      document.body.append(probe);
      const want = getComputedStyle(probe).backgroundImage;
      probe.remove();
      const el = document.querySelector("[data-cover]");
      return { got: el ? getComputedStyle(el).backgroundImage : "", want };
    }, colour);
    expect(got, colour).toBe(want);
    const drawn = await page.evaluate((css) => {
      const probe = document.createElement("div");
      probe.style.backgroundImage = css;
      document.body.append(probe);
      const out = getComputedStyle(probe).backgroundImage;
      probe.remove();
      return out;
    }, board[colour]);
    expect(got, `${colour} against the board`).toBe(drawn);

    const box = await cover(page).boundingBox();
    expect(box?.height).toBe(112);
    await expect(cover(page)).toHaveCSS("border-top-left-radius", "16px");
    await expect(cover(page).locator("*")).toHaveCount(0);
    await expect(cover(page)).toHaveText("");
    if (["orange", "sky", "purple"].includes(colour)) {
      await page.screenshot({ path: `test-results/profile-${colour}.png` });
    }
  }

  // A colour change shows at once, with nothing stored but the colour.
  await page.goto(reef.api(`/bots/${ids.orange}/profile`));
  await expect(cover(page)).toBeVisible();
  const res = await page.request.patch(reef.api(`/api/bots/${ids.orange}`), {
    data: { colour: "pink" },
  });
  expect(res.ok()).toBe(true);
  expect(
    Object.keys(await bot(page, reef, ids.orange)).filter((k) => /cover|gradient/i.test(k)),
  ).toEqual([]);
  await expect
    .poll(() => cover(page).evaluate((el) => getComputedStyle(el).backgroundImage))
    .toContain("rgb(93, 39, 65)");
});

test("profile.3 the tabs are General, Connections, Memory, Skills and Artifacts, 38 px with one underline under the active tab; there is no Lately, thinking status or Open chat", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  await toProfile(page);
  const bar = page.getByRole("tablist", { name: "Profile sections" });
  const tabs = bar.getByRole("tab");
  await expect(tabs).toHaveText(["General", "Connections", "Memory", "Skills", "Artifacts"]);
  await expect(bar).toHaveCSS("border-bottom-color", "rgb(34, 34, 34)");
  await expect(bar).toHaveCSS("border-bottom-width", "1px");
  const underline = page.locator("[data-underline]");
  await expect(underline).toHaveCount(1);
  await expect(underline).toHaveCSS("background-color", "rgb(236, 236, 236)");

  for (const name of ["General", "Connections", "Memory", "Skills", "Artifacts"]) {
    const tab = bar.getByRole("tab", { name });
    await tab.click();
    await expect(tab).toHaveAttribute("aria-selected", "true");
    await expect(tab).toHaveCSS("font-size", "13.5px");
    await expect(tab).toHaveCSS("color", "rgb(236, 236, 236)");
    // The underline slides to the tab (#115); measure it once there.
    await underline.evaluate((el) => Promise.all(el.getAnimations().map((x) => x.finished)));
    const t = await tab.boundingBox();
    const u = await underline.boundingBox();
    expect(t?.height).toBe(38);
    expect(u?.height).toBe(2);
    expect(u?.x).toBeCloseTo(t?.x ?? 0, 0);
    expect(u?.width).toBeCloseTo(t?.width ?? 0, 0);
    // The underline sits on the bar's own line.
    expect((u?.y ?? 0) + (u?.height ?? 0)).toBe((t?.y ?? 0) + (t?.height ?? 0) + 1);
    await expect(page.getByRole("tabpanel")).toBeVisible();
    await expect(page.getByText(/Lately|Open chat|Thinking/)).toHaveCount(0);
    await expect(page.getByRole("button", { name: /Open chat/ })).toHaveCount(0);
    await expect(page.getByRole("link", { name: /Open chat/ })).toHaveCount(0);
  }
});

test("profile.4 the creature on the cover's edge has its own silhouette behind it; its body, the name, the first tab and every section start at one left edge", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const octopus = await makeBot(page, reef, { name: "Inky", look: "octopus", colour: "purple" });
  await page.goto(reef.api(`/bots/${octopus}/profile`));
  await expect(cover(page)).toBeVisible();
  const mascot = page.locator("[data-mascot]");

  // The creature is the live one, 92 px, 56 px over the cover's bottom edge.
  const c = await cover(page).boundingBox();
  const svg = await mascot.locator("svg").boundingBox();
  expect(svg?.width).toBe(92);
  expect(svg?.height).toBe(92);
  expect(svg?.y).toBeCloseTo((c?.y ?? 0) + (c?.height ?? 0) - 56, 0);

  // The outline is the silhouette: the body's and the limbs' own paths in the ground colour,
  // stroke 7 and round joins, drawn before either fill so no line crosses between them. It follows
  // the creature as it moves.
  const shape = () =>
    mascot.evaluate((el) => {
      const paths = [...el.querySelectorAll("svg path")];
      const rings = paths.filter((p) => p.getAttribute("stroke-width") === "7");
      const fills = paths.filter(
        (p) => p.getAttribute("fill") !== "none" && p.getAttribute("stroke-width") !== "7",
      );
      return {
        rings: rings.map((p) => ({
          d: p.getAttribute("d"),
          stroke: getComputedStyle(p).stroke,
          fill: getComputedStyle(p).fill,
          join: getComputedStyle(p).strokeLinejoin,
          at: paths.indexOf(p),
        })),
        fills: fills.map((p) => ({ d: p.getAttribute("d"), at: paths.indexOf(p) })),
      };
    });
  const seen = new Set<string | null>();
  for (let i = 0; i < 6; i++) {
    const { rings, fills } = await shape();
    expect(rings).toHaveLength(2);
    expect(fills).toHaveLength(2);
    expect(rings.map((r) => r.d).sort()).toEqual(fills.map((f) => f.d).sort());
    for (const r of rings) {
      expect(r.stroke).toBe("rgb(19, 19, 19)");
      expect(r.fill).toBe("rgb(19, 19, 19)");
      expect(r.join).toBe("round");
    }
    expect(Math.max(...rings.map((r) => r.at))).toBeLessThan(Math.min(...fills.map((f) => f.at)));
    seen.add(fills[1].d);
    await page.waitForTimeout(150);
  }
  expect(seen.size).toBeGreaterThan(1);
  await page.screenshot({ path: "test-results/profile-mascot.png" });

  // One left edge, for every look: the drawing's own edge. The creature is held still for it.
  await page.emulateMedia({ reducedMotion: "reduce" });
  const edges = async () =>
    page.evaluate(() => {
      const left = (el: Element | null) => el?.getBoundingClientRect().left ?? Number.NaN;
      const mascot = document.querySelector("[data-mascot]");
      // A look with no limbs draws an empty path, which has no edge.
      const body = Math.min(
        ...[...(mascot?.querySelectorAll("svg path") ?? [])]
          .filter((p) => p.getAttribute("fill") !== "none" && !p.hasAttribute("stroke-width"))
          .filter((p) => p.getBoundingClientRect().width > 0)
          .map((p) => left(p)),
      );
      const first = document.querySelector("[role=tab]");
      const range = document.createRange();
      if (first) range.selectNodeContents(first);
      const cover = document.querySelector("[data-cover]")?.getBoundingClientRect();
      // Coding's lines sit under its control, a label column in.
      const sections = [...document.querySelectorAll("[role=tabpanel] > *")]
        .filter((e) => getComputedStyle(e).marginLeft === "0px")
        .map((e) => left(e));
      return {
        cover: cover?.left ?? Number.NaN,
        coverRight: cover?.right ?? Number.NaN,
        body,
        name: left(document.querySelector("h1")),
        tab: range.getBoundingClientRect().left,
        sections,
      };
    });
  for (const look of looks) {
    const id = await makeBot(page, reef, { name: `Look ${look}`, look, colour: "teal" });
    await page.goto(reef.api(`/bots/${id}/profile`));
    await expect(cover(page)).toBeVisible();
    const e = await edges();
    expect(e.body - e.cover, `${look} body`).toBeGreaterThan(18.5);
    expect(e.body - e.cover, `${look} body`).toBeLessThan(21.5);
    expect(e.name - e.cover, `${look} name`).toBeCloseTo(20, 0);
    expect(e.tab - e.cover, `${look} tab`).toBeCloseTo(20, 0);
  }

  // Every tab's content starts there too, and Change look and Edit end 20 px in on the right.
  await page.goto(reef.api(`/bots/${octopus}/profile`));
  const bar = page.getByRole("tablist", { name: "Profile sections" });
  for (const name of ["General", "Connections", "Memory", "Skills", "Artifacts"]) {
    await bar.getByRole("tab", { name }).click();
    const e = await edges();
    expect(e.sections.length, name).toBeGreaterThan(0);
    for (const s of e.sections) expect(s - e.cover, name).toBeCloseTo(20, 0);
  }
  await bar.getByRole("tab", { name: "General" }).click();
  const right = (await edges()).coverRight;
  for (const button of ["Change look", "Edit"]) {
    const box = await page.getByRole("button", { name: button, exact: true }).boundingBox();
    expect((box?.x ?? 0) + (box?.width ?? 0), button).toBeCloseTo(right - 20, 0);
  }
});

test("profile.5 General has Job and voice with Edit, then Model, Effort, Time zone, Coding and Web in one label column, then Delete; each saves", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const id = await botId(page, reef);
  const set = await page.request.patch(reef.api(`/api/bots/${id}`), {
    data: { persona: "Keeps the tide table." },
  });
  expect(set.ok()).toBe(true);
  await page.reload();
  const panel = await toProfile(page);

  const text = panel.getByText("Keeps the tide table.");
  await expect(text).toBeVisible();
  await expect(text).toHaveCSS("font-size", "15px");
  await expect(text).toHaveCSS("line-height", "24.75px");

  // One label column: labels 120 px wide, controls and Coding's and Web's lines all start after it.
  const label = (name: string) => panel.getByText(name, { exact: true });
  const controls = [
    panel.getByRole("button", { name: /^Model: / }),
    panel.getByRole("radiogroup", { name: "Effort" }),
    panel.getByRole("combobox", { name: "Time zone" }),
    panel.getByRole("radiogroup", { name: "Coding" }),
    panel.getByText("This bot can't start code or explore jobs."),
    panel.getByRole("switch", { name: "Web" }),
    panel.getByText(
      "Search the web in its runs and start research jobs. Results count as outside reads.",
    ),
  ];
  const lefts = await Promise.all(
    [...controls, ...["Model", "Effort", "Time zone", "Coding", "Web"].map(label)].map(
      async (l) => {
        const box = await l.boundingBox();
        return box?.x ?? Number.NaN;
      },
    ),
  );
  const [model, effort, zone, choice, line, web, webLine, ...labels] = lefts;
  expect(new Set(labels.map(Math.round)).size).toBe(1);
  for (const x of [model, effort, zone, choice, line, web, webLine])
    expect(x - labels[0]).toBeCloseTo(120, 0);
  for (const name of ["Model", "Effort", "Time zone", "Coding", "Web"]) {
    await expect(label(name)).toHaveCSS("font-size", "13.5px");
    await expect(label(name)).toHaveCSS("color", "rgb(155, 155, 155)");
  }
  await expect(panel.getByText("Models and repos are in Settings › Reef agent.")).toBeVisible();

  // Delete: below a hairline, in the delete red.
  const del = panel.getByRole("button", { name: "Delete Reef" });
  await expect(del).toHaveCSS("color", "rgb(241, 154, 157)");
  const rule = await del.evaluate((el) => {
    const bar = el.parentElement;
    return bar ? getComputedStyle(bar).borderTopColor : "";
  });
  expect(rule).toBe("rgb(34, 34, 34)");
  const coding = await controls[4].boundingBox();
  expect((await del.boundingBox())?.y).toBeGreaterThan((coding?.y ?? 0) + (coding?.height ?? 0));
  await page.screenshot({ path: "test-results/profile-general.png" });

  // The persona saves 500 ms after typing stops, and on blur.
  const patches: { at: number; body: Record<string, string> }[] = [];
  page.on("request", (req) => {
    if (req.method() === "PATCH" && req.url().includes(`/api/bots/${id}`)) {
      patches.push({ at: Date.now(), body: req.postDataJSON() });
    }
  });
  await panel.getByRole("button", { name: "Edit" }).click();
  const field = panel.getByRole("textbox", { name: "Job and voice" });
  await expect(field).toBeFocused();
  await field.selectText();
  await field.pressSequentially("Keeps the tide", { delay: 120 });
  const lastKeyAt = Date.now();
  await field.press("s");
  expect(patches).toHaveLength(0);
  await expect.poll(() => patches.length).toBe(1);
  expect(patches[0].at - lastKeyAt).toBeGreaterThanOrEqual(480);
  expect(patches[0].body).toEqual({ persona: "Keeps the tides" });
  await field.pressSequentially(" and the moon.");
  const blurredAt = Date.now();
  await field.blur();
  await expect.poll(() => patches.length).toBe(2);
  expect(patches[1].at - blurredAt).toBeLessThan(300);
  expect(patches[1].body).toEqual({ persona: "Keeps the tides and the moon." });
  await expect(field).toBeVisible();
  await panel.getByRole("button", { name: "Done" }).click();
  await expect(field).toHaveCount(0);
  await expect(panel.getByText("Keeps the tides and the moon.")).toBeVisible();

  // The choices save at once.
  await panel.getByRole("button", { name: "Model: Sonnet" }).click();
  await panel.getByRole("menuitemradio", { name: "Opus" }).click();
  await panel
    .getByRole("radiogroup", { name: "Effort" })
    .getByRole("radio", { name: "High" })
    .click();
  await panel.getByRole("combobox", { name: "Time zone" }).selectOption("Pacific/Auckland");
  const codingChoice = panel.getByRole("radiogroup", { name: "Coding" });
  await codingChoice.getByRole("radio", { name: "Explore only" }).click();
  await expect(
    panel.getByText("It can ask questions about a repo. It changes nothing."),
  ).toBeVisible();
  const webSwitch = panel.getByRole("switch", { name: "Web" });
  await expect(webSwitch).toHaveAttribute("aria-checked", "false");
  await webSwitch.click();
  await expect(webSwitch).toHaveAttribute("aria-checked", "true");
  await expect
    .poll(async () => {
      const b = await bot(page, reef, id);
      return [b.persona, b.model, b.effort, b.timezone, b.coding];
    })
    .toEqual(["Keeps the tides and the moon.", "opus", "high", "Pacific/Auckland", "explore"]);
  await page.reload();
  expect((await bot(page, reef, id)).web).toBe(true);
  const after = page.getByRole("tabpanel");
  await expect(after.getByText("Keeps the tides and the moon.")).toBeVisible();
  await expect(after.getByRole("button", { name: "Model: Opus" })).toBeVisible();
  await expect(after.getByRole("radio", { name: "High" })).toBeChecked();
  await expect(after.getByRole("combobox", { name: "Time zone" })).toHaveValue("Pacific/Auckland");
  await expect(after.getByRole("radio", { name: "Explore only" })).toBeChecked();
  await expect(after.getByRole("switch", { name: "Web" })).toHaveAttribute("aria-checked", "true");
});

test("profile.6 Skills lists the skills with the routines that use each; + New skill opens an empty dialog that writes nothing until Create; with none it says No skills yet", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const id = await botId(page, reef);
  const make = async (name: string, description: string) => {
    const res = await page.request.post(reef.api(`/api/bots/${id}/skills`), {
      data: { name, description, text: "Three bullets." },
    });
    expect(res.status()).toBe(201);
  };
  await make("status-update", described);
  await make("delegate-code", "When to start a job, and the brief.");
  const routine = await page.request.post(reef.api(`/api/bots/${id}/timers`), {
    data: {
      name: "Morning brief",
      schedule: "weekdays 08:30",
      prompt: "Read #eng since the last brief.",
      paused: false,
      skills: ["status-update"],
    },
  });
  expect(routine.status()).toBe(201);
  const skills = async (): Promise<string[]> =>
    page.evaluate(
      (bot) =>
        new Promise<string[]>((resolve) => {
          const events = new EventSource(`/api/bots/${bot}/stream`);
          events.addEventListener("snapshot", (e) => {
            events.close();
            resolve(JSON.parse(e.data).skills.map((s: { name: string }) => s.name));
          });
        }),
      id,
    );

  const panel = await toProfile(page, "Reef", "Skills");
  await expect(panel.getByRole("heading", { name: "2 skills" })).toBeVisible();
  await expect(panel.getByRole("button", { name: /^status-update/ })).toContainText(
    "Used by Morning brief",
  );
  await expect(panel.getByRole("button", { name: /^delegate-code/ })).toContainText(
    "When to start a job, and the brief.",
  );
  await expect(panel.locator("svg").first()).toHaveCSS("color", "rgb(155, 155, 155)");

  await panel.getByRole("button", { name: "New skill" }).click();
  const dialog = page.getByRole("dialog", { name: "New skill" });
  await expect(dialog.getByLabel("Name")).toHaveValue("");
  await expect(dialog.getByLabel("When to use it")).toHaveValue("");
  await expect(dialog.getByLabel("How to do it")).toHaveValue("");
  await expect(dialog).toContainText("0 / 8,000");
  await expect(dialog.getByRole("button", { name: "Delete" })).toHaveCount(0);
  await dialog.getByLabel("Name").fill("weekly-notes");
  await dialog.getByLabel("When to use it").fill("Writes the weekly notes.");
  await dialog.getByLabel("How to do it").fill("Short.");
  await expect(dialog).toContainText("6 / 8,000");
  await page.waitForTimeout(1000);
  expect(await skills()).toEqual(["delegate-code", "status-update"]);

  await dialog.getByRole("button", { name: "Create" }).click();
  await expect(dialog).toBeHidden();
  await expect(panel.getByRole("button", { name: /^weekly-notes/ })).toContainText(
    "Writes the weekly notes.",
  );
  await expect(panel.getByRole("heading", { name: "3 skills" })).toBeVisible();
  expect(await skills()).toContain("weekly-notes");

  // With none: one line and the one action.
  await makeBot(page, reef, { name: "Scout", look: "seal" });
  await page.goto(reef.api(`/bots/${await botId(page, reef, "Scout")}/profile`));
  await page.getByRole("tab", { name: "Skills" }).click();
  const empty = page.getByRole("tabpanel");
  await expect(empty.getByText("No skills yet")).toBeVisible();
  await expect(empty.getByRole("heading")).toHaveCount(0);
  await page.screenshot({ path: "test-results/profile-skills-empty.png" });
  await empty.getByRole("button", { name: "New skill" }).click();
  await expect(page.getByRole("dialog", { name: "New skill" })).toBeVisible();
});

test("profile.7 Memory lists the bot's files with neutral icons, each opening read-only; with none it says Scout writes them as it learns, with no New file", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const panel = await toProfile(page, "Reef", "Memory");
  await expect(panel.getByRole("heading", { name: "2 files" })).toBeVisible();
  await expect(panel.getByRole("button", { name: /^loops.md/ })).toContainText(
    "Loops: open promises and people waiting · 3 lines",
  );
  await expect(
    panel.getByText("me.md and people.md are shared by every bot, in Settings."),
  ).toBeVisible();
  await expect(panel.getByRole("button", { name: /new file/i })).toHaveCount(0);
  const icon = panel
    .getByRole("button", { name: /^loops.md/ })
    .locator("svg")
    .first();
  await expect(icon).toHaveCSS("color", "rgb(155, 155, 155)");
  await expect(icon).toHaveCSS("stroke", "rgb(155, 155, 155)");

  await panel.getByRole("button", { name: /^done.md/ }).click();
  const dialog = page.getByRole("dialog", { name: "done.md" });
  await expect(dialog).toContainText("Reef · read-only");
  await expect(dialog.getByRole("textbox")).toHaveCount(0);
  await dialog.getByRole("button", { name: "Close", exact: true }).last().click();
  await expect(dialog).toBeHidden();
  await panel.getByRole("button", { name: /^loops.md/ }).click();
  const loops = page.getByRole("dialog", { name: "loops.md" });
  await expect(loops).toContainText("Reef · read-only");
  await expect(loops.getByRole("textbox")).toHaveCount(0);
  await loops.getByRole("button", { name: "Close", exact: true }).last().click();
  await expect(loops).toBeHidden();

  // A bot always has loops.md and done.md, so a bot with none is a snapshot made up here.
  const scout = await makeBot(page, reef, { name: "Scout", look: "seal" });
  await page.route(`**/api/bots/${scout}/stream`, (route) =>
    route.fulfill({
      contentType: "text/event-stream",
      body: `event: snapshot\ndata: ${JSON.stringify({ messages: [], notices: [], questions: [], cards: [], timers: [], jobs: [], skills: [], files: [] })}\n\n`,
    }),
  );
  await page.goto(reef.api(`/bots/${scout}/profile`));
  await page.getByRole("tab", { name: "Memory" }).click();
  const empty = page.getByRole("tabpanel");
  await expect(
    empty.getByText("No memory files yet. Scout writes them as it learns."),
  ).toBeVisible();
  await expect(empty.getByRole("button")).toHaveCount(0);
  await page.screenshot({ path: "test-results/profile-memory-empty.png" });
});

test("profile.8 Connections shows the Settings card with this bot's switch; one that isn't connected shows its state and a disabled switch", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const id = await botId(page, reef);
  const state = (status: string) =>
    page.route("**/api/connections", (route) =>
      route.fulfill({ json: [{ name: "slack", status }] }),
    );
  await page.request.patch(reef.api(`/api/bots/${id}`), { data: { connections: ["slack"] } });

  await state("needs-auth");
  const panel = await toProfile(page, "Reef", "Connections");
  const card = panel.getByRole("region", { name: "Slack" });
  await expect(card.locator("svg").first()).toBeVisible();
  await expect(card.getByText("Channels, DMs, threads")).toBeVisible();
  await expect(card.getByText("Borrowed from Claude")).toBeVisible();
  await expect(panel.getByRole("region")).toHaveCount(1);
  await expect(panel.getByRole("textbox", { name: "Search connections" })).toBeVisible();
  const slack = card.getByRole("switch", { name: "Slack" });
  await expect(slack).toBeDisabled();
  await expect(slack).toBeChecked();
  await expect(card.getByRole("button", { name: "Sign in again" })).toBeVisible();
  await page.screenshot({ path: "test-results/profile-connections-signed-out.png" });

  // Sign in again, and the line naming Settings, go to Settings › Connections.
  await card.getByRole("button", { name: "Sign in again" }).click();
  const settings = page.getByRole("dialog", { name: "Settings" });
  await expect(settings.getByRole("heading", { name: "Connections", level: 2 })).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(settings).toBeHidden();
  await expect(page).toHaveURL(profileUrl);
  await panel.getByRole("button", { name: "Settings › Connections" }).click();
  await expect(settings.getByRole("heading", { name: "Connections", level: 2 })).toBeVisible();
  await page.keyboard.press("Escape");

  // Not set up, and can't reach: the state in words, the switch still off the table.
  for (const [status, words] of [
    ["missing", "Not set up in Claude Code"],
    ["failed", "Couldn't reach Slack"],
  ]) {
    await page.unroute("**/api/connections");
    await state(status);
    await page.reload();
    await page.getByRole("tab", { name: "Connections" }).click();
    await expect(card.getByText(words)).toBeVisible();
    await expect(slack).toBeDisabled();
  }

  // Connected: only the switch, and it works.
  await page.unroute("**/api/connections");
  await state("connected");
  await page.reload();
  await page.getByRole("tab", { name: "Connections" }).click();
  await expect(slack).toBeEnabled();
  await expect(card.getByText("Connected")).toHaveCount(0);
  await slack.click();
  await expect(slack).not.toBeChecked();
  await expect.poll(async () => (await bot(page, reef, id)).connections).toEqual([]);
  await page.screenshot({ path: "test-results/profile-connections.png" });

  // The search narrows the cards.
  await panel.getByRole("textbox", { name: "Search connections" }).fill("gmail");
  await expect(panel.getByRole("region")).toHaveCount(0);
});

test("profile.10 a long job and voice folds to four lines with Show more and Show less, its hard-wrapped lines read as one paragraph", async ({
  page,
  reef,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 });
  await open(page, reef);
  const reefBot = await botId(page, reef);
  const persona =
    "You keep Sam on top of Slack: what they missed, who is waiting on\nthem, and what they promised.\n\n" +
    "When they ask what they missed, read the channels first. Lead with what needs them, then\nwhat's useful to know.\n\n" +
    "Keep track of promises Sam made and people waiting on them, until each is done.\n\n" +
    "Your tone is a calm colleague: direct, no cheerleading.";
  const res = await page.request.patch(reef.api(`/api/bots/${reefBot}`), { data: { persona } });
  expect(res.status()).toBe(200);
  const panel = await toProfile(page);

  const text = panel.locator("p").filter({ hasText: "who is waiting on them" });
  await expect(text).toHaveText(
    "You keep Sam on top of Slack: what they missed, who is waiting on them, and what they promised.",
  );
  const body = text.locator("xpath=..");
  const line = 15 * 1.65;
  expect((await body.boundingBox())?.height ?? 0).toBeLessThanOrEqual(4 * line + 1);
  await expect(panel.getByText("Your tone is a calm colleague")).not.toBeInViewport({ ratio: 1 });

  await panel.getByRole("button", { name: "Show more" }).click();
  await expect(panel.getByRole("button", { name: "Show less" })).toHaveAttribute(
    "aria-expanded",
    "true",
  );
  expect((await body.boundingBox())?.height ?? 0).toBeGreaterThan(4 * line + 1);
  await expect(panel.getByText("Your tone is a calm colleague")).toBeVisible();

  await panel.getByRole("button", { name: "Show less" }).click();
  expect((await body.boundingBox())?.height ?? 0).toBeLessThanOrEqual(4 * line + 1);
  expect((await bot(page, reef, reefBot)).persona).toBe(persona);

  // A short one shows whole, with no Show more.
  await page.request.patch(reef.api(`/api/bots/${reefBot}`), {
    data: { persona: "Short and plain." },
  });
  await expect(panel.getByText("Short and plain.")).toBeVisible();
  await expect(panel.getByRole("button", { name: "Show more" })).toHaveCount(0);
});

test("profile.11 Rename turns the name into a field that saves as you type and on blur; a blank name is never sent", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const reefBot = await botId(page, reef);
  await toProfile(page);
  await page.getByRole("button", { name: "Rename" }).click();
  const field = page.getByRole("textbox", { name: "Name" });
  await expect(field).toBeFocused();

  await field.fill("Marlin");
  await expect.poll(async () => (await bot(page, reef, reefBot)).name).toBe("Marlin");
  const nav = page.getByRole("navigation", { name: "Bots" });
  await expect(nav.getByRole("link").filter({ hasText: "Marlin" })).toBeVisible();

  // Escape ends editing and stays on the profile.
  await page.keyboard.press("Escape");
  await expect(page).toHaveURL(profileUrl);
  await expect(page.getByRole("heading", { name: "Marlin", level: 1 })).toBeVisible();

  // The island on the chat shows the new name, with no reload.
  await page.getByRole("link", { name: "Back to chat" }).click();
  const island = page.getByRole("link", { name: "Open Marlin's profile" });
  await expect(island).toBeVisible();
  await island.click();
  await expect(page).toHaveURL(profileUrl);

  // A blank name is never sent; the field stays open and says why.
  await page.getByRole("button", { name: "Rename" }).click();
  await field.fill("   ");
  await page.keyboard.press("Enter");
  await expect(page.getByRole("alert")).toHaveText("A bot needs a name.");
  await expect(field).toBeVisible();
  await page.waitForTimeout(700);
  expect((await bot(page, reef, reefBot)).name).toBe("Marlin");

  // With time stopped the 500 ms save can't fire, so only the blur can save the name.
  await page.clock.install();
  await page.clock.pauseAt(new Date(Date.now() + 1000));
  await field.fill("Marlin Two");
  await field.blur();
  await expect(page.getByRole("heading", { name: "Marlin Two", level: 1 })).toBeVisible();
  await page.clock.resume();
  await page.reload();
  await expect(page.getByRole("heading", { name: "Marlin Two", level: 1 })).toBeVisible();
  await page.getByRole("link", { name: "Back to chat" }).click();
  await expect(page.getByRole("link", { name: "Open Marlin Two's profile" })).toBeVisible();
});

test("profile.11 Enter on a valid name saves it and ends the edit, staying on the profile", async ({
  page,
  reef,
}) => {
  await open(page, reef);
  const reefBot = await botId(page, reef);
  await toProfile(page);
  await page.getByRole("button", { name: "Rename" }).click();
  const field = page.getByRole("textbox", { name: "Name" });
  await expect(field).toBeFocused();

  // With time stopped the 500 ms save can't fire, so only Enter can save the name.
  await page.clock.install();
  await page.clock.pauseAt(new Date(Date.now() + 1000));
  await field.fill("Marlin");
  await field.press("Enter");
  await expect(field).toBeHidden();
  await expect(page).toHaveURL(profileUrl);
  await expect(page.getByRole("heading", { name: "Marlin", level: 1 })).toBeVisible();
  await expect.poll(async () => (await bot(page, reef, reefBot)).name).toBe("Marlin");
});
