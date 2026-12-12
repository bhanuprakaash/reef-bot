import { Button } from "@/components/button";
import { said } from "@/lib/api-client";

// ErrorFallback fills the area that failed with the owner's sentence for the error and Try again.
export function ErrorFallback({ error, onRetry }: { error: unknown; onRetry: () => void }) {
  return (
    <div className="flex h-full flex-col items-center justify-center gap-2.5 px-4 pb-14 text-center">
      <p role="alert" className="text-base font-medium">
        {said(error)}
      </p>
      <Button onClick={onRetry} className="mt-1 h-8 px-3.5 font-medium">
        Try again
      </Button>
    </div>
  );
}
