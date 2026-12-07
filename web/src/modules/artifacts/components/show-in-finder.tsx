import { useMutation } from "@tanstack/react-query";
import { secondaryButton } from "@/components/button";
import { Icon } from "@/components/icons";
import { showArtifact } from "@/lib/api-client";

// ShowInFinder selects the artifact's file in Finder.
export function ShowInFinder({
  botId,
  name,
  full,
}: {
  botId: number;
  name: string;
  full?: boolean;
}) {
  const show = useMutation({ mutationFn: () => showArtifact(botId, name) });
  return (
    <>
      <button
        type="button"
        className={`${secondaryButton} ${full ? "w-full" : ""}`}
        disabled={show.isPending}
        onClick={() => show.mutate()}
      >
        <Icon name="folder" size={14} />
        Show in Finder
      </button>
      {show.error && (
        <p role="alert" className="text-xs text-del">
          {show.error.message}
        </p>
      )}
    </>
  );
}
