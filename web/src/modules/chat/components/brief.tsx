import type { CSSProperties } from "react";
import { type Brief as BriefData, TimerRoutine } from "@/api.gen";
import { Icon } from "@/components/icons";
import { botBubble, briefBadge } from "@/modules/chat/components/bubble";
import { BotText } from "@/modules/chat/components/markdown";
import { clock } from "@/utils/time";

const couldnt = /^Couldn't run: ([\s\S]*)$/;

// A timer run's message: a line in the bot's colour that opens the routine, then the bubble with
// the brief status lines above its text, or the error box of a run that couldn't run.
export function Brief({
  brief,
  text,
  zone,
  colour,
  onOpen,
}: {
  brief: BriefData;
  text: string;
  zone: string;
  colour: string;
  onOpen: (timer: number) => void;
}) {
  const label = (
    <>
      <Icon name="clock" size={12} />
      {brief.name} · {clock(brief.ran, zone)}
    </>
  );
  const style = { "--bot": colour } as CSSProperties;
  const reason = brief.error ? couldnt.exec(brief.error)?.[1] : undefined;
  return (
    <div data-from="bot" className="flex flex-col gap-2">
      {brief.kind === TimerRoutine ? (
        <button
          type="button"
          aria-label={`Open ${brief.name} routine`}
          onClick={() => onOpen(brief.timer)}
          style={style}
          className={briefBadge}
        >
          {label}
        </button>
      ) : (
        <span style={style} className={briefBadge}>
          {label}
        </span>
      )}
      {brief.error ? (
        <div
          role="alert"
          className="flex max-w-[78%] items-start gap-2.5 self-start rounded-2xl border border-del/25 bg-del/8 px-3.5 py-2.5 text-ui text-del"
        >
          <Icon name="x" className="mt-0.5" />
          <span>
            {reason === undefined ? (
              brief.error
            ) : (
              <>
                <b className="font-medium">Couldn't run.</b> {reason}
              </>
            )}
          </span>
        </div>
      ) : (
        <div className={`${botBubble} flex flex-col gap-2`}>
          {brief.lines.length > 0 && (
            <div className={`flex flex-col gap-0.5 ${text ? "border-b border-line pb-2" : ""}`}>
              {brief.lines.map((line, i) => (
                // biome-ignore lint/suspicious/noArrayIndexKey: the lines are never reordered
                <span key={i} className="flex items-center gap-1.5 text-meta text-ink-3">
                  <Icon
                    name={
                      line.startsWith("Late")
                        ? "clock"
                        : line.startsWith("Closed: ")
                          ? "check"
                          : "hash"
                    }
                    size={12}
                  />
                  {line}
                </span>
              ))}
            </div>
          )}
          {text && <BotText text={text} />}
        </div>
      )}
    </div>
  );
}
