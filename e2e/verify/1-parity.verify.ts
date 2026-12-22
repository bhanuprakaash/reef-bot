import {
  botId,
  c,
  check,
  css,
  cut,
  hold,
  hover,
  mono,
  one,
  origin,
  out,
  pressed,
  ring,
  sans,
  settle,
  size,
  test,
} from "./kit";

const shot = (page: import("@playwright/test").Page, name: string) =>
  page.screenshot({ path: `${out}/shots/${name}.png` });
const SPEC = "Tokens and states";

test("tokens, type and fonts", async ({ page, app }) => {
  await app();
  const vars: [string, string, string][] = [
    ["s0", "--color-s0", "#000000"],
    ["s1", "--color-s1", "#0d0d0d"],
    ["s2", "--color-s2", "#161616"],
    ["s3", "--color-s3", "#212121"],
    ["s4", "--color-s4", "#2c2c2c"],
    ["s5", "--color-s5", "#363636"],
    ["line-1", "--color-line", "#1f1f1f"],
    ["line-2", "--color-line-2", "#2a2a2a"],
    ["line-3", "--color-line-3", "#2e2e2e"],
    ["ink-1", "--color-ink", "#ededed"],
    ["ink-2", "--color-ink-2", "#a3a3a8"],
    ["ink-3", "--color-ink-3", "#8b8b91"],
    ["running", "--color-running", "#4fb3e8"],
    ["needs-you", "--color-warn", "#f5c76a"],
    ["done", "--color-ok", "#7ee0a4"],
    ["failed", "--color-del", "#f19a9d"],
  ];
  // Browsers shorten #000000 to #000 in some builds of the stylesheet: compare as colours.
  const as = (v: string) =>
    page.evaluate((x) => {
      const e = document.createElement("i");
      e.style.color = x;
      document.body.append(e);
      const r = getComputedStyle(e).color;
      e.remove();
      return r;
    }, v);
  let i = 0;
  for (const [name, v, hex] of vars)
    await check(
      `TOK-${String(++i).padStart(2, "0")}`,
      "Tokens",
      "default",
      `${name} is ${hex}`,
      SPEC,
      await as(hex),
      async () =>
        as(
          await page.evaluate(
            (x) => getComputedStyle(document.documentElement).getPropertyValue(x).trim(),
            v,
          ),
        ),
    );
  await check(
    "TOK-17",
    "Tokens",
    "default",
    "Text is Geist and it is loaded",
    "Typefaces",
    [true, true],
    async () => [
      (await one(page.locator("body"), "font-family")).includes(sans),
      await page.evaluate(
        (f) => [...document.fonts].some((x) => x.family.includes(f) && x.status === "loaded"),
        sans,
      ),
    ],
  );
  await check(
    "TOK-18",
    "Tokens",
    "default",
    "Body text is 14 on 20, on s0",
    SPEC,
    ["14px", "20px", c.s0],
    () => css(page.locator("body"), "font-size", "line-height", "background-color"),
  );
  await check(
    "TOK-19",
    "Tokens",
    "default",
    "No box shadows on surfaces above the black",
    "Rules: Edges",
    [],
    () =>
      page.evaluate(() =>
        [...document.querySelectorAll("body *")]
          .filter((e) => {
            const s = getComputedStyle(e).boxShadow;
            return (
              s !== "none" &&
              !/^rgba\(0, 0, 0, 0\) 0px 0px 0px 0px(, rgba\(0, 0, 0, 0\) 0px 0px 0px 0px)*$/.test(
                s,
              ) &&
              !s.includes("inset")
            );
          })
          .map((e) => e.className.toString().slice(0, 60)),
      ),
  );
});

test("sidebar", async ({ page, app }) => {
  await app();
  const B = "Chat with side panel";
  const nav = page.getByRole("navigation", { name: "Bots" });
  const row = (n: string) => nav.getByRole("link").filter({ hasText: n });
  await row("Catch-up").waitFor();
  await row("Catch-up").click();
  await shot(page, "sidebar-chat");
  await check(
    "SB-01",
    "Sidebar",
    "default",
    "272 wide, 1px line-1 divider on its right, on s0",
    B,
    [272, "1px", c.line1, c.s0],
    async () => [
      (await size(nav))[0],
      ...(await css(nav, "border-right-width", "border-right-color", "background-color")),
    ],
  );
  await check(
    "SB-02",
    "Sidebar",
    "default",
    "A row is 56 high with a 2px gap",
    B,
    [56, 2],
    async () => {
      const a = await row("Coder").boundingBox();
      const all = await nav.getByRole("link").all();
      const ys = await Promise.all(all.map(async (l) => (await l.boundingBox())?.y ?? 0));
      ys.sort((x, y) => x - y);
      return [Math.round(a?.height ?? 0), Math.round(ys[1] - ys[0] - 56)];
    },
  );
  await check(
    "SB-03",
    "Sidebar",
    "default",
    "Search is 32 high, radius 8, s2 fill, no edge until focused",
    B,
    [32, "8px", c.s2, c.clear],
    async () => {
      const l = nav.locator("label").first();
      return [
        (await size(l))[1],
        ...(await css(l, "border-top-left-radius", "background-color", "border-top-color")),
      ];
    },
  );
  await check(
    "SB-04",
    "Sidebar",
    "default",
    "A bot's name is 14px ink-1",
    B,
    ["14px", c.ink1],
    () => css(row("Coder").locator(".truncate").first(), "font-size", "color"),
  );
  await check("SB-05", "Sidebar", "default", "The time is 12px ink-3", B, ["12px", c.ink3], () =>
    css(row("Coder").locator(".text-meta").first(), "font-size", "color"),
  );
  await check("SB-06", "Sidebar", "default", "The preview is 13px ink-2", B, ["13px", c.ink2], () =>
    css(row("Coder").locator("span.truncate").nth(1), "font-size", "color"),
  );
  await check("SB-07", "Sidebar", "selected", "The open bot's row is s3", SPEC, c.s3, async () => {
    await page.mouse.move(700, 400);
    await settle(page);
    return one(row("Catch-up"), "background-color");
  });
  await check(
    "SB-08",
    "Sidebar",
    "selected + hover",
    "Selected row hovered is s4",
    SPEC,
    c.s4,
    () => hover(page, row("Catch-up"), "background-color"),
  );
  await check(
    "SB-09",
    "Sidebar",
    "selected + pressed",
    "Selected row pressed is s5",
    SPEC,
    c.s5,
    () => pressed(page, row("Catch-up"), "background-color"),
  );
  await check("SB-10", "Sidebar", "hover", "A row hovered is s2", SPEC, c.s2, () =>
    hover(page, row("Coder"), "background-color"),
  );
  await check("SB-11", "Sidebar", "pressed", "A row pressed is s3", SPEC, c.s3, () =>
    pressed(page, row("Coder"), "background-color"),
  );
  await check(
    "SB-12",
    "Sidebar",
    "focus",
    "A focused row has a 2px ink ring drawn inside (-2px)",
    SPEC,
    ["2px", "solid", c.ink1, "-2px"],
    async () => [...(await ring(page, row("Coder"))), await one(row("Coder"), "outline-offset")],
  );
  await check(
    "SB-13",
    "Sidebar",
    "needs you",
    "A bot that needs you has an 8px amber dot",
    "Sidebar and panel states",
    [[8, 8], c.needsYou],
    async () => {
      const d = row("Inbox").getByRole("img", { name: "Needs you" });
      return [await size(d), await one(d, "background-color")];
    },
  );
  await check(
    "SB-14",
    "Sidebar",
    "needs you",
    "A bot that needs you has its name at weight 500",
    B,
    "500",
    () => one(row("Inbox").locator(".truncate").first(), "font-weight"),
  );
  await check(
    "SB-15",
    "Sidebar",
    "needs you",
    "A bot that needs you has its preview in ink-1",
    B,
    c.ink1,
    () => one(row("Inbox").locator("span.truncate").nth(1), "color"),
  );
  await check(
    "SB-16",
    "Sidebar",
    "boundary",
    "A very long name is cut inside its row and the time stays visible",
    "Rule: names truncate",
    true,
    async () => {
      const r = await row("A bot with a very long name").boundingBox();
      const t = await row("A bot with a very long name")
        .locator(".text-meta")
        .first()
        .boundingBox();
      return !!r && !!t && t.x + t.width <= r.x + r.width && t.width > 0;
    },
  );
  await check(
    "SB-17",
    "Sidebar",
    "hover",
    "⋯ shows on hover",
    "Sidebar and panel states",
    "1",
    async () => {
      await row("Coder").hover();
      await settle(page);
      return one(nav.getByRole("button", { name: "More for Coder" }), "opacity");
    },
  );
  await nav.getByRole("button", { name: "More for Coder" }).click();
  const menu = page.getByRole("menu", { name: "Coder menu" });
  await shot(page, "sidebar-menu");
  await check(
    "SB-18",
    "Sidebar menu",
    "open",
    "Items: Pin to the top, Open profile, Change look",
    "Sidebar and panel states",
    ["Pin to the top", "Open profile", "Change look"],
    () => menu.getByRole("menuitem").allTextContents(),
  );
  await check(
    "SB-19",
    "Sidebar menu",
    "open",
    "Menu is s2, line-2 edge, radius 12, 4px padding, 32px items",
    SPEC,
    [c.s2, c.line2, "12px", "4px", 32],
    async () => [
      ...(await css(
        menu,
        "background-color",
        "border-top-color",
        "border-top-left-radius",
        "padding-top",
      )),
      (await size(menu.getByRole("menuitem").first()))[1],
    ],
  );
  await check("SB-20", "Sidebar menu", "hover", "An item hovered is s3", SPEC, c.s3, () =>
    hover(page, menu.getByRole("menuitem").first(), "background-color"),
  );
  await check("SB-21", "Sidebar menu", "keyboard", "Escape closes it", "Motion", 0, async () => {
    await page.keyboard.press("Escape");
    await settle(page);
    return menu.count();
  });
  await check(
    "SB-22",
    "Sidebar",
    "no results",
    'Search with no match says No bot called "xyz".',
    "Sidebar and panel states",
    'No bot called "xyz".',
    async () => {
      await nav.getByRole("textbox", { name: "Search bots" }).fill("xyz");
      return (await nav.getByText("No bot called").textContent())?.replace(/[“”]/g, '"');
    },
  );
  await nav.getByRole("textbox", { name: "Search bots" }).fill("");
  await check(
    "SB-23",
    "Sidebar",
    "default",
    "The owner row: avatar 28, name 14px, a 28px gear",
    B,
    [28, "14px", 28],
    async () => [
      (await size(nav.locator("[data-avatar]")))[0],
      await one(nav.getByText("Sam", { exact: true }), "font-size"),
      (await size(nav.getByRole("button", { name: "Settings" })))[0],
    ],
  );
  await check(
    "SB-24",
    "Sidebar",
    "default",
    "New bot is a 28px icon button at the top right",
    B,
    [28, 28],
    () => size(nav.getByRole("button", { name: "New bot" })),
  );
  const width = async () => (await size(nav))[0];
  const edge = page.getByRole("separator", { name: "Resize sidebar" });
  const drag = async (x: number) => {
    const b = await edge.boundingBox();
    if (!b) throw new Error("no edge");
    await page.mouse.move(b.x + b.width / 2, 400);
    await page.mouse.down();
    await page.mouse.move(x, 400, { steps: 5 });
    await page.mouse.up();
    return width();
  };
  const O = "Owner, 2026-12-22";
  await check(
    "SB-25",
    "Sidebar",
    "resize",
    "Dragging its right edge sets the width, from 220 to 420",
    O,
    [350, 420, 220],
    async () => [await drag(350), await drag(900), await drag(20)],
  );
  await check("SB-26", "Sidebar", "resize", "A reload keeps the width", O, 220, async () => {
    await page.reload();
    await nav.waitFor();
    return width();
  });
  await check(
    "SB-27",
    "Sidebar",
    "resize, keyboard",
    "The arrow keys move the edge 16px",
    O,
    [236, 220],
    async () => {
      await edge.focus();
      await page.keyboard.press("ArrowRight");
      const a = await width();
      await page.keyboard.press("ArrowLeft");
      return [a, await width()];
    },
  );
  await check(
    "SB-28",
    "Sidebar",
    "resize",
    "A double-click puts it back to 272",
    O,
    272,
    async () => {
      await edge.dblclick();
      return width();
    },
  );
});

test("controls in every state", async ({ page, app }) => {
  await app();
  const plus = page.getByRole("button", { name: "New bot" });
  await check(
    "CT-01",
    "Icon button",
    "default",
    "Clear, ink-2, radius 8",
    SPEC,
    [c.clear, c.ink2, "8px"],
    () => css(plus, "background-color", "color", "border-top-left-radius"),
  );
  await check("CT-02", "Icon button", "hover", "s3 with ink-1", SPEC, [c.s3, c.ink1], async () => [
    await hover(page, plus, "background-color"),
    await one(plus, "color"),
  ]);
  await check("CT-03", "Icon button", "pressed", "s4", SPEC, c.s4, () =>
    pressed(page, plus, "background-color"),
  );
  await check(
    "CT-04",
    "Icon button",
    "focus",
    "2px ink ring, 2px outside",
    SPEC,
    ["2px", "solid", c.ink1, "2px"],
    async () => [...(await ring(page, plus)), await one(plus, "outline-offset")],
  );
  await plus.click();
  const d = page.getByRole("dialog", { name: "New bot" });
  const create = d.getByRole("button", { name: "Create" });
  const cancel = d.getByRole("button", { name: "Cancel" });
  const name = d.getByRole("textbox", { name: "Name" });
  await settle(page);
  await shot(page, "new-bot");
  await check(
    "CT-05",
    "Primary button",
    "default",
    "ink-1 fill, dark text, 32 high, radius 8, 13/500",
    SPEC,
    [c.ink1, c.onLight, "8px", "13px", "500", 32],
    async () => [
      ...(await css(
        create,
        "background-color",
        "color",
        "border-top-left-radius",
        "font-size",
        "font-weight",
      )),
      (await size(create))[1],
    ],
  );
  await check("CT-06", "Primary button", "hover", "#ffffff", SPEC, c.white, () =>
    hover(page, create, "background-color"),
  );
  await check("CT-07", "Primary button", "pressed", "#d4d4d4", SPEC, c.pressedPrimary, () =>
    pressed(page, create, "background-color"),
  );
  await check(
    "CT-08",
    "Primary button",
    "focus",
    "2px ink ring, 2px outside",
    SPEC,
    ["2px", "solid", c.ink1, "2px"],
    async () => [...(await ring(page, create)), await one(create, "outline-offset")],
  );
  await check(
    "CT-09",
    "Secondary button",
    "default",
    "s3, ink-1, no edge, 13/500, 32 high",
    SPEC,
    [c.s3, c.ink1, "0px", "13px", "500", 32],
    async () => [
      ...(await css(
        cancel,
        "background-color",
        "color",
        "border-top-width",
        "font-size",
        "font-weight",
      )),
      (await size(cancel))[1],
    ],
  );
  await check("CT-10", "Secondary button", "hover", "s4", SPEC, c.s4, () =>
    hover(page, cancel, "background-color"),
  );
  await check("CT-11", "Secondary button", "pressed", "s5", SPEC, c.s5, () =>
    pressed(page, cancel, "background-color"),
  );
  await check(
    "CT-12",
    "Field",
    "default",
    "40 high, s2, line-3 edge, radius 8, 13px",
    SPEC,
    [40, c.s2, c.line3, "8px", "13px"],
    async () => {
      await create.focus();
      await page.mouse.move(2, 2);
      await settle(page);
      return [
        (await size(name))[1],
        ...(await css(
          name,
          "background-color",
          "border-top-color",
          "border-top-left-radius",
          "font-size",
        )),
      ];
    },
  );
  await check("CT-13", "Field", "hover", "s5 edge", SPEC, c.s5, () =>
    hover(page, name, "border-top-color"),
  );
  await check(
    "CT-14",
    "Field",
    "focus",
    "#6b6b70 edge, no ring",
    SPEC,
    [c.off, false],
    async () => {
      await name.focus();
      await settle(page);
      const [b, s] = await css(name, "border-top-color", "box-shadow");
      return [b, s.includes("rgb(237, 237, 237)") && s.includes("1px")];
    },
  );
  await check("CT-15", "Field", "placeholder", "ink-3", SPEC, c.ink3, () =>
    name.evaluate((e) => getComputedStyle(e, "::placeholder").color),
  );
  await check(
    "CT-16",
    "New bot",
    "error",
    "A name already in use is refused, says to choose another, and makes no second bot",
    "New bot and Change look",
    ["Couldn't create: Another bot has that name. Choose another name.", 1],
    async () => {
      await name.fill("Coder");
      await create.click();
      await page.waitForTimeout(1500);
      await shot(page, "new-bot-duplicate");
      const said = (await d.count())
        ? await d
            .getByRole("alert")
            .first()
            .textContent({ timeout: 1000 })
            .catch(() => "nothing")
        : "nothing: the dialog closed";
      const bots: { id: number; name: string }[] = await (
        await page.request.get(`${origin}/api/bots`)
      ).json();
      const same = bots.filter((b) => b.name === "Coder").sort((x, y) => x.id - y.id);
      for (const b of same.slice(1)) await page.request.delete(`${origin}/api/bots/${b.id}`);
      return [said, same.length];
    },
  );
  await page.goto(origin);
  await plus.click();
  await settle(page);
  const seg = d.getByRole("radiogroup", { name: "Effort" });
  const low = seg.getByRole("radio", { name: "Low" });
  const med = seg.getByRole("radio", { name: "Medium" });
  await check(
    "CT-17",
    "Segment",
    "default",
    "Clear, ink-2, 28 high, radius 6, 12/500",
    SPEC,
    [c.clear, c.ink2, "6px", "12px", "500", 28],
    async () => {
      await page.mouse.move(2, 2);
      await settle(page);
      return [
        ...(await css(
          low,
          "background-color",
          "color",
          "border-top-left-radius",
          "font-size",
          "font-weight",
        )),
        (await size(low))[1],
      ];
    },
  );
  await check("CT-18", "Segment", "hover", "s3, ink-1", SPEC, [c.s3, c.ink1], async () => [
    await hover(page, low, "background-color"),
    await one(low, "color"),
  ]);
  await check("CT-19", "Segment", "pressed", "s4", SPEC, c.s4, () =>
    pressed(page, low, "background-color"),
  );
  await check("CT-20", "Segment", "selected", "s4, ink-1", SPEC, [c.s4, c.ink1], () =>
    css(med, "background-color", "color"),
  );
  await check("CT-21", "Segment", "selected + hover", "s5", SPEC, c.s5, () =>
    hover(page, med, "background-color"),
  );
  await check("CT-22", "Segment", "selected + pressed", "s3", SPEC, c.s3, () =>
    pressed(page, med, "background-color"),
  );
  await check(
    "CT-23",
    "Segment",
    "track",
    "s2, radius 8, 2px padding and gap",
    SPEC,
    [c.s2, "8px", "2px", "2px"],
    () => css(seg, "background-color", "border-top-left-radius", "padding-top", "column-gap"),
  );
  await check(
    "CT-24",
    "Segment",
    "keyboard",
    "ArrowRight moves the choice and the focus",
    SPEC,
    ["true", "High"],
    async () => {
      await med.focus();
      await page.keyboard.press("ArrowRight");
      const h = seg.getByRole("radio", { name: "High" });
      return [
        await h.getAttribute("aria-checked"),
        await page.evaluate(() => document.activeElement?.textContent),
      ];
    },
  );
  const model = d.getByRole("button", { name: /^Model/ });
  await check(
    "CT-25",
    "Select button",
    "default",
    "28 high, s3, 12/500",
    "New bot and Change look",
    [28, c.s3, "12px", "500"],
    async () => [
      (await size(model))[1],
      ...(await css(model, "background-color", "font-size", "font-weight")),
    ],
  );
  await check("CT-26", "Colour swatch", "hover", "A ring in s1 and ink-3", SPEC, true, async () => {
    const s = d
      .getByRole("radiogroup", { name: "Colour" })
      .getByRole("radio", { checked: false })
      .first();
    await s.hover();
    await settle(page);
    return (await one(s, "box-shadow")).includes("139, 139, 145");
  });
  await check(
    "CT-27",
    "Colour swatch",
    "selected",
    "24px with a ring in s1 and ink-1",
    SPEC,
    [24, true],
    async () => {
      const s = d.getByRole("radiogroup", { name: "Colour" }).getByRole("radio", { checked: true });
      return [(await size(s))[0], (await one(s, "box-shadow")).includes("237, 237, 237")];
    },
  );
  await check(
    "CT-28",
    "Primary button",
    "loading",
    "s4 fill, ink-1 text, a spinner, not clickable",
    SPEC,
    [c.s4, c.ink1, true, true],
    async () => {
      const go = await cut(page, "**/api/bots");
      await name.fill("Held");
      await create.click();
      await page.mouse.move(2, 2);
      await settle(page);
      const v = [
        ...(await css(create, "background-color", "color")),
        await create.isDisabled(),
        (await create.locator("svg").count()) === 1,
      ];
      await shot(page, "primary-busy");
      go();
      return v;
    },
  );
});

test("dialogs: new bot, change look", async ({ page, app }) => {
  await app();
  await page.getByRole("button", { name: "New bot" }).click();
  const d = page.getByRole("dialog", { name: "New bot" });
  await settle(page);
  const N = "New bot and Change look";
  await check(
    "DL-01",
    "New bot",
    "open",
    "480 wide, s1, line-2 edge, radius 16",
    N,
    [480, c.s1, c.line2, "1px", "16px"],
    async () => [
      (await size(d))[0],
      ...(await css(
        d,
        "background-color",
        "border-top-color",
        "border-top-width",
        "border-top-left-radius",
      )),
    ],
  );
  await check("DL-02", "New bot", "open", "Title 16/500", N, ["16px", "500"], () =>
    css(d.getByRole("heading", { name: "New bot" }), "font-size", "font-weight"),
  );
  await check("DL-03", "New bot", "open", "Close is a 32px icon button", N, [32, 32], () =>
    size(d.getByRole("button", { name: "Close" })),
  );
  await check("DL-04", "New bot", "open", "Field label 12px ink-2", N, ["12px", c.ink2], () =>
    css(d.locator("label").first(), "font-size", "color"),
  );
  await check(
    "DL-05",
    "New bot",
    "open",
    "Look arrows are 32px; the creature is 96px",
    N,
    [32, 32, 96],
    async () => [
      (await size(d.getByRole("button", { name: "Previous look" })))[0],
      (await size(d.getByRole("button", { name: "Next look" })))[0],
      (
        await size(
          d
            .locator("svg")
            .filter({ has: page.locator("path") })
            .nth(2),
        )
      )[0],
    ],
  );
  await check(
    "DL-06",
    "New bot",
    "open",
    "Nine colours, the eighth called Violet",
    N,
    ["Brown", "Orange", "Amber", "Green", "Teal", "Sky", "Blue", "Violet", "Pink"],
    () =>
      d
        .getByRole("radiogroup", { name: "Colour" })
        .getByRole("radio")
        .evaluateAll((e) => e.map((x) => x.getAttribute("aria-label"))),
  );
  await check("DL-07", "New bot", "keyboard", "Escape closes it", "Motion", 0, async () => {
    await page.keyboard.press("Escape");
    await settle(page);
    return d.count();
  });
  await page.getByRole("link").filter({ hasText: "Coder" }).hover();
  await page.getByRole("button", { name: "More for Coder" }).click();
  await page.getByRole("menuitem", { name: "Change look" }).click();
  const l = page.getByRole("dialog", { name: "Change look" });
  await settle(page);
  await shot(page, "change-look");
  await check(
    "DL-08",
    "Change look",
    "open",
    "480 wide, the bot's name under the title at 12px ink-2, Cancel and Save",
    N,
    [480, "12px", c.ink2, ["Cancel", "Save"]],
    async () => [
      (await size(l))[0],
      ...(await css(l.getByText("Coder", { exact: true }), "font-size", "color")),
      (await l.getByRole("button").allTextContents()).filter((t) => /Cancel|Save/.test(t)),
    ],
  );
  await page.keyboard.press("Escape");
});

test("chat", async ({ page, app }) => {
  await app();
  const id = await botId(page, "Catch-up");
  await page.goto(`${origin}/bots/${id}`);
  const B = "Chat with side panel",
    N = "Chat: notices, badges and briefs",
    K = "Chat: cards",
    O = "Chat: card outcomes";
  const log = page.getByRole("log");
  await log.getByText("Show me how cards end.").waitFor();
  await settle(page);
  await shot(page, "chat-bottom");
  const mine = log.locator('[data-from="owner"] p').last();
  const his = log.locator('[data-from="bot"]').filter({ hasText: "Here's the reply" });
  await check(
    "CH-01",
    "Chat header",
    "default",
    "The island: 36 high pill, s3, line-2 edge, 14/500",
    B,
    [36, c.s3, c.line2, "14px", "500"],
    async () => {
      const i = page.getByRole("link", { name: "Open Catch-up's profile" });
      return [
        (await size(i))[1],
        ...(await css(i, "background-color", "border-top-color")),
        ...(await css(i.getByText("Catch-up"), "font-size", "font-weight")),
      ];
    },
  );
  await check("CH-02", "Chat header", "default", "The panel button is 32px", B, [32, 32], () =>
    size(page.getByRole("button", { name: "Show side panel" })),
  );
  await check(
    "CH-03",
    "Chat",
    "default",
    "Your bubble: bot colour at 24%, 16px, line 24, radius 16, 8/12 padding",
    B,
    ["16px", "24px", "16px", "8px", "12px", true],
    async () => {
      const [bg, ...r] = await css(
        mine,
        "background-color",
        "font-size",
        "line-height",
        "border-top-left-radius",
        "padding-top",
        "padding-left",
      );
      return [...r, /0\.24\)$/.test(bg)];
    },
  );
  await check(
    "CH-04",
    "Chat",
    "default",
    "A bot's bubble: s2, ink-1, 16px, radius 16",
    B,
    [c.s2, c.ink1, "16px", "16px"],
    () => css(his, "background-color", "color", "font-size", "border-top-left-radius"),
  );
  await check(
    "CH-05",
    "Chat",
    "default",
    "A bot's bubble is at most 78% wide, yours 70%",
    "Setup questions",
    ["78%", "70%"],
    async () => [
      await one(his, "max-width"),
      await one(log.locator('[data-from="owner"]').last(), "max-width"),
    ],
  );
  const notice = log.locator("[data-notice]").filter({ hasText: "loops.md" });
  await check(
    "CH-06",
    "Notice",
    "default",
    "24 high, 12px ink-3, centred",
    N,
    [24, "12px", c.ink3],
    async () => [(await size(notice))[1], ...(await css(notice, "font-size", "color"))],
  );
  await check("CH-07", "Notice", "hover", "s2 with ink-1", N, [c.s2, c.ink1], async () => [
    await hover(page, notice, "background-color"),
    await one(notice, "color"),
  ]);
  await check(
    "CH-08",
    "Notice",
    "default",
    "Skill and persona notices read 'Saved skill status-update' and 'Set Catch-up's job and voice'",
    N,
    [1, 1],
    async () => [
      await log.getByText("Saved skill status-update").first().count(),
      await log.getByText("Set Catch-up's job and voice").count(),
    ],
  );
  const badge = log.getByRole("button", { name: "Open Morning brief routine" }).first();
  await check(
    "CH-09",
    "Brief",
    "default",
    "Badge 12px in the bot's colour with name and time",
    N,
    ["12px", "rgb(242, 107, 46)", true],
    async () => [
      ...(await css(badge, "font-size", "color")),
      /^Morning brief · \d+:\d\d$/.test((await badge.textContent()) ?? ""),
    ],
  );
  await check(
    "CH-10",
    "Brief",
    "half read",
    "The status line sits above the text, 12px ink-3",
    N,
    ["12px", c.ink3],
    () => css(log.getByText(/^Late: ran at/).first(), "font-size", "color"),
  );
  await check(
    "CH-11",
    "Brief",
    "error",
    "A run that couldn't run: failed colour, 13px, radius 16",
    N,
    [c.failed, "13px", "16px"],
    () =>
      css(
        log.getByRole("alert").filter({ hasText: "Couldn't run." }),
        "color",
        "font-size",
        "border-top-left-radius",
      ),
  );
  const ends: [string, string, string][] = [
    ["Sent to Sam Kumar", "done", c.done],
    ["Edited and sent", "done", c.done],
    ["Saved to me.md", "done", c.done],
    ["Job and voice set", "done", c.done],
    ["Discarded", "closed", c.ink2],
    ["Replaced by a newer card", "closed", c.ink2],
    ["Stale — redraft?", "needs a look", c.needsYou],
    ["May have been sent — check Slack", "needs a look", c.needsYou],
    ["Not done — Slack refused: channel_not_found", "failed", c.failed],
  ];
  let i = 0;
  for (const [t, s, col] of ends)
    await check(
      `OC-${String(++i).padStart(2, "0")}`,
      "Card outcome",
      s,
      `"${t}" on one line, 13px, in its colour`,
      O,
      ["13px", col],
      () => css(log.locator("[data-card]").filter({ hasText: t }), "font-size", "color"),
    );
  await check("OC-10", "Card outcome", "needs a look", "Stale offers Redraft", O, 1, () =>
    log.getByRole("button", { name: "Redraft" }).count(),
  );
  const card = (t: string) => log.locator("article[data-card]").filter({ hasText: t });
  const send = card("Slack message");
  await check(
    "CD-01",
    "Card",
    "pending",
    "440 wide, s1, line-2 edge, radius 16",
    K,
    [440, c.s1, c.line2, "16px"],
    async () => [
      (await size(send))[0],
      ...(await css(send, "background-color", "border-top-color", "border-top-left-radius")),
    ],
  );
  await check(
    "CD-02",
    "Card",
    "pending",
    "'Needs your OK' in amber, 12px",
    K,
    ["12px", c.needsYou],
    () => css(send.getByText("Needs your OK"), "font-size", "color"),
  );
  await check("CD-03", "Card", "pending", "Title 14/500", K, ["14px", "500"], () =>
    css(send.getByText("Slack message"), "font-size", "font-weight"),
  );
  await check(
    "CD-04",
    "Card: send",
    "pending",
    "Buttons: Send, Edit, Discard",
    K,
    ["Send", "Edit", "Discard"],
    () => send.getByRole("button").allTextContents(),
  );
  await check(
    "CD-05",
    "Card: me.md",
    "pending",
    "Title 'Wants to add to me.md'",
    K,
    "Wants to add to me.md",
    async () => (await card("me.md").locator(".text-title").first().textContent())?.trim(),
  );
  await check(
    "CD-06",
    "Card: me.md",
    "pending",
    "Buttons: Approve, Edit, Discard",
    K,
    ["Approve", "Edit", "Discard"],
    () => card("me.md").getByRole("button").allTextContents(),
  );
  await check(
    "CD-07",
    "Card: persona",
    "pending",
    "Buttons: Approve, Edit, Discard",
    K,
    ["Approve", "Edit", "Discard"],
    () => card("Job and voice").getByRole("button").allTextContents(),
  );
  await check(
    "CD-08",
    "Card: job",
    "pending",
    "The first button is always Send, Approve or Save",
    K,
    true,
    async () =>
      ["Send", "Approve", "Save"].includes(
        (await card("Code job").getByRole("button").first().textContent()) ?? "",
      ),
  );
  await check(
    "CD-09",
    "Card",
    "hover",
    "A pending card's fields sit in s2 with a line-1 edge, radius 8",
    K,
    [c.s2, c.line1, "8px"],
    () =>
      css(
        send.locator("div.overflow-hidden"),
        "background-color",
        "border-top-color",
        "border-top-left-radius",
      ),
  );
  await send.getByRole("button", { name: "Edit" }).click();
  await shot(page, "card-editing");
  await check(
    "CD-10",
    "Card: send",
    "editing",
    "Says Editing in a pill with a line-2 edge; buttons Send and Cancel",
    K,
    ["Editing", "1px", c.line2, ["Send", "Cancel"]],
    async () => {
      const e = send.getByText("Editing", { exact: true });
      return [
        await e.textContent(),
        ...(await css(e, "border-top-width", "border-top-color")),
        await send.getByRole("button").allTextContents(),
      ];
    },
  );
  await check(
    "CD-11",
    "Card: send",
    "editing",
    "The editor is the text font at 13px in a field with a line-3 edge",
    K,
    ["13px", true, c.line3],
    async () => {
      const t = send.getByRole("textbox");
      await page.mouse.move(2, 2);
      await page.locator("body").click({ position: { x: 640, y: 30 } });
      await settle(page);
      const [fs, ff, b] = await css(t, "font-size", "font-family", "border-top-color");
      return [fs, ff.includes(sans), b];
    },
  );
  await check(
    "CD-12",
    "Card: send",
    "boundary",
    "Send is off while the edited text is blank",
    K,
    true,
    async () => {
      await send.getByRole("textbox").fill("   ");
      return send.getByRole("button", { name: "Send" }).isDisabled();
    },
  );
  await send.getByRole("button", { name: "Cancel" }).click();
  await page.reload();
  await log.getByText("Tell Sam").waitFor();
  await check(
    "CD-14",
    "Card: send",
    "error",
    "A click that fails: a red 13px line above the buttons; the card stays",
    O,
    ["Couldn't send: Reef lost its connection. Try again.", "13px", c.failed, 1],
    async () => {
      await page.route("**/cards/*", (r) => r.abort());
      await send.getByRole("button", { name: "Send" }).click();
      const a = send.getByRole("alert");
      const v = [
        await a.textContent(),
        ...(await css(a, "font-size", "color")),
        await send.count(),
      ];
      await page.unroute("**/cards/*");
      return v;
    },
  );
  await page.reload();
  await log.getByText("Tell Sam").waitFor();
  const box = page.getByRole("textbox", { name: /^Message/ });
  const form = page.locator("form").filter({ has: box });
  const sendB = page.locator('form button[aria-label="Send"]');
  await check(
    "CM-01",
    "Composer",
    "default",
    "48 high, s2, line-3 edge, radius 16, 16px text, 'Message Catch-up'",
    B,
    [48, c.s2, "16px", "16px", "Message Catch-up"],
    async () => [
      (await size(form))[1],
      ...(await css(form, "background-color", "border-top-left-radius")),
      await one(box, "font-size"),
      await box.getAttribute("placeholder"),
    ],
  );
  await check("CM-02", "Composer", "focus", "s5 edge, no ring", SPEC, [c.s5, false], async () => {
    await box.focus();
    await settle(page);
    const [b, s] = await css(form, "border-top-color", "box-shadow");
    return [b, s.includes("237, 237, 237")];
  });
  await check(
    "CM-03",
    "Composer",
    "empty",
    "Send is a 32px circle, s4 fill, ink-3 arrow, disabled",
    "Setup questions",
    [[32, 32], true, c.s4, c.ink3, true],
    async () => [
      await size(sendB),
      Number.parseFloat(await one(sendB, "border-top-left-radius")) >= 16,
      ...(await css(sendB, "background-color", "color")),
      await sendB.isDisabled(),
    ],
  );
  await check(
    "CM-04",
    "Composer",
    "typed",
    "Send turns ink-1 as soon as there is text",
    N,
    [c.ink1, false],
    async () => {
      await box.fill("Hi");
      await settle(page);
      return [await one(sendB, "background-color"), await sendB.isDisabled()];
    },
  );
  await check(
    "CM-05",
    "Composer",
    "pressed",
    "Send pressed is #d4d4d4",
    SPEC,
    c.pressedPrimary,
    () => pressed(page, sendB, "background-color"),
  );
  await check("CM-06", "Composer", "boundary", "Only spaces keeps Send off", N, true, async () => {
    await box.fill("   ");
    return sendB.isDisabled();
  });
  await check(
    "CM-07",
    "Composer",
    "boundary",
    "Grows to 192px of text (8 lines), then scrolls",
    B,
    true,
    async () => {
      await box.fill(Array.from({ length: 30 }, (_, k) => `line ${k}`).join("\n"));
      await settle(page);
      // The board gives the room for the words; the box's own padding comes on top.
      const [top, bottom] = await css(box, "padding-top", "padding-bottom");
      const h = (await size(box))[1] - Number.parseFloat(top) - Number.parseFloat(bottom);
      const scrolls = await box.evaluate((el) => el.scrollHeight > el.clientHeight);
      return h <= 192 && h >= 180 && scrolls;
    },
  );
  await box.fill("");
  await check(
    "CM-08",
    "Composer",
    "send fails",
    "The error line is in the failed colour (#f19a9d) and the words come back",
    SPEC,
    [c.failed, "Keep me"],
    async () => {
      await page.route("**/messages", (r) => r.abort());
      await box.fill("Keep me");
      await page.keyboard.press("Enter");
      const a = page.locator('p[role="alert"]').filter({ hasText: "lost its connection" });
      const v = [await one(a, "color"), await box.inputValue()];
      await page.unroute("**/messages");
      await shot(page, "composer-error");
      return v;
    },
  );
  await box.fill("");
  await check(
    "CH-12",
    "Chat",
    "keyboard",
    "Text in a bot's bubble can be selected",
    "Chat",
    "text",
    () => one(log, "user-select"),
  );
  await page.goto(`${origin}/bots/${await botId(page, "Notes")}`);
  await check(
    "CD-13",
    "Card: send",
    "sending",
    "Sending…: the first button spins on s4; Edit and Discard stay, disabled",
    O,
    ["Sending…", c.s4, ["Sending…", "Edit", "Discard"]],
    async () => {
      const b = send.getByRole("button").first();
      await b.waitFor();
      await shot(page, "card-sending");
      return [
        await b.textContent(),
        await one(b, "background-color"),
        await send.getByRole("button").allTextContents(),
      ];
    },
  );
  const cid = await botId(page, "Coder");
  await page.goto(`${origin}/bots/${cid}`);
  const jb = page.getByRole("button", { name: "Open job j3f2a1" });
  await check(
    "CH-13",
    "Job badge",
    "default",
    "24px pill reading 'Job j3f2a1 · done'",
    N,
    [24, "Job j3f2a1 · done"],
    async () => [(await size(jb))[1], (await jb.textContent())?.trim()],
  );
  await check(
    "CH-14",
    "Job badge",
    "default",
    "In Crab's clay (#d97757), not the bot's colour",
    N,
    "rgb(217, 119, 87)",
    () => one(jb, "color"),
  );
  await shot(page, "coder-chat");
  const long = await botId(
    page,
    "A bot with a very long name that must not push the time or the dot out of its row",
  );
  await page.goto(`${origin}/bots/${long}`);
  await log.getByText("https://example.com").waitFor();
  await settle(page);
  await shot(page, "long-name");
  await check(
    "CH-15",
    "Chat",
    "boundary",
    "A long word wraps inside its bubble: nothing scrolls sideways",
    "Rule",
    [0, 0],
    () =>
      page.evaluate(() => {
        const l = document.querySelector('[role="log"]') as HTMLElement;
        return [l.scrollWidth - l.clientWidth, document.documentElement.scrollWidth - innerWidth];
      }),
  );
  await check(
    "CH-16",
    "Chat header",
    "boundary",
    "A very long bot name does not run under the panel button",
    "Rule",
    true,
    async () => {
      const i = await page.locator("header a").first().boundingBox();
      const p = await page.getByRole("button", { name: "Show side panel" }).boundingBox();
      const m = await page.locator("main").boundingBox();
      return !!i && !!p && !!m && i.x + i.width <= p.x && i.x >= m.x;
    },
  );
});

test("setup questions and chips", async ({ page, app }) => {
  await app();
  const S = "Setup questions";
  await page.goto(`${origin}/bots/${await botId(page, "Planner")}`);
  const q = page.getByRole("region", { name: "Question 2 of 3" });
  await q.waitFor();
  await settle(page);
  await shot(page, "setup-question");
  const opt = q.getByRole("button", { name: /Each morning/ });
  await check(
    "SQ-01",
    "Setup question",
    "open",
    "460 wide, s1, line-2 edge, radius 16, 16px padding",
    S,
    [460, c.s1, c.line2, "16px", "16px"],
    async () => [
      (await size(q))[0],
      ...(await css(
        q,
        "background-color",
        "border-top-color",
        "border-top-left-radius",
        "padding-top",
      )),
    ],
  );
  await check(
    "SQ-02",
    "Setup question",
    "open",
    "Question 16/500, 'Pick one' 13px ink-2",
    S,
    ["16px", "500", "13px", c.ink2],
    async () => [
      ...(await css(q.getByRole("heading"), "font-size", "font-weight")),
      ...(await css(q.getByText("Pick one"), "font-size", "color")),
    ],
  );
  await check(
    "SQ-03",
    "Setup question",
    "open",
    "Answered steps are filled in the running blue, the rest s4",
    S,
    [c.running, c.running, c.s4],
    () =>
      q
        .locator('[aria-hidden="true"] > span')
        .evaluateAll((e) => e.slice(0, 3).map((x) => getComputedStyle(x).backgroundColor)),
  );
  await check(
    "SQ-04",
    "Setup option",
    "default",
    "48 high, line-2 edge, radius 8, 14px, clear",
    S,
    [48, c.line2, "8px", "14px", c.clear],
    async () => [
      (await size(opt))[1],
      ...(await css(
        opt,
        "border-top-color",
        "border-top-left-radius",
        "font-size",
        "background-color",
      )),
    ],
  );
  await check("SQ-05", "Setup option", "hover", "s2", S, c.s2, () =>
    hover(page, opt, "background-color"),
  );
  await check("SQ-06", "Setup option", "pressed", "s3", S, c.s3, () =>
    pressed(page, opt, "background-color"),
  );
  await check("SQ-07", "Setup question", "nothing picked", "Next is off", S, true, () =>
    q.getByRole("button", { name: "Next" }).isDisabled(),
  );
  await check(
    "SQ-08",
    "Setup option",
    "selected",
    "s4 fill with an ink-1 edge",
    S,
    [c.s4, c.ink1],
    async () => {
      await opt.click();
      await page.mouse.move(2, 2);
      await settle(page);
      return css(opt, "background-color", "border-top-color");
    },
  );
  await shot(page, "setup-selected");
  await check(
    "SQ-09",
    "Setup option",
    "keyboard",
    "Pressing 2 picks the second option",
    S,
    "true",
    async () => {
      await page.keyboard.press("2");
      return q.getByRole("button", { name: /Morning and evening/ }).getAttribute("aria-pressed");
    },
  );
  await check(
    "SQ-11",
    "Setup question",
    "typed",
    "Typing clears the picked option and keeps Next on",
    S,
    ["false", false],
    async () => {
      await q.getByRole("textbox", { name: "Something else" }).fill("Twice a day");
      return [
        await q.getByRole("button", { name: /Morning and evening/ }).getAttribute("aria-pressed"),
        await q.getByRole("button", { name: "Next" }).isDisabled(),
      ];
    },
  );
  await check(
    "SQ-10",
    "Setup question",
    "typed",
    "'Something else' is a field: s2 with a line-3 solid edge",
    S,
    [c.s2, c.line3, "solid"],
    () => css(q.locator("label"), "background-color", "border-top-color", "border-top-style"),
  );
  await page.goto(`${origin}/bots/${await botId(page, "Travel")}`);
  const chips = page
    .locator("button.rounded-full")
    .filter({ hasText: /Writing|Engineering|Catch-up|Planning|Something else/ });
  await chips.first().waitFor();
  await shot(page, "setup-chips");
  await check(
    "SQ-12",
    "New bot's chat",
    "empty",
    "Five chips, 28 high, s3, 13/500",
    "Empty states",
    [["Writing", "Engineering", "Catch-up", "Planning", "Something else"], 28, c.s3, "13px", "500"],
    async () => [
      await chips.allTextContents(),
      (await size(chips.first()))[1],
      ...(await css(chips.first(), "background-color", "font-size", "font-weight")),
    ],
  );
});

test("side panel and job states", async ({ page, app }) => {
  await app();
  const P = "Chat with side panel",
    J = "Job states";
  await page.goto(`${origin}/bots/${await botId(page, "Catch-up")}`);
  await page.getByRole("button", { name: "Show side panel" }).click();
  const p = page.getByRole("complementary", { name: "Catch-up's work" });
  await p.waitFor();
  await settle(page);
  await shot(page, "side-panel");
  const sec = (n: string) => p.getByRole("region", { name: n });
  await check(
    "SP-01",
    "Side panel",
    "open",
    "320 wide on s0 with a line-1 divider",
    P,
    [320, c.s0, c.line1],
    async () => [(await size(p))[0], ...(await css(p, "background-color", "border-left-color"))],
  );
  await check(
    "SP-02",
    "Side panel",
    "open",
    "Bot name 14/500 with 'View profile' 12px ink-2 under it",
    P,
    ["14px", "500", "12px", c.ink2],
    async () => [
      ...(await css(
        p.locator("header").getByText("Catch-up", { exact: true }),
        "font-size",
        "font-weight",
      )),
      ...(await css(p.getByText("View profile"), "font-size", "color")),
    ],
  );
  await check(
    "SP-03",
    "Side panel",
    "open",
    "Section titles 13/500 ink-2, counts 12/400 ink-3",
    P,
    ["13px", "500", c.ink2, "400", c.ink3],
    async () => [
      ...(await css(sec("Routines").getByRole("heading"), "font-size", "font-weight", "color")),
      ...(await css(sec("Routines").getByRole("heading").locator("span"), "font-weight", "color")),
    ],
  );
  const now = sec("Now").locator(".rounded-xl").first();
  await check(
    "SP-04",
    "Now",
    "running",
    "A card on s1 with a line-2 edge, radius 12, 12px padding",
    P,
    [c.s1, c.line2, "12px", "12px"],
    () => css(now, "background-color", "border-top-color", "border-top-left-radius", "padding-top"),
  );
  await check(
    "SP-05",
    "Now",
    "running",
    "Goal 14/500; a 16px spinner in the running blue",
    P,
    ["14px", "500", 16, c.running],
    async () => [
      ...(await css(now.getByText("How late runs are skipped"), "font-size", "font-weight")),
      Number(await now.locator("svg").first().getAttribute("width")),
      await one(now.locator("svg").first(), "color"),
    ],
  );
  await check(
    "SP-06",
    "Now",
    "running",
    "The step: 'Reading schedule_test.go', the file in mono 13px",
    P,
    [true, "13px"],
    async () => {
      const f = now.getByText("schedule_test.go");
      const [ff, fs] = await css(f, "font-family", "font-size");
      return [ff.includes(mono), fs];
    },
  );
  await check(
    "SP-07",
    "Now",
    "running",
    "Repo and kind left, the time right ('3 min')",
    P,
    true,
    async () => /^\d+ min$/.test((await now.locator(".text-meta span").last().textContent()) ?? ""),
  );
  await check("SP-08", "Now", "hover", "The card hovered is s2", P, c.s2, () =>
    hover(page, now, "background-color"),
  );
  await check(
    "SP-09",
    "Side panel",
    "open",
    "'View all jobs (7) →' 12px ink-2",
    P,
    ["View all jobs (7) →", "12px", c.ink2],
    async () => {
      await page.mouse.move(600, 400);
      await settle(page);
      const b = p.getByRole("button", { name: /View all jobs/ });
      return [await b.textContent(), ...(await css(b, "font-size", "color"))];
    },
  );
  const brief = p.getByRole("button", { name: /Morning brief/ });
  await check(
    "SP-10",
    "Routines",
    "default",
    "Rows of two lines, 48 high, 13px, the clock in the bot's colour, the time 12px ink-3",
    P,
    [48, "13px", "rgb(242, 107, 46)", "12px", c.ink3],
    async () => [
      (await size(brief))[1],
      await one(brief, "font-size"),
      await one(brief.locator("svg"), "color"),
      ...(await css(brief.locator("span").last(), "font-size", "color")),
    ],
  );
  await check(
    "SP-11",
    "Routines",
    "default",
    "A weekly routine says its day and time",
    P,
    1,
    async () =>
      p
        .getByRole("button", { name: /Weekly review/ })
        .getByText(/^Fri(days)? 17:00$/)
        .count(),
  );
  await check(
    "SP-12",
    "Routines",
    "paused",
    "A paused one is ink-2 and says Paused",
    P,
    [c.ink2, "Paused"],
    async () => {
      const r = p.getByRole("button", { name: /Evening wrap-up/ });
      return [await one(r, "color"), await r.locator("span").last().textContent()];
    },
  );
  await check(
    "SP-13",
    "Up next",
    "default",
    "Queued job then follow-up, 32 high rows",
    P,
    [2, "Queued", 32],
    async () => [
      Number(await sec("Up next").getByRole("heading").locator("span").textContent()),
      await sec("Up next")
        .getByRole("button", { name: /flaky/ })
        .locator("span")
        .last()
        .textContent(),
      (await size(sec("Up next").getByRole("button", { name: /flaky/ })))[1],
    ],
  );
  await sec("Up next").getByText("Check whether Sam replied").hover();
  await sec("Up next")
    .getByRole("button", { name: /More for Check/ })
    .click();
  await shot(page, "followup-menu");
  await check(
    "SP-14",
    "Up next menu",
    "open",
    "One item, Cancel follow-up, in the failed colour",
    "Sidebar and panel states",
    [["Cancel follow-up"], c.failed],
    async () => [
      await page.getByRole("menuitem").allTextContents(),
      await one(page.getByRole("menuitem").first(), "color"),
    ],
  );
  await page.keyboard.press("Escape");
  await check(
    "SP-15",
    "Artifacts",
    "default",
    "Newest first, three shown, then View all",
    "Artifacts",
    [3, 1],
    async () => [
      await sec("Artifacts").locator('a[href*="/artifacts/"]').count(),
      await sec("Artifacts").getByRole("link", { name: "View all" }).count(),
    ],
  );
  await check("SP-16", "Side panel", "open", "Close is 28px", P, [28, 28], () =>
    size(p.getByRole("button", { name: "Close side panel" })),
  );
  const jobs: [string, string, string, string][] = [
    ["Fix the flaky timer test", "queued", "Queued · next", c.ink2],
    ["Add retry to the webhook", "needs input", "Needs your answer", c.needsYou],
    ["Upgrade the Slack SDK", "failed", "Failed · checks", c.failed],
    ["Rewrite the importer", "stuck", "Stuck · stopped after 15 min quiet", c.needsYou],
    ["Explain the cache layer", "stopped", "Stopped by you", c.ink2],
    ["Wait on the fake clock", "done", "Done in 6 min", c.done],
  ];
  await p.getByRole("button", { name: /View all jobs/ }).click();
  const all = p.getByRole("region", { name: "All jobs" });
  await all.getByText("Wait on the fake clock").waitFor();
  await shot(page, "all-jobs");
  await check(
    "JB-01",
    "All jobs",
    "default",
    "Seven jobs, newest first",
    "Sidebar and panel states",
    [
      "Fix the flaky timer test",
      "How late runs are skipped",
      "Add retry to the webhook",
      "Upgrade the Slack SDK",
      "Rewrite the importer",
      "Explain the cache layer",
      "Wait on the fake clock",
    ],
    () => all.locator("button.w-full .truncate:first-child").allTextContents(),
  );
  await check(
    "JB-02",
    "All jobs",
    "stuck",
    "A stuck job's tag is amber, as its panel is",
    J,
    c.needsYou,
    () => one(all.getByText("stuck", { exact: true }), "color"),
  );
  let i = 2;
  for (const [goal, state, line, col] of jobs) {
    await all.getByText(goal).click();
    const job = p.getByRole("region", { name: /^Job j/ });
    await job.waitFor();
    await page.waitForTimeout(400);
    await shot(page, `job-${state.replace(" ", "-")}`);
    await check(
      `JB-${String(++i).padStart(2, "0")}`,
      "Job panel",
      state,
      `The status line says '${line}' at 12px in its colour`,
      J,
      [line, "12px", col],
      async () => {
        const l = job.locator(".text-meta").first();
        return [await l.textContent(), ...(await css(l, "font-size", "color"))];
      },
    );
    if (state === "queued")
      await check(
        "JB-09",
        "Job panel",
        state,
        "'Starts when a slot frees…' and Stop job, a 32px secondary button",
        J,
        [1, 32, c.s3],
        async () => {
          const s = job.getByRole("button", { name: "Stop job" });
          return [
            await job.getByText("Starts when a slot frees: at most 3 jobs run at once.").count(),
            (await size(s))[1],
            await one(s, "background-color"),
          ];
        },
      );
    if (state === "queued")
      await check(
        "JB-10",
        "Job panel",
        state,
        "The line under the title names the model: 'reef-bot-app · code · Sonnet'",
        J,
        "reef-bot-app · code · Sonnet",
        async () => (await job.locator("p").first().textContent())?.trim(),
      );
    if (state === "queued")
      await check(
        "JB-11",
        "Job panel",
        state,
        "Back is 12px ink-2, 28 high",
        J,
        ["12px", c.ink2, 28],
        async () => {
          const b = job.getByRole("button", { name: "Catch-up" });
          await page.mouse.move(600, 400);
          await settle(page);
          return [...(await css(b, "font-size", "color")), (await size(b))[1]];
        },
      );
    if (state === "failed")
      await check(
        "JB-12",
        "Job panel",
        state,
        "Checks 'make test · exit 1' and the verdict in the failed colour; what it ran",
        J,
        [c.failed, c.failed, "12 min · $0.84 · 1 run"],
        async () => [
          await one(job.getByText("make test · exit 1"), "color"),
          await one(job.locator("dd").filter({ hasText: /^fail/ }).locator("span"), "color"),
          await job.locator("dd").last().textContent(),
        ],
      );
    if (state === "done")
      await check(
        "JB-13",
        "Job panel",
        state,
        "PR reads 'Draft PR #41', an underlined ink-1 link",
        J,
        ["Draft PR #41", c.ink1, "underline"],
        async () => {
          const l = job.getByRole("link");
          return [await l.textContent(), ...(await css(l, "color", "text-decoration-line"))];
        },
      );
    if (state === "stopped")
      await check(
        "JB-14",
        "Job panel",
        state,
        "'Ask again in the chat to start a new one.'",
        J,
        1,
        () => job.getByText("Ask again in the chat to start a new one.").count(),
      );
    if (state === "needs input")
      await check(
        "JB-15",
        "Job panel",
        state,
        "'Answer in the chat; the job picks up from here.'",
        J,
        1,
        () => job.getByText("Answer in the chat; the job picks up from here.").count(),
      );
    await job.getByRole("button", { name: "Catch-up" }).click();
    await all.waitFor();
  }
  await all.getByRole("button", { name: "Catch-up" }).click();
  await page.goto(`${origin}/bots/${await botId(page, "Travel")}`);
  await page.getByRole("button", { name: "Show side panel" }).click();
  const e = page.getByRole("complementary", { name: "Travel's work" });
  await e.waitFor();
  await settle(page);
  await shot(page, "side-panel-empty");
  await check(
    "SP-17",
    "Side panel",
    "empty",
    "'No routines yet' in a dashed row, 13px ink-2",
    "Empty states",
    ["dashed", "13px", c.ink2],
    async () =>
      css(e.getByText("No routines yet").locator(".."), "border-top-style", "font-size", "color"),
  );
  await check(
    "SP-18",
    "Side panel",
    "empty",
    "'+ New routine' is a 28px secondary button, 12/500",
    "Empty states",
    [28, c.s3, "12px", "500"],
    async () => {
      const b = e.getByRole("button", { name: "+ New routine" });
      return [
        (await size(b))[1],
        ...(await css(b, "background-color", "font-size", "font-weight")),
      ];
    },
  );
  await check(
    "SP-19",
    "Side panel",
    "empty",
    "'Nothing scheduled. Ask Travel in the chat to remind you of something.' 12px ink-3",
    "Empty states",
    ["12px", c.ink3],
    () =>
      css(
        e.getByText("Nothing scheduled. Ask Travel in the chat to remind you of something."),
        "font-size",
        "color",
      ),
  );
});

test("routine and skill dialogs", async ({ page, app }) => {
  await app();
  const R = "Routine dialog";
  await page.goto(`${origin}/bots/${await botId(page, "Catch-up")}`);
  await page.getByRole("button", { name: "Show side panel" }).click();
  const p = page.getByRole("complementary");
  await p.getByRole("button", { name: /Weekly review/ }).click();
  const d = page.getByRole("dialog", { name: "Edit routine" });
  await d.waitFor();
  await settle(page);
  await shot(page, "routine-edit");
  await check(
    "RD-01",
    "Routine dialog",
    "edit",
    "560 wide, radius 16, title 16/500, bot name 12px ink-2",
    R,
    [560, "16px", "16px", "500"],
    async () => [
      (await size(d))[0],
      await one(d, "border-top-left-radius"),
      ...(await css(d.getByRole("heading"), "font-size", "font-weight")),
    ],
  );
  await check(
    "RD-02",
    "Routine dialog",
    "edit",
    "The time is 24/500 with 28px arrows either side",
    R,
    ["24px", "500", [28, 28], [28, 28]],
    async () => [
      ...(await css(d.locator("output"), "font-size", "font-weight")),
      await size(d.getByRole("button", { name: "Hour earlier" })),
      await size(d.getByRole("button", { name: "Hour later" })),
    ],
  );
  await check(
    "RD-03",
    "Routine dialog",
    "edit",
    "Repeat: Daily, Weekdays, Weekly, Every; minutes :00 :15 :30 :45",
    R,
    [
      ["Daily", "Weekdays", "Weekly", "Every"],
      [":00", ":15", ":30", ":45"],
    ],
    async () => [
      await d.getByRole("radiogroup", { name: "Repeat" }).getByRole("radio").allTextContents(),
      await d.getByRole("radiogroup", { name: "Minute" }).getByRole("radio").allTextContents(),
    ],
  );
  await check(
    "RD-04",
    "Routine dialog",
    "edit, weekly",
    "More than one day can be picked (Mon, Wed, Fri)",
    R,
    2,
    async () => {
      const g = d.getByRole("radiogroup", { name: "Day" });
      await g.getByRole("radio", { name: "Monday" }).click();
      await g.getByRole("radio", { name: "Friday" }).click();
      return g.locator('[aria-checked="true"]').count();
    },
  );
  await check(
    "RD-05",
    "Routine dialog",
    "edit",
    "Active is a 36×20 switch, on = ink-1",
    R,
    [[36, 20], c.ink1],
    async () => {
      const s = d.getByRole("switch", { name: "Active" });
      return [await size(s), await one(s, "background-color")];
    },
  );
  const sw = d.getByRole("switch", { name: "Active" });
  await check("CT-29", "Switch", "on + hover", "#ffffff", SPEC, c.white, () =>
    hover(page, sw, "background-color"),
  );
  await check("CT-30", "Switch", "on + pressed", "#d4d4d4", SPEC, c.pressedPrimary, () =>
    pressed(page, sw, "background-color"),
  );
  await check(
    "CT-31",
    "Switch",
    "off",
    "s4, s5 edge, ink-2 knob",
    SPEC,
    [c.s4, c.s5, c.ink2],
    async () => {
      await sw.click();
      await page.mouse.move(2, 2);
      await settle(page);
      return [
        ...(await css(sw, "background-color", "border-top-color")),
        await one(sw.locator("span"), "background-color"),
      ];
    },
  );
  await check("CT-32", "Switch", "off + hover", "s5", SPEC, c.s5, () =>
    hover(page, sw, "background-color"),
  );
  await check("CT-33", "Switch", "off + pressed", "s5", SPEC, c.s5, () =>
    pressed(page, sw, "background-color"),
  );
  await check(
    "CT-34",
    "Switch",
    "focus",
    "2px ink ring, 2px outside",
    SPEC,
    ["2px", "solid", c.ink1, "2px"],
    async () => [...(await ring(page, sw)), await one(sw, "outline-offset")],
  );
  await check(
    "RD-06",
    "Routine dialog",
    "edit",
    "Footer: Delete, Run now, Cancel, Save",
    R,
    ["Delete", "Run now", "Cancel", "Save"],
    async () => (await d.getByRole("button").allTextContents()).slice(-4),
  );
  const del = d.getByRole("button", { name: "Delete" });
  await check(
    "CT-35",
    "Delete, quiet",
    "default",
    "Clear, failed colour, 13/400",
    SPEC,
    [c.clear, c.failed, "13px", "400"],
    () => css(del, "background-color", "color", "font-size", "font-weight"),
  );
  await check(
    "CT-36",
    "Delete, quiet",
    "hover",
    "s3, still in the failed colour",
    SPEC,
    [c.s3, c.failed],
    async () => [await hover(page, del, "background-color"), await one(del, "color")],
  );
  await del.click();
  await settle(page);
  await shot(page, "routine-delete");
  await check(
    "RD-07",
    "Routine dialog",
    "delete",
    "The footer asks 'Delete Weekly review? It stops running.' in place",
    R,
    ["Delete Weekly review? It stops running.", c.failed, ["Cancel", "Delete"]],
    async () => {
      const t = d.getByText(/^Delete Weekly review/);
      return [
        await t.textContent(),
        await one(t, "color"),
        (await d.getByRole("button").allTextContents()).slice(-2),
      ];
    },
  );
  const solid = d.getByRole("button", { name: "Delete" });
  await check(
    "CT-37",
    "Delete, solid",
    "default",
    "failed fill with #2a1213 text",
    SPEC,
    [c.failed, c.onDelete],
    () => css(solid, "background-color", "color"),
  );
  await check("CT-38", "Delete, solid", "hover", "#f6b3b5", SPEC, "rgb(246, 179, 181)", () =>
    hover(page, solid, "background-color"),
  );
  await check("CT-39", "Delete, solid", "pressed", "#dd878a", SPEC, "rgb(221, 135, 138)", () =>
    pressed(page, solid, "background-color"),
  );
  await page.keyboard.press("Escape");
  await p.getByRole("button", { name: /Morning brief/ }).click();
  await settle(page);
  await shot(page, "routine-follows");
  await check(
    "RD-08",
    "Routine dialog",
    "follows",
    "A followed skill is a 28px s3 pill, 12px ink-2, with the book icon",
    R,
    [28, c.s3, "12px", c.ink2, 1],
    async () => {
      const s = page.getByRole("dialog").getByRole("button", { name: "status-update" });
      return [
        (await size(s))[1],
        ...(await css(s, "background-color", "font-size", "color")),
        await s.locator("svg").count(),
      ];
    },
  );
  await page.keyboard.press("Escape");
  await p.getByRole("button", { name: /Release watch/ }).click();
  await settle(page);
  await shot(page, "routine-45m");
  await check(
    "RD-09",
    "Routine dialog",
    "boundary",
    "A routine set to every 45 min does not show another interval as chosen",
    R,
    { line: true, chosen: "none or 45m" },
    async () => {
      const g = page.getByRole("dialog").getByRole("radiogroup", { name: "Every" });
      const on = await g.locator('[aria-checked="true"]').allTextContents();
      return {
        line:
          (await page
            .getByRole("dialog")
            .getByText(/^Runs every 45 min/)
            .count()) === 1,
        chosen: on.length === 0 || on[0] === "45m" ? "none or 45m" : on[0],
      };
    },
  );
  await page.keyboard.press("Escape");
  await p.getByRole("button", { name: /Evening wrap-up/ }).click();
  await settle(page);
  await shot(page, "routine-1807");
  await check(
    "RD-10",
    "Routine dialog",
    "boundary",
    "A routine at 18:07 shows 18:07 and no other minute as chosen",
    R,
    ["18:07", 0],
    async () => [
      await page.getByRole("dialog").locator("output").textContent(),
      await page
        .getByRole("dialog")
        .getByRole("radiogroup", { name: "Minute" })
        .locator('[aria-checked="true"]')
        .count(),
    ],
  );
  await page.keyboard.press("Escape");
  await p.getByRole("button", { name: "New routine" }).click();
  await settle(page);
  const n = page.getByRole("dialog", { name: "New routine" });
  await n.getByRole("radio", { name: "Every" }).click();
  await shot(page, "routine-new");
  await check(
    "RD-11",
    "Routine dialog",
    "new, every hour",
    "Says 'Runs every hour · first in 1 hour'",
    R,
    "Runs every hour · first in 1 hour",
    async () => n.getByText(/^Runs every/).textContent(),
  );
  await page.keyboard.press("Escape");
  const S = "Skill dialog";
  await page.goto(`${origin}/bots/${await botId(page, "Catch-up")}/profile?tab=Skills`);
  await page.getByRole("button", { name: /status-update/ }).click();
  const k = page.getByRole("dialog", { name: "Edit skill" });
  await k.waitFor();
  await settle(page);
  await shot(page, "skill");
  await check(
    "SK-01",
    "Skill dialog",
    "edit",
    "1040 wide, title in mono 16/500",
    S,
    [1040, "16px", "500", true],
    async () => {
      const h = k.getByRole("heading");
      const [fs, fw, ff] = await css(h, "font-size", "font-weight", "font-family");
      return [(await size(k))[0], fs, fw, ff.includes(mono)];
    },
  );
  await check(
    "SK-02",
    "Skill dialog",
    "edit",
    "Its routine is a chip in the bot's colour, 12px",
    S,
    ["12px", "rgb(242, 107, 46)"],
    () => css(k.getByRole("button", { name: "Morning brief" }), "font-size", "color"),
  );
  await check(
    "SK-03",
    "Skill dialog",
    "edit",
    "Hints 12px ink-3; the text is mono 13px",
    S,
    ["12px", c.ink3, "13px", true],
    async () => {
      const t = k.getByRole("textbox", { name: "How to do it" });
      const [fs, ff] = await css(t, "font-size", "font-family");
      return [
        ...(await css(k.getByText("Lowercase and dashes"), "font-size", "color")),
        fs,
        ff.includes(mono),
      ];
    },
  );
  await check(
    "SK-04",
    "Skill dialog",
    "boundary",
    "Past 8,000 characters the count is in the failed colour",
    SPEC,
    ["8,001 / 8,000", c.failed],
    async () => {
      await k.getByRole("textbox", { name: "How to do it" }).fill("x".repeat(8001));
      const s = k.getByText("/ 8,000");
      return [await s.textContent(), await one(s, "color")];
    },
  );
  await page.keyboard.press("Escape");
});

test("profile", async ({ page, app }) => {
  await app();
  const P = "Bot profile",
    E = "Empty states",
    A = "Artifacts";
  const id = await botId(page, "Catch-up");
  await page.goto(`${origin}/bots/${id}/profile`);
  const s = page.getByRole("region", { name: "Catch-up's profile" });
  await s.waitFor();
  await settle(page);
  await shot(page, "profile-general");
  await check(
    "PR-01",
    "Profile",
    "default",
    "Name 20/500, creature 40",
    P,
    ["20px", "500", 40],
    async () => [
      ...(await css(s.getByRole("heading", { level: 1 }), "font-size", "font-weight")),
      (await size(s.locator("header svg").first()))[0],
    ],
  );
  await check(
    "PR-02",
    "Profile tabs",
    "selected",
    "40 high, 13/500 ink-1 with a 2px ink-1 underline",
    P,
    [40, "13px", "500", c.ink1, 2],
    async () => {
      const t = s.getByRole("tab", { name: "General" });
      return [
        (await size(t))[1],
        ...(await css(t, "font-size", "font-weight", "color")),
        (await size(s.locator("[data-underline]")))[1],
      ];
    },
  );
  await check("PR-03", "Profile tabs", "default", "13/400 ink-2", P, ["13px", "400", c.ink2], () =>
    css(s.getByRole("tab", { name: "Memory" }), "font-size", "font-weight", "color"),
  );
  await check("PR-04", "Profile tabs", "hover", "s2 with ink-1", SPEC, [c.s2, c.ink1], async () => {
    const t = s.getByRole("tab", { name: "Memory" });
    return [await hover(page, t, "background-color"), await one(t, "color")];
  });
  await check(
    "PR-05",
    "Profile tabs",
    "keyboard",
    "ArrowRight moves to the next tab, as role=tablist promises",
    "Not in the design (ARIA)",
    "Connections",
    async () => {
      await s.getByRole("tab", { name: "General" }).focus();
      await page.keyboard.press("ArrowRight");
      return page.evaluate(() => document.activeElement?.textContent);
    },
  );
  // The arrow opens the tab it reaches, and the next checks read General.
  await s.getByRole("tab", { name: "General" }).click();
  await settle(page);
  await check(
    "PR-06",
    "Profile",
    "default",
    "Job and voice 14px; its hint 12px ink-3",
    P,
    ["14px", "12px", c.ink3],
    async () => [
      await one(s.getByText(/^You keep Sam/), "font-size"),
      ...(await css(s.getByText(/^The bot's job and voice/), "font-size", "color")),
    ],
  );
  await check(
    "PR-07",
    "Profile",
    "default",
    "Setting labels 13px ink-2 in a 120px column",
    P,
    ["13px", c.ink2, 120],
    async () => {
      const l = s.getByText("Effort", { exact: true });
      return [...(await css(l, "font-size", "color")), (await size(l))[0]];
    },
  );
  await check(
    "PR-08",
    "Profile",
    "default",
    "Time zone is a 28px s3 button, 12/500",
    P,
    [28, c.s3, "12px", "500"],
    async () => {
      const z = s.getByRole("combobox");
      return [
        (await size(z))[1],
        ...(await css(z, "background-color", "font-size", "font-weight")),
      ];
    },
  );
  await check(
    "PR-09",
    "Profile",
    "default",
    "Edit is a 28px quiet button, 12px ink-2",
    P,
    [28, "12px", c.ink2],
    async () => {
      const b = s.getByRole("button", { name: "Edit" });
      return [(await size(b))[1], ...(await css(b, "font-size", "color"))];
    },
  );
  await check(
    "PR-10",
    "Profile",
    "default",
    "Delete Catch-up in the failed colour after a line-1 rule",
    P,
    [c.failed, c.line1],
    async () => {
      const b = s.getByRole("button", { name: "Delete Catch-up" });
      return [await one(b, "color"), await one(b.locator(".."), "border-top-color")];
    },
  );
  await s.getByRole("tab", { name: "Connections" }).click();
  await page.waitForTimeout(500);
  await shot(page, "profile-connections");
  await check(
    "PR-11",
    "Profile connections",
    "connected",
    "Slack is a row with a switch, in one list: s1, line-2 edge, radius 12",
    "Connection states",
    [c.s1, c.line2, "12px", 1],
    async () => {
      const k = s.getByRole("region", { name: "Slack" });
      return [
        ...(await css(
          k.locator(".."),
          "background-color",
          "border-top-color",
          "border-top-left-radius",
        )),
        await k.getByRole("switch").count(),
      ];
    },
  );
  await s.getByRole("tab", { name: "Memory" }).click();
  await shot(page, "profile-memory");
  await check(
    "PR-12",
    "Profile memory",
    "default",
    "Rows: name in mono 13px, about and lines 12px ink-2",
    P,
    ["13px", true, "12px", c.ink2],
    async () => {
      const r = s.getByRole("button", { name: /loops\.md/ });
      const [fs, ff] = await css(r.getByText("loops.md"), "font-size", "font-family");
      return [fs, ff.includes(mono), ...(await css(r.locator(".text-xs"), "font-size", "color"))];
    },
  );
  await s.getByRole("button", { name: /loops\.md/ }).click();
  const m = page.getByRole("dialog", { name: "loops.md" });
  await m.waitFor();
  await settle(page);
  await shot(page, "memory-file");
  const M = "Memory file";
  await check(
    "MF-01",
    "Memory file",
    "read-only",
    "520×440, title 16/500, 'Catch-up · read-only'",
    M,
    [[520, 440], "16px", "500", 1],
    async () => [
      await size(m),
      ...(await css(m.getByRole("heading"), "font-size", "font-weight")),
      await m.getByText("Catch-up · read-only").count(),
    ],
  );
  await check(
    "MF-02",
    "Memory file",
    "read-only",
    "Text in mono 13px ink-1",
    M,
    [true, "13px", c.ink1],
    async () => {
      const [ff, fs, col] = await css(m.locator("pre"), "font-family", "font-size", "color");
      return [ff.includes(mono), fs, col];
    },
  );
  await page.keyboard.press("Escape");
  await check(
    "MF-03",
    "Memory file",
    "error",
    "Says 'Couldn't open done.md.' with a Try again button",
    M,
    [1, 1],
    async () => {
      await page.route("**/memory?file=*", (r) => r.fulfill({ status: 500, body: "{}" }));
      await s.getByRole("button", { name: /done\.md/ }).click();
      const x = page.getByRole("dialog", { name: "done.md" });
      await x.getByRole("alert").waitFor({ timeout: 20000 });
      await shot(page, "memory-file-error");
      return [
        await x.getByText(/Couldn't open done\.md/).count(),
        await x.getByRole("button", { name: "Try again" }).count(),
      ];
    },
  );
  await page.keyboard.press("Escape");
  await page.unroute("**/memory?file=*");
  await check(
    "MF-04",
    "Memory file",
    "gone",
    "A file that is gone says so, with no Try again: asking again can't help",
    M,
    [1, 0],
    async () => {
      await page.route("**/memory?file=*", (r) => r.fulfill({ status: 404, body: "{}" }));
      await s.getByRole("button", { name: /loops\.md/ }).click();
      const x = page.getByRole("dialog", { name: "loops.md" });
      await x.getByRole("alert").waitFor({ timeout: 20000 });
      await shot(page, "memory-file-gone");
      return [
        await x.getByText("Couldn't open loops.md. It may be gone.").count(),
        await x.getByRole("button", { name: "Try again" }).count(),
      ];
    },
  );
  await page.keyboard.press("Escape");
  await page.unroute("**/memory?file=*");
  await s.getByRole("tab", { name: "Skills" }).click();
  await shot(page, "profile-skills");
  await check(
    "PR-13",
    "Profile skills",
    "default",
    "'1 skill' with New skill; the row says 'Used by Morning brief'",
    P,
    [1, 1, 1],
    async () => [
      await s.getByText("1 skill", { exact: true }).count(),
      await s.getByRole("button", { name: "New skill" }).count(),
      await s.getByText("Used by Morning brief").count(),
    ],
  );
  await s.getByRole("tab", { name: "Artifacts" }).click();
  await s.getByText("offers.xlsx").waitFor();
  await shot(page, "profile-artifacts");
  // The owner chose files drawn small over the board's first lines in mono.
  await check(
    "PR-14",
    "Profile artifacts",
    "default",
    "A grid of cards of one height, each with its file drawn small, or its type",
    A,
    ["Job hunt", "route", 1, "XLSX", 1],
    async () => {
      const k = (name: RegExp) => s.getByRole("link", { name }).locator("[data-preview]");
      const heights = await s
        .locator('a[href*="/artifacts/"]')
        .evaluateAll((els) => els.map((el) => el.getBoundingClientRect().height));
      return [
        await k(/job-hunt\.md/)
          .locator("h1")
          .textContent(),
        await k(/fares\.csv/)
          .locator("th")
          .first()
          .textContent(),
        await k(/dashboard\.html/)
          .locator("iframe")
          .count(),
        await k(/offers\.xlsx/).textContent(),
        new Set(heights).size,
      ];
    },
  );
  await check(
    "PR-15",
    "Profile artifacts",
    "default",
    "A card is s1, radius 12; hovered it is s2",
    A,
    [c.s1, "12px", c.s2],
    async () => {
      const k = s.locator('a[href*="/artifacts/"]').first();
      await page.mouse.move(2, 2);
      await settle(page);
      const v = await css(k, "background-color", "border-top-left-radius");
      return [...v, await hover(page, k, "background-color")];
    },
  );
  // A real bot starts with loops.md and done.md, so the empty tab needs a snapshot with no files.
  const travel = await botId(page, "Travel");
  await page.route(`**/api/bots/${travel}/stream`, (r) =>
    r.fulfill({
      contentType: "text/event-stream",
      body: `event: snapshot\ndata: ${JSON.stringify({ messages: [], more: false, notices: [], questions: [], cards: [], timers: [], jobs: [], jobCount: 0, skills: [], brokenSkills: [], files: [], artifacts: [] })}\n\n`,
    }),
  );
  await page.goto(`${origin}/bots/${travel}/profile?tab=Memory`);
  await check(
    "PR-16",
    "Profile memory",
    "empty",
    "'No memory files yet. Travel writes them as it learns.' in a dashed row",
    E,
    "dashed",
    async () =>
      one(
        page.getByText("No memory files yet. Travel writes them as it learns.").locator(".."),
        "border-top-style",
      ),
  );
  await page.unroute(`**/api/bots/${travel}/stream`);
  await page.goto(`${origin}/bots/${await botId(page, "Travel")}/profile?tab=Skills`);
  await check(
    "PR-17",
    "Profile skills",
    "empty",
    "'No skills yet' with a 28px secondary '+ New skill'",
    E,
    [1, 28, c.s3],
    async () => {
      const b = page.getByRole("button", { name: "New skill" });
      await b.waitFor();
      return [
        await page.getByText("No skills yet").count(),
        (await size(b))[1],
        await one(b, "background-color"),
      ];
    },
  );
  await page.goto(`${origin}/bots/${await botId(page, "Travel")}/profile?tab=Artifacts`);
  await page.getByText("No artifacts yet").waitFor();
  await shot(page, "artifacts-empty");
  await check(
    "PR-18",
    "Profile artifacts",
    "empty",
    "'No artifacts yet' 14/500, its line 13px ink-2, Open the chat",
    "Empty views",
    ["14px", "500", "13px", c.ink2, 1],
    async () => [
      ...(await css(page.getByText("No artifacts yet"), "font-size", "font-weight")),
      ...(await css(page.getByText(/^Ask Travel for a table/), "font-size", "color")),
      await page.getByRole("link", { name: "Open the chat" }).count(),
    ],
  );
  const G = "Artifact page";
  await page.goto(`${origin}/bots/${id}/artifacts/job-hunt.md`);
  await page.getByRole("heading", { name: "job-hunt.md" }).waitFor();
  await settle(page);
  await shot(page, "artifact-md");
  await check(
    "AR-01",
    "Artifact page",
    "default",
    "Title 20/500; its line 13px ink-2; back 'Catch-up · Artifacts'",
    G,
    ["20px", "500", "13px", c.ink2, 1],
    async () => {
      const h = page.getByRole("heading", { name: "job-hunt.md" });
      return [
        ...(await css(h, "font-size", "font-weight")),
        ...(await css(h.locator("xpath=following-sibling::p"), "font-size", "color")),
        await page.getByText("Catch-up · Artifacts").count(),
      ];
    },
  );
  await check(
    "AR-02",
    "Artifact page",
    "default",
    "A History button opens and closes the history",
    G,
    1,
    () => page.getByRole("button", { name: "History" }).count(),
  );
  await check(
    "AR-03",
    "Artifact page",
    "older version",
    "An older version opens read-only and says so",
    G,
    1,
    async () => {
      await page.getByRole("complementary", { name: "History" }).getByRole("link").last().click();
      await page.waitForTimeout(400);
      await shot(page, "artifact-old");
      return page.getByText("Older version · read only").count();
    },
  );
  await page.goto(`${origin}/bots/${id}/artifacts/dashboard.html`);
  await check("AR-04", "Artifact page", "HTML page", "Says it runs sealed", G, 1, () =>
    page
      .getByText(/Runs sealed: no network, no Reef, no cookies\./)
      .waitFor()
      .then(() => 1),
  );
  await shot(page, "artifact-html");
  await page.goto(`${origin}/bots/${id}/artifacts/offers.xlsx`);
  await page.waitForTimeout(500);
  await shot(page, "artifact-file");
  await check("AR-05", "Artifact page", "any other file", "A card with Show in Finder", A, 1, () =>
    page.getByRole("button", { name: "Show in Finder" }).count(),
  );
  const broken = `**/api/bots/${id}/artifacts/job-hunt.md`;
  await page.route(broken, (r) => r.fulfill({ status: 500, body: "{}" }));
  await page.goto(`${origin}/bots/${id}/artifacts/job-hunt.md`);
  await check(
    "AR-06",
    "Artifact page",
    "error",
    "An artifact that can't load: the reason and Try again",
    "Empty views",
    [1, 1],
    async () => {
      const x = page.getByRole("dialog", { name: "job-hunt.md" });
      await x.getByRole("alert").waitFor({ timeout: 20000 });
      await shot(page, "artifact-error");
      return [
        await x.getByRole("alert").count(),
        await x.getByRole("button", { name: "Try again" }).count(),
      ];
    },
  );
  await page.unroute(broken);
  await page.goto(`${origin}/bots/${id}/artifacts/none.md`);
  await check(
    "AR-07",
    "Artifact page",
    "gone",
    "An artifact that is gone says so, with no Try again: asking again can't help",
    "Empty views",
    [1, 0],
    async () => {
      const x = page.getByRole("dialog", { name: "none.md" });
      await x.getByText("Couldn't open none.md. It may be gone.").waitFor({ timeout: 20000 });
      await shot(page, "artifact-missing");
      return [
        await x.getByRole("alert").count(),
        await x.getByRole("button", { name: "Try again" }).count(),
      ];
    },
  );
});

test("settings", async ({ page, app }) => {
  await app();
  await page.getByRole("button", { name: "Settings" }).click();
  const d = page.getByRole("dialog", { name: "Settings" });
  await d.waitFor();
  await settle(page);
  await shot(page, "settings-general");
  const G = "Settings: General",
    nav = d.getByRole("navigation");
  const go = async (n: string) => {
    await nav.getByRole("button", { name: n }).click();
    await page.waitForTimeout(400);
  };
  await check(
    "ST-01",
    "Settings",
    "open",
    "1040×760, s1, line-2 edge, radius 16; the list 232 wide on s0",
    G,
    [[1040, 760], c.s1, c.line2, "16px", 232, c.s0],
    async () => {
      const [w, h] = await size(d);
      const inner = [w, h].map((n, k) =>
        k === 0 && n === 1042 ? 1040 : k === 1 && n === 762 ? 760 : n,
      );
      return [
        inner,
        ...(await css(d, "background-color", "border-top-color", "border-top-left-radius")),
        (await size(nav))[0],
        await one(nav, "background-color"),
      ];
    },
  );
  await check(
    "ST-02",
    "Settings",
    "open",
    "Pages: General, Claude, Connections, Reef coding agent, Shared memory, Usage",
    G,
    ["General", "Claude", "Connections", "Reef coding agent", "Shared memory", "Usage"],
    () => nav.getByRole("button").allTextContents(),
  );
  await check(
    "ST-03",
    "Settings",
    "selected",
    "A row is 32 high, 14px; the open one s3 ink-1, the rest ink-2",
    G,
    [32, "14px", c.s3, c.ink1, c.ink2],
    async () => {
      const g = nav.getByRole("button", { name: "General" });
      await page.mouse.move(2, 2);
      await settle(page);
      return [
        (await size(g))[1],
        ...(await css(g, "font-size", "background-color", "color")),
        await one(nav.getByRole("button", { name: "Usage" }), "color"),
      ];
    },
  );
  await check(
    "ST-04",
    "Settings",
    "open",
    "Page title 20/500, its line 13px ink-2, section titles 12/500 ink-2",
    G,
    ["20px", "500", "13px", c.ink2, "12px", "500", c.ink2],
    async () => [
      ...(await css(d.getByRole("heading", { name: "General" }), "font-size", "font-weight")),
      ...(await css(
        d.getByText("Where Reef keeps your things, and how it runs."),
        "font-size",
        "color",
      )),
      ...(await css(d.getByRole("heading", { name: "You" }), "font-size", "font-weight", "color")),
    ],
  );
  await check(
    "ST-05",
    "General",
    "default",
    "Show in Finder is a 28px secondary button, 12/500",
    G,
    [28, c.s3, "12px", "500"],
    async () => {
      const b = d.getByRole("button", { name: "Show in Finder" });
      return [
        (await size(b))[1],
        ...(await css(b, "background-color", "font-size", "font-weight")),
      ];
    },
  );
  await check(
    "ST-06",
    "General",
    "default",
    "Twelve avatars at 32px, 8px apart, the chosen one ringed",
    "Owner avatars",
    [12, 32, "8px", 1],
    async () => {
      const a = d.getByRole("radiogroup", { name: "Avatar" });
      return [
        await a.getByRole("radio").count(),
        (await size(a.getByRole("radio").first()))[0],
        await one(a, "column-gap"),
        await a.getByRole("radio", { checked: true }).count(),
      ];
    },
  );
  await check(
    "ST-07",
    "General",
    "hover",
    "An avatar hovered has a ring in s1 and ink-3",
    SPEC,
    true,
    async () => {
      const a = d
        .getByRole("radiogroup", { name: "Avatar" })
        .getByRole("radio", { checked: false })
        .first();
      await a.hover();
      await settle(page);
      return (await one(a, "box-shadow")).includes("139, 139, 145");
    },
  );
  await check(
    "ST-08",
    "General",
    "default",
    "The data folder is in mono 13px",
    G,
    [true, "13px"],
    async () => {
      const [ff, fs] = await css(d.locator(".font-mono").first(), "font-family", "font-size");
      return [ff.includes(mono), fs];
    },
  );
  await check(
    "CT-40",
    "Secondary button",
    "loading",
    "s2 fill, ink-off text, a spinner",
    SPEC,
    [c.s2, c.off, 1],
    async () => {
      const g = await hold(page, "**/api/home/show");
      const b = d.getByRole("button", { name: "Show in Finder" });
      await b.click();
      await page.mouse.move(2, 2);
      await settle(page);
      await shot(page, "secondary-busy");
      const v = [...(await css(b, "background-color", "color")), await b.locator("svg").count()];
      await page.unroute("**/api/home/show");
      g();
      return v;
    },
  );
  await go("Claude");
  await shot(page, "settings-claude");
  await check(
    "ST-09",
    "Claude",
    "ready",
    "A Ready pill in the done colour; Sign-in, Version, Path rows",
    "Settings: Claude",
    [c.done, ["Sign-in", "Version", "Path"]],
    async () => [
      await one(d.getByText("Ready", { exact: true }), "color"),
      await d.locator("section .w-37\\.5").allTextContents(),
    ],
  );
  await go("Connections");
  await page.waitForTimeout(1500);
  await shot(page, "settings-connections");
  await check(
    "ST-10",
    "Connections",
    "connected",
    "Slack: 'Borrowed from Claude' and Connected in the done colour, 12px",
    "Connection states",
    ["12px", c.done, c.ink2],
    async () => [
      ...(await css(d.getByText("Connected", { exact: true }), "font-size", "color")),
      await one(d.getByText("Borrowed from Claude", { exact: true }), "color"),
    ],
  );
  await check(
    "ST-11",
    "Connections",
    "no results",
    "No connection called “Jira” with Clear search",
    "Empty views",
    ['No connection called "Jira"', 1],
    async () => {
      await d.getByRole("textbox", { name: "Search connections" }).fill("Jira");
      return [
        (await d.getByText(/No connection called/).textContent())?.replace(/[“”]/g, '"'),
        await d.getByRole("button", { name: "Clear search" }).count(),
      ];
    },
  );
  await shot(page, "settings-connections-none");
  await d.getByRole("button", { name: "Clear search" }).click();
  await go("Reef agent");
  await shot(page, "settings-agent");
  await check(
    "ST-12",
    "Reef coding agent",
    "default",
    "Title 'Reef coding agent', 'Codes in a sandbox; another model checks the work.'",
    "Settings: Reef coding agent",
    ["Reef coding agent", 1],
    async () => [
      await d.locator("h2").first().textContent(),
      await d.getByText("Codes in a sandbox; another model checks the work.").count(),
    ],
  );
  await check(
    "ST-13",
    "Reef coding agent",
    "default",
    "Models and Repos are its only sections",
    "Settings: Reef coding agent",
    ["Models", "Repos"],
    async () => (await d.locator("h3").allTextContents()).map((t) => t.replace(/\d+$/, "")),
  );
  await check(
    "ST-14",
    "Reef coding agent",
    "error",
    "The same model for both is refused with a red 12px line",
    "Settings: Reef coding agent",
    ["12px", c.failed],
    async () => {
      const v = d.getByRole("radiogroup", { name: "Verifier model" });
      const j = await d
        .getByRole("radiogroup", { name: "Job model" })
        .getByRole("radio", { checked: true })
        .textContent();
      await v.getByRole("radio", { name: j ?? "" }).click();
      const a = d.getByRole("alert");
      await shot(page, "settings-agent-error");
      return css(a, "font-size", "color");
    },
  );
  await d.getByRole("button", { name: "More for payments-api" }).click();
  await shot(page, "settings-repo-menu");
  await check(
    "ST-15",
    "Repo menu",
    "open",
    "One item, Remove, with an icon, in the failed colour",
    "Settings: Reef coding agent",
    [["Remove"], 1, c.failed],
    async () => {
      const i = d.getByRole("menuitem");
      return [
        await i.allTextContents(),
        await i.first().locator("svg").count(),
        await one(i.first(), "color"),
      ];
    },
  );
  await check(
    "ST-16",
    "Repo menu",
    "click outside",
    "A click elsewhere closes the menu",
    SPEC,
    0,
    async () => {
      await d.getByRole("heading", { name: "Models" }).click();
      await settle(page);
      return d.getByRole("menuitem").count();
    },
  );
  await check(
    "ST-17",
    "Repo menu",
    "keyboard",
    "Escape closes the menu and leaves Settings open",
    SPEC,
    [0, 1],
    async () => {
      if ((await d.getByRole("menuitem").count()) === 0)
        await d.getByRole("button", { name: "More for payments-api" }).click();
      await page.keyboard.press("Escape");
      await settle(page);
      return [await page.getByRole("menuitem").count(), await d.count()];
    },
  );
  if ((await d.count()) === 0) {
    await page.getByRole("button", { name: "Settings" }).click();
    await d.waitFor();
  }
  await go("Shared memory");
  await shot(page, "settings-memory");
  await check(
    "ST-18",
    "Shared memory",
    "default",
    "me.md and people.md with Edit; Daily tidy 'Every night at 3:00'",
    "Settings: Shared memory",
    [2, 1],
    async () => [
      await d.getByRole("button", { name: /^Edit/ }).count(),
      await d.getByText(/Every night at 3:00/).count(),
    ],
  );
  await go("Usage");
  await d.getByRole("list", { name: "Cost per day" }).waitFor();
  await shot(page, "settings-usage");
  const U = "Settings: Usage";
  await check(
    "US-01",
    "Usage",
    "default",
    "Totals 24/500 with 12px labels",
    U,
    ["24px", "500", "12px", c.ink2],
    async () => [
      ...(await css(d.locator("dd").first(), "font-size", "font-weight")),
      ...(await css(d.locator("dt").first(), "font-size", "color")),
    ],
  );
  await check(
    "US-02",
    "Usage",
    "default",
    "The third total is called 'Coding jobs'",
    U,
    "Coding jobs",
    async () => d.locator("dt").nth(2).textContent(),
  );
  await check(
    "US-03",
    "Usage",
    "default",
    "Seven bars, today's in ink-1",
    U,
    [7, c.ink1],
    async () => {
      const l = d.getByRole("list", { name: "Cost per day" }).getByRole("listitem");
      return [await l.count(), await one(l.last().locator("span").nth(1), "background-color")];
    },
  );
  await check(
    "US-04",
    "Usage",
    "boundary",
    "The day bars add up to the 'Last 7 days' total",
    U,
    true,
    async () => {
      const days = await d
        .getByRole("list", { name: "Cost per day" })
        .getByRole("listitem")
        .evaluateAll((e) => e.map((x) => Number(x.getAttribute("aria-label")?.split("$")[1])));
      const total = Number(
        (await d.locator("dl > div").nth(1).locator("dd").first().textContent())?.replace("$", ""),
      );
      return Math.abs(days.reduce((a, b) => a + b, 0) - total) < 0.05;
    },
  );
  await check(
    "US-05",
    "Usage",
    "boundary",
    "No day bar is taller than its 160px chart",
    U,
    true,
    () =>
      d
        .getByRole("list", { name: "Cost per day" })
        .evaluate((l) =>
          [...l.children].every(
            (x) => x.getBoundingClientRect().top >= l.getBoundingClientRect().top - 1,
          ),
        ),
  );
});

test("loading, errors and reduced motion", async ({ page, app }) => {
  await app();
  const L = "Loading states",
    V = "Empty views";
  const id = await botId(page, "Catch-up");
  const cases: [string, string, string, string, string][] = [
    ["LD-01", "Bots", "**/api/bots/stream", `/bots/${id}`, "Loading bots"],
    ["LD-02", "Chat history", `**/api/bots/${id}/stream`, `/bots/${id}`, "Loading messages"],
    [
      "LD-03",
      "Artifacts",
      `**/api/bots/${id}/artifacts?*`,
      `/bots/${id}/profile?tab=Artifacts`,
      "Loading artifacts",
    ],
  ];
  for (const [rid, screen, glob, path, label] of cases) {
    const go = await hold(page, glob);
    await page.goto(origin + path);
    await check(
      rid,
      screen,
      "loading",
      "Its shape in s2 blocks, shown after 300 ms",
      L,
      [1, c.s2],
      async () => {
        const s = page.getByRole("status", { name: label, exact: true });
        await s.waitFor();
        await shot(page, `loading-${rid}`);
        return [await s.count(), await one(s.locator(".bg-s2"), "background-color")];
      },
    );
    if (rid === "LD-01")
      await check("LD-04", "Bots", "loading", "Search works while the list loads", L, true, () =>
        page.getByRole("textbox", { name: "Search bots" }).isEnabled(),
      );
    if (rid === "LD-02")
      await check(
        "LD-05",
        "Chat history",
        "loading",
        "You can already type while the history loads",
        L,
        "early",
        async () => {
          const b = page.getByRole("textbox", { name: /^Message/ });
          await b.fill("early");
          const v = await b.inputValue();
          await b.fill("");
          return v;
        },
      );
    await page.unroute(glob);
    go();
  }
  await page.goto(`${origin}/bots/${id}`);
  await page.getByRole("button", { name: "Settings" }).click();
  const d = page.getByRole("dialog", { name: "Settings" });
  await check(
    "LD-06",
    "Usage",
    "loading",
    "Labels show at once; numbers and bars wait",
    L,
    [3, 1],
    async () => {
      const go = await hold(page, "**/api/usage");
      await d.getByRole("button", { name: "Usage" }).click();
      await d.getByRole("status", { name: "Loading cost per day" }).waitFor();
      await shot(page, "loading-usage");
      const v = [
        await d.locator("dt").count(),
        await d.getByRole("status", { name: "Loading cost per day" }).count(),
      ];
      await page.unroute("**/api/usage");
      go();
      return v;
    },
  );
  await d.getByRole("button", { name: "General" }).click();
  await check(
    "ER-01",
    "Usage",
    "error",
    "'Couldn't load usage' 14/500, the reason, Try again",
    V,
    ["Couldn't load usage", "14px", "500", 1],
    async () => {
      await page.route("**/api/usage", (r) => r.fulfill({ status: 500, body: "" }));
      await d.getByRole("button", { name: "Usage" }).click();
      const a = d.getByRole("alert");
      await a.waitFor({ timeout: 20000 });
      await shot(page, "error-usage");
      const t = a.getByText("Couldn't load usage");
      const v = [
        await t.textContent(),
        ...(await css(t, "font-size", "font-weight")),
        await a.getByRole("button", { name: "Try again" }).count(),
      ];
      await page.unroute("**/api/usage");
      return v;
    },
  );
  await check(
    "ER-02",
    "Settings General",
    "error",
    "A page whose data can't load says so, with Try again",
    V,
    true,
    async () => {
      await page.route("**/api/coding", (r) => r.fulfill({ status: 500, body: "" }));
      await page.route("**/api/repos", (r) => r.fulfill({ status: 500, body: "" }));
      await d.getByRole("button", { name: "Reef agent" }).click();
      await page.waitForTimeout(9000);
      await shot(page, "error-agent");
      const v = (await d.getByRole("button", { name: "Try again" }).count()) > 0;
      await page.unroute("**/api/coding");
      await page.unroute("**/api/repos");
      return v;
    },
  );
  await check(
    "ER-03",
    "Shared memory",
    "error",
    "A page whose data can't load says so, with Try again",
    V,
    true,
    async () => {
      await page.route("**/api/shared-memory", (r) => r.fulfill({ status: 500, body: "" }));
      await d.getByRole("button", { name: "Shared memory" }).click();
      await page.waitForTimeout(9000);
      await shot(page, "error-shared-memory");
      const v = (await d.getByRole("button", { name: "Try again" }).count()) > 0;
      await page.unroute("**/api/shared-memory");
      return v;
    },
  );
  await page.keyboard.press("Escape");
  await check(
    "ER-04",
    "All jobs",
    "error",
    "'Couldn't load the jobs' with Try again",
    V,
    1,
    async () => {
      await page.route("**/jobs?before=*", (r) => r.fulfill({ status: 500, body: "" }));
      await page.getByRole("button", { name: "Show side panel" }).click();
      await page.getByRole("button", { name: /View all jobs/ }).click();
      await page.getByText("Couldn't load the jobs").waitFor({ timeout: 20000 });
      await shot(page, "error-jobs");
      await page.unroute("**/jobs?before=*");
      return page.getByRole("button", { name: "Try again" }).count();
    },
  );
  await page.emulateMedia({ reducedMotion: "reduce" });
  await page.reload();
  await page.getByRole("log").waitFor();
  await settle(page);
  await check(
    "MO-01",
    "Motion",
    "reduced motion",
    "Nothing on the page animates",
    "Motion",
    [],
    () =>
      page.evaluate(() =>
        document
          .getAnimations()
          .filter(
            (a) =>
              a.playState === "running" &&
              (a.effect as KeyframeEffect).getTiming().iterations === Number.POSITIVE_INFINITY,
          )
          .map((a) => (a as CSSAnimation).animationName),
      ),
  );
  await page.emulateMedia({ reducedMotion: "no-preference" });
  await check(
    "MO-02",
    "Motion",
    "hover",
    "State changes take 120ms ease",
    "Motion",
    ["0.12s", "ease"],
    async () => {
      const [dur, fn] = await css(
        page.getByRole("button", { name: "New bot" }),
        "transition-duration",
        "transition-timing-function",
      );
      return [dur.split(",")[0], fn.split(",")[0]];
    },
  );
  await check(
    "MO-03",
    "Motion",
    "press",
    "The composer's Stop and Send scale to .97 in 90ms",
    "Motion",
    true,
    async () =>
      (await one(page.locator('form button[aria-label="Send"]'), "transition-duration")).includes(
        "0.09s",
      ),
  );
});

test("rules on every screen", async ({ page, app }) => {
  await app();
  const id = await botId(page, "Catch-up");
  const places: [string, () => Promise<void>][] = [
    [
      "chat and side panel",
      async () => {
        await page.goto(`${origin}/bots/${id}`);
        await page.getByRole("button", { name: "Show side panel" }).click();
        await page.getByRole("complementary").waitFor();
      },
    ],
    [
      "setup question",
      async () => {
        await page.goto(`${origin}/bots/${await botId(page, "Planner")}`);
        await page.getByRole("region", { name: /Question/ }).waitFor();
      },
    ],
    [
      "job badges",
      async () => {
        await page.goto(`${origin}/bots/${await botId(page, "Coder")}`);
        await page
          .getByRole("button", { name: /Open job/ })
          .first()
          .waitFor();
      },
    ],
    [
      "profile",
      async () => {
        await page.goto(`${origin}/bots/${id}/profile`);
        await page.getByRole("tab").first().waitFor();
      },
    ],
    [
      "profile skills",
      async () => {
        await page.goto(`${origin}/bots/${id}/profile?tab=Skills`);
        await page.getByText("status-update").waitFor();
      },
    ],
    [
      "profile connections",
      async () => {
        await page.goto(`${origin}/bots/${id}/profile?tab=Connections`);
        await page.waitForTimeout(800);
      },
    ],
    [
      "profile artifacts",
      async () => {
        await page.goto(`${origin}/bots/${id}/profile?tab=Artifacts`);
        await page.getByText("offers.xlsx").waitFor();
      },
    ],
    [
      "artifact page",
      async () => {
        await page.goto(`${origin}/bots/${id}/artifacts/job-hunt.md`);
        await page.getByRole("heading", { name: "job-hunt.md" }).waitFor();
      },
    ],
    ...["General", "Claude", "Connections", "Reef agent", "Shared memory", "Usage"].map(
      (n): [string, () => Promise<void>] => [
        `settings ${n}`,
        async () => {
          await page.goto(`${origin}/bots/${id}`);
          await page.getByRole("button", { name: "Settings" }).click();
          await page.getByRole("dialog").getByRole("button", { name: n, exact: true }).click();
          await page.waitForTimeout(700);
        },
      ],
    ),
    [
      "routine dialog",
      async () => {
        await page.goto(`${origin}/bots/${id}`);
        await page.getByRole("button", { name: "Show side panel" }).click();
        await page.getByRole("button", { name: /Weekly review/ }).click();
        await page.waitForTimeout(400);
      },
    ],
    [
      "skill dialog",
      async () => {
        await page.goto(`${origin}/bots/${id}/profile?tab=Skills`);
        await page.getByRole("button", { name: /status-update/ }).click();
        await page.waitForTimeout(400);
      },
    ],
    [
      "new bot dialog",
      async () => {
        await page.goto(`${origin}/bots/${id}`);
        await page.getByRole("button", { name: "New bot" }).click();
        await page.waitForTimeout(400);
      },
    ],
  ];
  let i = 0;
  for (const [place, go] of places) {
    await go();
    i++;
    const n = String(i).padStart(2, "0");
    const scan = () =>
      page.evaluate(() => {
        const root = document.querySelector("dialog[open]") ?? document.body;
        const seen = [...root.querySelectorAll<HTMLElement>("*")].filter(
          (e) =>
            !e.closest("svg svg") &&
            e.getBoundingClientRect().width > 0 &&
            !e.closest(".sr-only") &&
            !e.classList.contains("sr-only"),
        );
        const uniq = (a: string[]) => [...new Set(a)].sort();
        const words = (e: Element) =>
          [...e.childNodes].some((x) => x.nodeType === 3 && (x.textContent ?? "").trim() !== "");
        const name = (e: Element) =>
          (e.closest("[aria-label]")?.getAttribute("aria-label") ?? "").slice(0, 30);
        return {
          type: uniq(
            seen
              .filter(words)
              .map((e) => getComputedStyle(e).fontSize)
              .filter((f) => !["11px", "12px", "13px", "14px", "16px", "20px", "24px"].includes(f)),
          ),
          corners: uniq(
            seen
              .filter((e) => e.tagName !== "svg")
              .map((e) => getComputedStyle(e).borderTopLeftRadius)
              .filter(
                (r) =>
                  !["0px", "2px", "4px", "6px", "8px", "12px", "16px"].includes(r) &&
                  Number.parseFloat(r) < 100 &&
                  !r.includes("%"),
              ),
          ),
          icons: uniq(
            seen
              .filter(
                (e) =>
                  e.tagName === "svg" &&
                  e.getAttribute("stroke") === "currentColor" &&
                  !e.closest("[data-avatar]"),
              )
              .filter(
                (e) =>
                  !["10", "11", "12", "13", "14", "16", "20"].includes(
                    e.getAttribute("width") ?? "",
                  ),
              )
              .map(
                (e) =>
                  `${e.getAttribute("width")}px in ${name(e) || e.parentElement?.textContent?.trim().slice(0, 24) || "?"}`,
              ),
          ),
          faint: uniq(
            seen
              .filter(words)
              .filter((e) => !(e as HTMLButtonElement).disabled)
              .map((e) => getComputedStyle(e).color)
              .filter((c) => ["rgb(229, 72, 77)", "rgb(107, 107, 112)"].includes(c)),
          ),
        };
      });
    const r = await scan();
    await check(
      `RU-${n}a`,
      place,
      "default",
      "Type is 11, 12, 13, 14, 16, 20 or 24px",
      SPEC,
      [],
      async () => r.type,
    );
    await check(
      `RU-${n}b`,
      place,
      "default",
      "Corners are 6, 8, 12 or 16 (4 on links; full on pills)",
      SPEC,
      [],
      async () => r.corners,
    );
    await check(
      `RU-${n}c`,
      place,
      "default",
      "Icons have a size the design draws (16; 14 in buttons; 10 to 13 and 20 on some boards), never 15, 17, 18 or 24",
      SPEC,
      [],
      async () => r.icons,
    );
    await check(
      `RU-${n}d`,
      place,
      "default",
      "Live text is never the off colour, nor a red outside the tokens",
      SPEC,
      [],
      async () => r.faint,
    );
  }
});

test("connection states", async ({ page, app }) => {
  await app();
  const C = "Connection states";
  const states: [string, string, string][] = [
    ["connected", "Connected", c.done],
    ["needs-auth", "Sign in again in Claude Code (/mcp)", c.needsYou],
    ["missing", "Not set up in Claude Code", c.ink2],
    ["failed", "Couldn't reach Slack", c.failed],
  ];
  let i = 0;
  for (const [status, words, col] of states) {
    await page.route("**/api/connections", (r) =>
      r.fulfill({
        contentType: "application/json",
        body: JSON.stringify([
          { name: "slack", status },
          { name: "github", status: "missing" },
        ]),
      }),
    );
    await page.goto(origin);
    await page.getByRole("button", { name: "Settings" }).click();
    const d = page.getByRole("dialog");
    await d.getByRole("button", { name: "Connections" }).click();
    await check(
      `CN-0${++i}`,
      "Settings: Connections",
      status,
      `Slack says '${words}' in its colour, 12px, with a check-again button`,
      C,
      ["12px", col, 1],
      async () => {
        const t = d.getByRole("region", { name: "Slack" }).getByText(words, { exact: true });
        return [
          ...(await css(t, "font-size", "color")),
          await d.getByRole("button", { name: "Check Slack again" }).count(),
        ];
      },
    );
    await shot(page, `connection-${status}`);
    if (status === "needs-auth") {
      await page.goto(`${origin}/bots/${await botId(page, "Catch-up")}/profile?tab=Connections`);
      await check(
        "CN-05",
        "Profile connections",
        "signed out",
        "'Sign in again' in amber and the switch is off limits",
        C,
        [c.needsYou, true],
        async () => {
          const k = page.getByRole("region", { name: "Slack" });
          return [
            await one(k.getByRole("button", { name: "Sign in again" }), "color"),
            await k.getByRole("switch").isDisabled(),
          ];
        },
      );
      await shot(page, "profile-connection-needs-auth");
    }
    await page.unroute("**/api/connections");
  }
  await check(
    "CN-06",
    "Settings: Connections",
    "checking",
    "'Checking…' in ink-2 with no button",
    C,
    [c.ink2, 0],
    async () => {
      const go = await hold(page, "**/api/connections");
      await page.goto(origin);
      await page.getByRole("button", { name: "Settings" }).click();
      await page.getByRole("dialog").getByRole("button", { name: "Connections" }).click();
      const t = page.getByRole("dialog").getByText("Checking…");
      const v = [
        await one(t, "color"),
        await page.getByRole("button", { name: "Check Slack again" }).count(),
      ];
      await page.unroute("**/api/connections");
      go();
      return v;
    },
  );
});
