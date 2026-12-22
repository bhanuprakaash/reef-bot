// The same exploration, leaning on the screens where a rule broke, so a run stops sooner. It adds no
// step order: Bombadil still picks every action.

import { isAction } from "@antithesishq/bombadil/actions";
import { type ActionTemplate, actions, extract, weighted } from "@antithesishq/bombadil/browser";
import { clicks } from "@antithesishq/bombadil/browser/defaults/actions";
import { explore } from "./reef.ts";
import { steady } from "./steady.ts";

const name = (a: ActionTemplate) =>
  isAction(a, "Click")
    ? `${a.Click.fingerprint.accessibleName ?? ""}|${a.Click.fingerprint.textContent ?? ""}`
    : "";
const only = (r: RegExp) => clicks.filter((a) => r.test(name(a))).map(steady);
export const nearMenus = weighted([
  [40, only(/^Settings\||Reef agent$|^More for (payments-api|reef-bot-app)/)],
  [15, actions(() => [{ PressKey: { code: 27 } }])],
  [45, explore],
]);
// Only Settings' repo menus and quiet things beside them: nothing here starts a run, which would reorder
// the sidebar, so a trace is short and replays.
export const menusOnly = weighted([
  [30, only(/^Settings\||Reef agent$|^More for (payments-api|reef-bot-app)/)],
  [10, only(/budget in dollars/)],
  [4, actions(() => [{ PressKey: { code: 27 } }])],
]);
export const nearRoutines = weighted([
  [40, only(/^Show side panel|wrap-up|Release watch|Catch-up\d/)],
  [60, explore],
]);
const inName = extract(
  (s) => s.document.activeElement?.getAttribute("placeholder") === "Name your bot",
);
const longName = actions(() =>
  inName.current
    ? [{ TypeText: { text: { Regexp: "[A-Za-z0-9]{120,300}" } } }, { PressKey: { code: 13 } }]
    : [],
);
export const nearNewBot = weighted([
  [30, only(/^New bot\||^\|Create$/)],
  [
    20,
    clicks.filter(
      (a) => isAction(a, "Click") && a.Click.fingerprint.placeholder === "Name your bot",
    ),
  ],
  [30, longName],
  [20, actions(() => ["Wait"])],
  [5, explore],
]);
