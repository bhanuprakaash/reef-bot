import { Button } from "@/components/button";
import { Creature } from "@/components/creature";
import { said } from "@/lib/api-client";

// One fallback for every area that can't load, so a failure always reads the same: the sentence and
// a way to try again, never a blank space. busy holds Try again while the retry is on its way. what
// names what failed, before the sentence; inline is one line for a strip of a page, such as the top
// of a chat log, with no creature.
export function ErrorFallback({
  error,
  onRetry,
  busy,
  what,
  inline,
}: {
  error: unknown;
  onRetry: () => void;
  busy?: boolean;
  what?: string;
  inline?: boolean;
}) {
  const sentence = what ? `${what}: ${said(error)}` : said(error);
  if (inline) {
    return (
      <div className="flex items-center gap-2 self-center text-[12.5px]">
        <small role="alert" className="text-[12.5px] text-del">
          {sentence}
        </small>
        <button
          type="button"
          onClick={onRetry}
          disabled={busy}
          className="motion-state text-ink underline underline-offset-3 hover:text-white disabled:opacity-50"
        >
          Try again
        </button>
      </div>
    );
  }
  return (
    <div className="flex flex-1 flex-col items-center justify-center gap-2.5 px-4 pb-14 text-center">
      <Creature size={72} />
      <p role="alert" className="mt-2 text-base font-medium">
        {sentence}
      </p>
      <Button onClick={onRetry} disabled={busy} className="mt-1 h-8 px-3.5 font-medium">
        Try again
      </Button>
    </div>
  );
}
