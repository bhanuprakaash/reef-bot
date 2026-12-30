import { Button } from "@/components/button";
import { shownName } from "@/utils/artifact";

// OpenFailed is what a file says in place of its content when it couldn't be read. Without onRetry
// the file is gone, and trying again can't help.
export function OpenFailed({
  name,
  onRetry,
  trying,
}: {
  name: string;
  onRetry?: () => void;
  trying?: boolean;
}) {
  return (
    <div className="flex flex-1 flex-col items-center justify-center gap-3 px-6 text-13">
      <p role="alert" className="max-w-full text-center text-del [overflow-wrap:anywhere]">
        Couldn't open {shownName(name)}.{!onRetry && " It may be gone."}
      </p>
      {onRetry && (
        <Button variant="secondary" busy={trying} onClick={onRetry}>
          Try again
        </Button>
      )}
    </div>
  );
}
