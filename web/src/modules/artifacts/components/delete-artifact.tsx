import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { useNavigate } from "react-router";
import { Button, dangerButton, dangerSolidButton } from "@/components/button";
import { Icon } from "@/components/icons";
import { deleteArtifact } from "@/lib/api-client";
import { artifactListKey, artifactsTab } from "@/utils/artifact";

// DeleteArtifact asks in place, then goes to the bot's Artifacts tab.
export function DeleteArtifact({ botId, name }: { botId: number; name: string }) {
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const [confirming, setConfirming] = useState(false);
  const remove = useMutation({
    mutationFn: () => deleteArtifact(botId, name),
    onSuccess: async () => {
      await queryClient.invalidateQueries({ queryKey: artifactListKey(botId) });
      navigate(artifactsTab(botId));
    },
  });
  return (
    <div className="flex flex-col items-end">
      {confirming ? (
        <div className="flex items-center gap-x-2">
          <span className="text-sm">Delete {name}?</span>
          <Button variant="secondary" onClick={() => setConfirming(false)}>
            Cancel
          </Button>
          <button
            type="button"
            className={dangerSolidButton}
            disabled={remove.isPending}
            onClick={() => remove.mutate()}
          >
            Delete
          </button>
        </div>
      ) : (
        <button
          type="button"
          className={`${dangerButton} gap-x-1.5`}
          onClick={() => setConfirming(true)}
        >
          <Icon name="trash" size={14} />
          Delete {name}
        </button>
      )}
      {remove.error && (
        <p role="alert" className="mt-1 text-xs text-del">
          {remove.error.message}
        </p>
      )}
    </div>
  );
}
