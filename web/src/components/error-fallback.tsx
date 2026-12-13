import { Button } from "@/components/button";
import { Creature } from "@/components/creature";
import { said } from "@/lib/api-client";

// One fallback for every area that can't load, so a failure always reads the same: the sentence and
// a way to try again, never a blank space. busy holds Try again while the retry is on its way.
export function ErrorFallback({
  error,
  onRetry,
  busy,
}: {
  error: unknown;
  onRetry: () => void;
  busy?: boolean;
}) {
  return (
    <div className="flex flex-1 flex-col items-center justify-center gap-2.5 px-4 pb-14 text-center">
      <Creature size={72} />
      <p role="alert" className="mt-2 text-base font-medium">
        {said(error)}
      </p>
      <Button onClick={onRetry} disabled={busy} className="mt-1 h-8 px-3.5 font-medium">
        Try again
      </Button>
    </div>
  );
}
