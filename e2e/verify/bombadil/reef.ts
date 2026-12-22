// biome-ignore-all lint/performance/noBarrelFile: Bombadil checks the rules a spec exports, its defaults included
// Bombadil specification of the Reef Bot web app, against the server verify_serve_test.go starts.
// Contracts: the design's True black page (its "Tokens and states" board), docs and the modules'
// behaviours.md. Each property names the contract it checks.
import { always, eventually, next, now } from "@antithesishq/bombadil";
import { isAction } from "@antithesishq/bombadil/actions";
import { type ActionTemplate, actions, extract, weighted } from "@antithesishq/bombadil/browser";
import {
  back,
  clicks,
  forward,
  hovers,
  inputs,
  lastAction,
  reload,
  scroll,
} from "@antithesishq/bombadil/browser/defaults/actions";

import { steady } from "./steady.ts";

export {
  noConsoleErrors,
  noHttpErrorCodes,
  noUncaughtExceptions,
  noUnhandledPromiseRejections,
} from "@antithesishq/bombadil/browser/defaults/properties";

// ---- State extractors: they only read the page.

const ui = extract((state) => {
  const d = state.document;
  const w = state.window;
  const seen = (e: Element) => {
    const r = e.getBoundingClientRect();
    return r.width > 0 && r.height > 0;
  };
  const text = (e: Element | null | undefined) => (e?.textContent ?? "").trim();
  const nav = d.querySelector('nav[aria-label="Bots"]');
  const log = d.querySelector('[role="log"]');
  const box = d.querySelector<HTMLTextAreaElement>('textarea[aria-label^="Message "]');
  const send = d.querySelector<HTMLButtonElement>('form button[aria-label="Send"]');
  const dialogs = [...d.querySelectorAll<HTMLDialogElement>("dialog[open]")];
  const m = w.location.pathname.match(/^\/bots\/(\d+)(\/profile|\/artifacts\/.+)?$/);
  return {
    path: w.location.pathname,
    route: m ? (m[2] ? (m[2].startsWith("/profile") ? "profile" : "artifact") : "chat") : "other",
    rootEmpty: (d.getElementById("root")?.childElementCount ?? 0) === 0,
    rows: nav
      ? [...nav.querySelectorAll('a[href^="/bots/"]')].map((a) => a.getAttribute("href") ?? "")
      : [],
    names: nav
      ? [...nav.querySelectorAll('a[href^="/bots/"]')].map((a) =>
          text(a.querySelector(".truncate")),
        )
      : [],
    current: nav
      ? [...nav.querySelectorAll('a[aria-current="page"]')].map((a) => a.getAttribute("href") ?? "")
      : [],
    loadingBots: !!d.querySelector('[aria-label="Loading bots"]'),
    search: d.querySelector<HTMLInputElement>('input[aria-label="Search bots"]')?.value ?? "",
    noBotCalled: /No bot called/.test(text(nav)),
    island: text(d.querySelector("header a[aria-label^=Open]")),
    composer: box ? box.value : null,
    composerName:
      box
        ?.getAttribute("aria-label")
        ?.replace(/^Message /, "")
        .replace(/, run in progress$/, "") ?? null,
    sendOff: send ? send.disabled : null,
    running: !!d.querySelector('form button[aria-label="Stop"]'),
    dialogs: dialogs.map((x) => x.getAttribute("aria-label") ?? ""),
    dialogFits: dialogs.every((x) => {
      const r = x.getBoundingClientRect();
      return (
        r.left >= -1 && r.top >= -1 && r.right <= w.innerWidth + 1 && r.bottom <= w.innerHeight + 1
      );
    }),
    menus: [...d.querySelectorAll('[role="menu"]')].filter(seen).length,
    menuNames: [...d.querySelectorAll('[aria-haspopup="menu"][aria-expanded="true"]')].map(
      (x) => x.getAttribute("aria-label") ?? "",
    ),
    menuOnScreen: [...d.querySelectorAll('[role="menu"]')].filter(seen).every((x) => {
      const r = x.getBoundingClientRect();
      return (
        r.left >= -1 && r.right <= w.innerWidth + 1 && r.top >= -1 && r.bottom <= w.innerHeight + 1
      );
    }),
    panel: d.querySelectorAll('aside[aria-label$="\'s work"]').length,
    panelName:
      d
        .querySelector('aside[aria-label$="\'s work"]')
        ?.getAttribute("aria-label")
        ?.replace(/'s work$/, "") ?? null,
    toggle: d.querySelector('button[aria-label="Hide side panel"]')
      ? "open"
      : d.querySelector('button[aria-label="Show side panel"]')
        ? "closed"
        : null,
    sideways: d.documentElement.scrollWidth - w.innerWidth,
    logSideways: log ? log.scrollWidth - log.clientWidth : 0,
    owner: log ? log.querySelectorAll('[data-from="owner"]').length : 0,
    loadingLog: !!d.querySelector('[aria-label="Loading messages"]'),
    busyButtons: [...d.querySelectorAll('button[aria-busy="true"]')].map((b) => text(b)),
    busyEnabled: [...d.querySelectorAll<HTMLButtonElement>('button[aria-busy="true"]')].filter(
      (b) => !b.disabled,
    ).length,
    crash: /Something went wrong in Reef/.test(text(d.querySelector("p[role=alert].font-medium"))),
    nonsense: (text(d.body).match(/\bundefined\b|\bNaN\b|\[object Object\]|Invalid Date/) ?? [
      "",
    ])[0],
  };
});

// A radio group shows one choice; a tab list one tab.
const groups = extract((state) =>
  [...state.document.querySelectorAll('[role="radiogroup"]')].map((g) => ({
    name: g.getAttribute("aria-label") ?? "",
    on: g.querySelectorAll('[aria-checked="true"]').length,
    tab: g.querySelectorAll('[tabindex="0"]').length,
  })),
);
const tabs = extract((state) =>
  [...state.document.querySelectorAll('[role="tablist"]')].map(
    (g) => g.querySelectorAll('[aria-selected="true"]').length,
  ),
);

// The routine dialog: its picked time and its "Runs …" line.
const routine = extract((state) => {
  const d = [...state.document.querySelectorAll("dialog[open]")].find((x) =>
    /routine$/.test(x.getAttribute("aria-label") ?? ""),
  );
  if (!d) return null;
  const on = (g: string) =>
    d.querySelector(`[role="radiogroup"][aria-label="${g}"] [aria-checked="true"]`)?.textContent ??
    null;
  return {
    at: d.querySelector("output")?.textContent ?? null,
    repeat: on("Repeat"),
    minute: on("Minute"),
    every: on("Every"),
    line:
      [...d.querySelectorAll("span")]
        .map((s) => s.textContent ?? "")
        .find((t) => /^Runs /.test(t)) ?? "",
  };
});

const cards = extract((state) =>
  [...state.document.querySelectorAll("article[data-card]")].map((a) => ({
    state: a.getAttribute("data-state") ?? "",
    asks: /Needs your OK/.test(a.textContent ?? ""),
    buttons: a.querySelectorAll("button").length,
  })),
);

// Text too faint or a surface that is no token: colours of what is on screen, against the board.
const palette = extract((state) => {
  const ok = new Set([
    "rgba(0, 0, 0, 0)",
    "rgb(0, 0, 0)",
    "rgb(13, 13, 13)",
    "rgb(22, 22, 22)",
    "rgb(33, 33, 33)",
    "rgb(44, 44, 44)",
    "rgb(54, 54, 54)",
    "rgb(237, 237, 237)",
    "rgb(255, 255, 255)",
  ]);
  const bad: string[] = [];
  for (const e of state.document.querySelectorAll<HTMLElement>(
    "nav, aside, dialog, article, input, textarea, main, section, header",
  )) {
    const s = state.window.getComputedStyle(e);
    if (
      e.getAnimations().length === 0 &&
      !ok.has(s.backgroundColor) &&
      !/^(rgba|color|oklab)/.test(s.backgroundColor)
    )
      bad.push(`${e.tagName} ${s.backgroundColor}`);
  }
  return bad;
});
// A keyboard focus must show: the ring or the field's edge.
const focus = extract((state) => {
  const e = state.document.activeElement as HTMLElement | null;
  if (
    !e ||
    e === state.document.body ||
    !e.matches("button, a, [role=radio], [role=tab], select") ||
    !e.matches(":focus-visible")
  )
    return null;
  const s = state.window.getComputedStyle(e);
  const after = state.window.getComputedStyle(e, "::after");
  return {
    what: (e.getAttribute("aria-label") ?? e.textContent ?? "").slice(0, 40),
    ring:
      (s.outlineStyle !== "none" && Number.parseFloat(s.outlineWidth) >= 2) ||
      (after.outlineStyle !== "none" && Number.parseFloat(after.outlineWidth) >= 2),
  };
});

// ---- Invariants.

// The window is never blank (ErrorBoundary, look.5).
export const neverBlank = always(
  now(() => ui.current.rootEmpty).implies(
    eventually(() => !ui.current.rootEmpty).within(3, "seconds"),
  ),
);
// No view crashes to the error page.
export const neverCrashes = always(() => !ui.current.crash);
// No raw value of the code reaches the owner.
export const noNonsenseText = always(() => ui.current.nonsense === "");
// The window has no sideways scroll, and neither has the chat.
export const noSidewaysScroll = always(
  () => ui.current.sideways <= 0 && ui.current.logSideways <= 0,
);
// profile.1 and the sidebar: the row of the open bot, and only it, is selected. The address changes
// a frame before React draws the page, so the row has a second to follow (the first run of this
// rule had no deadline and fired in that frame: a fault of the rule, not of the app).
const selectedRight = () => {
  const s = ui.current;
  if (s.route === "other" || s.rows.length === 0 || s.search !== "") return true;
  return s.current.length === 1 && s.current[0] === s.path.match(/^\/bots\/\d+/)?.[0];
};
export const oneSelectedRow = always(
  now(() => !selectedRight()).implies(eventually(selectedRight).within(1, "seconds")),
);
// bots.*: a bot is listed once.
export const botsListedOnce = always(
  () => new Set(ui.current.rows).size === ui.current.rows.length,
);
// The New bot board: "That name is taken. Pick another."
export const botNamesUnique = always(
  () => new Set(ui.current.names).size === ui.current.names.length,
);
// The search says so when nothing matches, and only then.
export const searchSaysNothingFound = always(
  () =>
    ui.current.loadingBots ||
    ui.current.rows.length > 0 ||
    ui.current.path === "/" ||
    ui.current.search === "" ||
    ui.current.noBotCalled,
);
// The composer belongs to the bot in the header: words typed for one bot never sit under another.
export const composerMatchesHeader = always(
  () =>
    ui.current.composerName === null ||
    ui.current.island === "" ||
    ui.current.composerName.trim() === ui.current.island,
);
// Send is on exactly when there are words, but for the moment a send is on its way.
export const sendFollowsText = always(() => {
  const s = ui.current;
  if (s.composer === null || s.sendOff === null) return true;
  return s.composer.trim() === "" ? s.sendOff : true;
});
export const sendComesBack = always(
  now(() => (ui.current.composer ?? "").trim() !== "" && ui.current.sendOff === true).implies(
    eventually(
      () => (ui.current.composer ?? "").trim() === "" || ui.current.sendOff === false,
    ).within(8, "seconds"),
  ),
);
// One dialog at a time but for a dialog a dialog opens; each fits the window.
export const dialogsFit = always(() => ui.current.dialogFits && ui.current.dialogs.length <= 2);
// The same dialog never opens twice.
export const noDialogTwice = always(
  () => new Set(ui.current.dialogs).size === ui.current.dialogs.length,
);
// One menu open at a time, wholly on screen.
export const oneMenu = always(() => ui.current.menus <= 1);
export const menuOnScreen = always(() => ui.current.menuOnScreen);
// panel.1: the button's name says what the panel is; the panel is the open bot's.
export const panelMatchesButton = always(
  () => ui.current.toggle === null || (ui.current.toggle === "open") === (ui.current.panel === 1),
);
export const panelIsThisBots = always(
  () =>
    ui.current.panelName === null ||
    ui.current.island === "" ||
    ui.current.panelName.trim() === ui.current.island,
);
// A control with one choice shows exactly one, and one tab stop.
export const oneChoice = always(
  () =>
    groups.current.every((g) => g.on === 1 && g.tab === 1) && tabs.current.every((n) => n === 1),
);
// timers.40: the "Runs …" line says what Save will set: the picked time and repeat.
export const routineLineMatches = always(() => {
  const r = routine.current;
  if (!r) return true;
  if (r.repeat === "Every") {
    const m = r.every ?? "";
    const words = m.endsWith("h") ? `${m.slice(0, -1)} h` : `${m.slice(0, -1)} min`;
    return r.line.startsWith(`Runs every ${words}`);
  }
  return (
    r.at !== null && r.line.includes(`at ${r.at}`) && (r.minute === null || r.at.endsWith(r.minute))
  );
});
// cards.*: a card that asks has buttons to answer with.
export const cardsCanBeAnswered = always(() =>
  cards.current.every((c) => c.state !== "pending" || c.buttons > 0),
);
// A busy button is off, and ends.
export const busyIsOff = always(() => ui.current.busyEnabled === 0);
export const busyEnds = always(
  now(() => ui.current.busyButtons.length > 0).implies(
    eventually(() => ui.current.busyButtons.length === 0).within(20, "seconds"),
  ),
);
// look.5: what loads, arrives.
export const loadingEnds = always(
  now(() => ui.current.loadingLog || ui.current.loadingBots).implies(
    eventually(() => !ui.current.loadingLog && !ui.current.loadingBots).within(8, "seconds"),
  ),
);
// A run ends: the scripted model always answers.
export const runsEnd = always(
  now(() => ui.current.running).implies(
    eventually(() => !ui.current.running).within(45, "seconds"),
  ),
);
// Messages never vanish: in one chat, with no reload, the owner's count never falls. The chat is told
// apart by the row and header on screen, not by the address, which changes a frame earlier.
export const messagesStay = always(
  now(() => {
    const { owner, route, island, current } = ui.current;
    return next(
      () =>
        route !== "chat" ||
        ui.current.route !== "chat" ||
        ui.current.island !== island ||
        ui.current.current[0] !== current[0] ||
        lastAction.current === "Reload" ||
        ui.current.loadingLog ||
        ui.current.owner >= owner,
    );
  }),
);
// Escape closes the top dialog or menu.
const escaped = () => {
  const a = lastAction.current;
  return a !== null && typeof a === "object" && "PressKey" in a && a.PressKey.code === 27;
};
export const escapeCloses = always(
  now(() => {
    const before = ui.current.dialogs.length + ui.current.menus;
    return next(
      () =>
        !escaped() ||
        before === 0 ||
        ui.current.dialogs.length + ui.current.menus < before ||
        ui.current.dialogs.length + ui.current.menus === 0,
    );
  }),
);
// Escape closes one layer: a menu inside a dialog goes first, and the dialog stays.
export const escapeClosesOneLayer = always(
  now(() => {
    const { menus, dialogs } = ui.current;
    return next(
      () =>
        !escaped() ||
        menus === 0 ||
        dialogs.length === 0 ||
        ui.current.dialogs.length === dialogs.length,
    );
  }),
);
// A menu closes when the owner clicks anywhere that is not in it.
const clickedMenu = () => {
  const a = lastAction.current;
  return (
    a !== null &&
    typeof a === "object" &&
    "Click" in a &&
    (a.Click.fingerprint.role ?? "").startsWith("menuitem")
  );
};
const clicked = () => {
  const a = lastAction.current;
  return a !== null && typeof a === "object" && "Click" in a;
};
export const menuClosesOutside = always(
  now(() => {
    const open = ui.current.menuNames;
    return next(
      () =>
        !clicked() ||
        clickedMenu() ||
        open.length === 0 ||
        eventually(
          () => ui.current.menuNames.join() !== open.join() || ui.current.menus === 0,
        ).within(200, "milliseconds"),
    );
  }),
);
// "Tokens and states": surfaces come from the ladder, and a keyboard focus always shows.
export const surfacesAreTokens = always(() => palette.current.length === 0);
export const focusShows = always(
  now(() => focus.current !== null && !focus.current.ring).implies(
    eventually(() => focus.current === null || focus.current.ring).within(1, "seconds"),
  ),
);

// ---- Actions. Everything stays on the disposable server; links that leave it are left out.

const outside = extract((state) =>
  [...state.document.querySelectorAll("a[target=_blank]")].map((a) => a.getAttribute("href") ?? ""),
);
const safeClicks = clicks
  .filter(
    (a) =>
      !(
        isAction(a, "Click") &&
        a.Click.fingerprint.href !== null &&
        outside.current.includes(a.Click.fingerprint.href)
      ),
  )
  .map(steady);

const field = extract((state) => {
  const e = state.document.activeElement;
  if (!(e instanceof HTMLInputElement || e instanceof HTMLTextAreaElement)) return null;
  return {
    kind: e instanceof HTMLTextAreaElement ? "area" : e.type,
    label: e.getAttribute("aria-label") ?? e.placeholder ?? "",
    empty: e.value === "",
  };
});
// What an owner types, and its edges: names and words, blanks, long words with no space, markdown,
// HTML, right-to-left, emoji; for money, zero, negative, tiny and huge.
const typing = actions(() => {
  const f = field.current;
  if (!f) return [];
  const t = (r: string): ActionTemplate => ({ TypeText: { text: { Regexp: r } } });
  if (f.kind === "number")
    return [
      t("[0-9]{1,3}"),
      t("0"),
      t("-[1-9]"),
      t("0\\.0[0-9]{1,4}"),
      t("[1-9][0-9]{12,20}"),
      t("1e[0-9]{1,3}"),
    ];
  if (/Search/.test(f.label)) return [t("[a-z]{1,3}"), t("[ ]{1,3}"), t("[.*+?(\\[]{1,3}")];
  return weighted([
    [6, t("[A-Z][a-z]{2,9}( [a-z]{2,9}){0,6}")],
    [2, t("[ ]{1,4}")],
    [2, t("[a-zA-Z0-9]{120,300}")],
    [2, t("(\\*\\*|`|~~~|- |1\\. |# |> )[a-z]{1,8}")],
    [1, t("<(b|img src=x|script)>[a-z]{0,5}")],
    [1, t("[\\u{5D0}-\\u{5EA}]{3,12}")],
    [1, t("[\\u{1F600}-\\u{1F64F}]{1,6}")],
  ]).generate();
});
const key = (code: number, more: { shift?: boolean; meta?: boolean } = {}): ActionTemplate => ({
  PressKey: { code, ...more },
});
// Tab and Shift+Tab, Enter, Space, Escape, the arrows, and the setup question's digits.
const keyboard = actions(() => [
  key(9),
  key(9),
  key(9, { shift: true }),
  key(13),
  key(32),
  key(27),
  key(27),
  key(37),
  key(38),
  key(39),
  key(40),
  key(49),
  key(50),
  // Only in a field: on a link, Shift+Enter opens a window Bombadil cannot follow.
  ...(field.current ? [key(13, { shift: true })] : []),
]);
const sizes = actions(() => [
  { SetViewport: { width: 1280, height: 860 } },
  { SetViewport: { width: 1440, height: 900 } },
  { SetViewport: { width: [900, 1100], height: [600, 760] } },
]);

export const explore = weighted([
  [60, safeClicks],
  [22, typing],
  [6, inputs],
  [18, keyboard],
  [6, hovers],
  [8, scroll],
  [3, back],
  [2, forward],
  [2, reload],
  [1, sizes],
]);
