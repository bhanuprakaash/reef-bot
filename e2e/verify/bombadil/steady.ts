import { isAction } from "@antithesishq/bombadil/actions";
import type { ActionTemplate } from "@antithesishq/bombadil/browser";

// A link is told apart by its address, not its words: a sidebar row's words hold the time of day and
// the last message, and a trace that names them stops replaying a minute later.
export const steady = (a: ActionTemplate): ActionTemplate =>
  isAction(a, "Click") && a.Click.fingerprint.href !== null
    ? { Click: { ...a.Click, fingerprint: { ...a.Click.fingerprint, textContent: null } } }
    : a;
