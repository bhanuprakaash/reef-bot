// biome-ignore-all lint/performance/noBarrelFile: Bombadil checks the rules and actions a spec exports
// Rules for kinds of fault, not for one screen: a click that shows nothing, a Back that takes two
// steps, neighbours of unequal height, content that doesn't fit, scrollbars that are light or belong to
// the window, things that move under the pointer. The owner found one of most kinds by eye on
// 2026-12-22, when no rule covered them.
import { always, eventually, next, now } from "@antithesishq/bombadil";
import { isAction } from "@antithesishq/bombadil/actions";
import { type ActionTemplate, actions, extract, weighted } from "@antithesishq/bombadil/browser";
import { clicks, lastAction } from "@antithesishq/bombadil/browser/defaults/actions";
import { explore } from "./reef.ts";
import { steady } from "./steady.ts";

export {
  noConsoleErrors,
  noHttpErrorCodes,
  noUncaughtExceptions,
  noUnhandledPromiseRejections,
} from "@antithesishq/bombadil/browser/defaults/properties";

// What the owner can see and reach: the top dialog when one is open (what changes behind it is no
// answer to a click in it), else the page.
const view = extract((state) => {
  const d = state.document;
  const w = state.window;
  const open = [...d.querySelectorAll<HTMLElement>("dialog[open]")];
  const top = open.at(-1) ?? d.body;
  const marks = [
    ...top.querySelectorAll<HTMLElement>("button, a, input, textarea, select, [role]"),
  ].map((e) =>
    [
      "aria-expanded",
      "aria-checked",
      "aria-selected",
      "aria-pressed",
      "aria-busy",
      "aria-current",
      "disabled",
      "aria-label",
    ]
      .map((a) => e.getAttribute(a) ?? "")
      .concat((e as HTMLInputElement).value ?? "")
      .join(),
  );
  const scrolled = [...top.querySelectorAll("*")]
    .filter((e) => e.scrollTop > 0)
    .map((e) => Math.round(e.scrollTop));
  const all = [w.location.href, open.length, top.textContent, ...marks, ...scrolled].join("\n");
  let hash = 0;
  for (let i = 0; i < all.length; i++) hash = (hash * 31 + all.charCodeAt(i)) | 0;
  const active = d.activeElement;
  return {
    hash,
    path: w.location.pathname,
    place: w.location.pathname + w.location.search,
    dialogs: open.length,
    menus: d.querySelectorAll('[role="menu"]').length,
    inField: !!active?.matches("input, textarea, select"),
    // The browser's own "Fill out this field" bubble is an answer, and no part of the page.
    refused: !!active?.matches("input:invalid, textarea:invalid"),
    chosen: [
      ...d.querySelectorAll('[aria-checked="true"][role="radio"], [aria-selected="true"]'),
    ].map((e) => (e.getAttribute("aria-label") ?? e.textContent ?? "").trim()),
  };
});

const clicked = () => {
  const a = lastAction.current;
  return a !== null && typeof a === "object" && "Click" in a ? a.Click.fingerprint : null;
};
const called = (f: { accessibleName: string | null; textContent: string | null }) =>
  (f.accessibleName ?? f.textContent ?? "").trim();

// Every click on a control that is on shows something within a second. Choosing what is chosen already,
// or the page that is open, may show nothing.
export const clickIsAnswered = always(
  now(() => {
    const { hash, place, chosen } = view.current;
    return next(() => {
      const f = clicked();
      if (!f || !/^(button|a)$/i.test(f.tag)) return true;
      if (chosen.includes(called(f)) || (f.href !== null && place.endsWith(f.href))) return true;
      return eventually(() => view.current.hash !== hash || view.current.refused).within(
        1,
        "seconds",
      );
    });
  }),
);

// Back, Close and Escape return to the place the page was opened from, in one step.
// A profile has Back and a file has Close. Any other Close is one of the chat under it, clicked in the
// frame before the page is drawn.
const returns = (path: string) => (/\/profile$/.test(path) ? /^Back/ : /^(Back|Close)/);
const pressedEscape = () => {
  const a = lastAction.current;
  return a !== null && typeof a === "object" && "PressKey" in a && a.PressKey.code === 27;
};
export const backIsOneStep = always(
  now(() => {
    const from = view.current;
    return next(() => {
      const opener = clicked();
      const at = view.current;
      if (!opener || /^(Back|Close)/.test(called(opener))) return true;
      if (at.path === from.path || !/\/(profile$|artifacts\/)/.test(at.path)) return true;
      return next(() => {
        const f = clicked();
        const back = f
          ? returns(at.path).test(called(f))
          : pressedEscape() && !at.inField && at.menus === 0;
        return !back || eventually(() => view.current.place === from.place).within(1, "seconds");
      });
    });
  }),
);

const layout = extract((state) => {
  const d = state.document;
  const w = state.window;
  const root = d.documentElement;
  const open = [...d.querySelectorAll<HTMLElement>("dialog[open]")];
  const top = open.at(-1) ?? d.body;
  const name = (e: Element) =>
    (e.getAttribute("aria-label") || e.textContent || e.tagName)
      .trim()
      .replace(/\s+/g, " ")
      .slice(0, 40);
  const uneven: string[] = [];
  const cut: string[] = [];
  const light: string[] = [];
  for (const p of top.querySelectorAll<HTMLElement>("*")) {
    if (p.closest("svg")) continue;
    const s = w.getComputedStyle(p);
    // Cards side by side: siblings of one kind that start on one line, each with its own frame.
    const cards = [...p.children].filter((c) => {
      const r = c.getBoundingClientRect();
      return (
        r.width > 100 &&
        r.height > 50 &&
        Number.parseFloat(w.getComputedStyle(c).borderTopWidth) > 0
      );
    });
    for (const a of cards)
      for (const b of cards) {
        const x = a.getBoundingClientRect();
        const y = b.getBoundingClientRect();
        if (
          a.tagName === b.tagName &&
          x.right <= y.left &&
          Math.abs(x.top - y.top) < 2 &&
          Math.abs(x.height - y.height) > 1
        )
          uneven.push(`${name(a)} ${Math.round(x.height)} / ${name(b)} ${Math.round(y.height)}`);
      }
    // Words cut with no "…" and no way to scroll to them.
    const words = [...p.childNodes].some((n) => n.nodeType === 3 && n.textContent?.trim());
    const r = p.getBoundingClientRect();
    if (words && r.width > 2 && r.height > 2 && s.visibility !== "hidden") {
      if (
        p.scrollWidth > p.clientWidth + 1 &&
        s.overflowX === "hidden" &&
        s.textOverflow !== "ellipsis" &&
        !p.matches("input, textarea")
      )
        cut.push(name(p));
      let a: HTMLElement | null = p.parentElement;
      while (a && a !== top && w.getComputedStyle(a).overflowX === "visible") a = a.parentElement;
      const box = (a ?? top).getBoundingClientRect();
      const scrolls = a
        ? /auto|scroll/.test(w.getComputedStyle(a).overflowX) && a.scrollWidth > a.clientWidth
        : false;
      if (!scrolls && (r.right > box.right + 1.5 || r.left < box.left - 1.5))
        cut.push(`${name(p)} (past its box)`);
    }
    if (
      /auto|scroll/.test(s.overflowY) &&
      p.scrollHeight > p.clientHeight &&
      !s.colorScheme.includes("dark")
    )
      light.push(p.getAttribute("role") ?? p.tagName);
  }
  const still = top.getAnimations().length === 0;
  const box = top.getBoundingClientRect();
  const composer = d.querySelector('form:has(textarea[aria-label^="Message "])');
  const mine = [...d.querySelectorAll('[role="log"] [data-from="owner"]')].at(-1);
  return {
    uneven,
    cut: d.getAnimations().length === 0 ? cut : [],
    light,
    window: root.scrollWidth > root.clientWidth || root.scrollHeight > root.clientHeight,
    size: `${w.innerWidth}x${w.innerHeight}`,
    dialog:
      open.length > 0 && still
        ? { name: top.getAttribute("aria-label") ?? "", top: Math.round(box.top) }
        : null,
    apart:
      composer && mine
        ? Math.abs(composer.getBoundingClientRect().right - mine.getBoundingClientRect().right)
        : 0,
  };
});
const settles = (bad: () => boolean) =>
  always(now(bad).implies(eventually(() => !bad()).within(1, "seconds")));

// No grace: heights don't move, and Bombadil is gone from a screen before a grace of a second ends.
export const neighboursMatch = always(() => layout.current.uneven.length === 0);
export const contentFits = always(() => layout.current.cut.length === 0);
export const scrollbarsAreDark = always(() => layout.current.light.length === 0);
export const windowNeverScrolls = always(() => !layout.current.window);
export const windowScrollEnds = settles(() => layout.current.window);
export const composerInColumn = settles(() => layout.current.apart > 1);
// A dialog stays where it is while its own content changes.
export const dialogStaysPut = always(
  now(() => {
    const was = layout.current.dialog;
    const size = layout.current.size;
    return next(() => {
      const is = layout.current.dialog;
      return (
        !was ||
        !is ||
        was.name !== is.name ||
        layout.current.size !== size ||
        Math.abs(was.top - is.top) <= 2
      );
    });
  }),
);

const named = (r: RegExp) =>
  clicks
    .filter((a: ActionTemplate) => isAction(a, "Click") && r.test(called(a.Click.fingerprint)))
    .map(steady);
const resize = actions(() =>
  [900, 1024, 1280, 1440, 1920].map((width) => ({ SetViewport: { width, height: 860 } })),
);
export const kinds = weighted([
  [60, explore],
  [14, named(/^(Back|Close)/)],
  [4, named(/^(Connections|Artifacts|Usage|Reef agent|Settings)$/)],
  [
    14,
    named(
      /^(View profile|Show side panel|View all|Open |Run now)|\.(md|csv|html|xlsx)|Morning brief|Release watch/,
    ),
  ],
  [8, actions(() => [{ PressKey: { code: 27 } }])],
  [5, resize],
]);
