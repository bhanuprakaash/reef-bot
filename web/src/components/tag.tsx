import type { ReactNode } from "react";

const tones = {
  ok: "bg-ok/12 text-ok",
  warn: "bg-warn/12 text-warn",
  bad: "bg-del/12 text-del",
  run: "bg-running/12 text-running",
  plain: "bg-s3 text-ink-2",
};

// Tag is a state as a small pill of one word.
export function Tag({
  tone = "plain",
  children,
}: {
  tone?: keyof typeof tones;
  children: ReactNode;
}) {
  return (
    <span className={`flex-none rounded-full px-2 py-0.5 text-meta ${tones[tone]}`}>
      {children}
    </span>
  );
}
