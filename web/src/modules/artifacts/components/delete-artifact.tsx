import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Button } from "@/components/button";
import { Icon } from "@/components/icons";
import { deleteArtifact } from "@/lib/api-client";
import { artifactListKey, shownName } from "@/utils/artifact";

// DeleteArtifact asks in place. A name is as long as the owner's file: it is cut short here, so that
// the title beside it keeps its room and Delete stays clear of Close.
export function DeleteArtifact({
  botId,
  name,
  onDeleted,
}: {
  botId: number;
  name: string;
  onDeleted: () => void;
}) {
  const queryClient = useQueryClient();
  const [confirming, setConfirming] = useState(false);
  const remove = useMutation({
    mutationFn: () => deleteArtifact(botId, name),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: artifactListKey(botId) }),
  });
  // A callback given to mutate doesn't run once this is gone: with the dialog closed meanwhile,
  // closing it again would leave the page behind it too.
  const confirm = () => remove.mutate(undefined, { onSuccess: onDeleted });
  return (
    <div className="flex flex-col items-end">
      {confirming ? (
        <div className="flex items-center gap-x-2">
          <span className="max-w-50 truncate text-sm">Delete {shownName(name)}?</span>
          <Button variant="secondary" onClick={() => setConfirming(false)}>
            Cancel
          </Button>
          <Button variant="delete" busy={remove.isPending} onClick={confirm}>
            Delete
          </Button>
        </div>
      ) : (
        <Button variant="danger" onClick={() => setConfirming(true)}>
          <Icon name="trash" size={14} />
          <span className="max-w-50 truncate">Delete {shownName(name)}</span>
        </Button>
      )}
      {remove.error && (
        <p role="alert" className="mt-1 text-xs text-del">
          {remove.error.message}
        </p>
      )}
    </div>
  );
}
