import { Button } from "@/components/button";
import { Creature } from "@/components/creature";
import { said } from "@/lib/api-client";

// ErrorFallback fills the area that failed with a live creature, the owner's sentence for the error
// and Try again.
export function ErrorFallback({ error, onRetry }: { error: unknown; onRetry: () => void }) {
  return (
    <div className="flex h-full flex-col items-center justify-center gap-2.5 px-4 pb-14 text-center">
      <Creature size={72} />
      <p role="alert" className="mt-2 text-base font-medium">
        {said(error)}
      </p>
      <Button onClick={onRetry} className="mt-1 h-8 px-3.5 font-medium">
        Try again
      </Button>
    </div>
  );
}
