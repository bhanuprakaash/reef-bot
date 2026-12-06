import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import { ghostButton } from "@/components/button";
import { Icon } from "@/components/icons";
import { TextField } from "@/components/text-field";
import { getOwner, setOwner } from "@/lib/api-client";
import { Row } from "@/modules/settings/components/page";
import { useDraft } from "@/utils/use-draft";

// The owner's name as text with Edit. Edit makes it a focused field that saves as they type; Enter
// or leaving the field shows the text again.
export function NameRow() {
  const queryClient = useQueryClient();
  const { data: owner } = useQuery({ queryKey: ["owner"], queryFn: getOwner });
  const rename = useMutation({
    mutationFn: setOwner,
    onSettled: () => queryClient.invalidateQueries({ queryKey: ["owner"] }),
  });
  const name = useDraft(
    owner?.name ?? "",
    (text) => rename.mutateAsync({ name: text, from: "" }),
    (text, from) => rename.mutateAsync({ name: text, from }),
  );
  const [editing, setEditing] = useState(false);
  const field = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (editing) field.current?.focus();
  }, [editing]);
  return (
    <Row
      label="Your name"
      action={
        !editing && (
          <button type="button" className={ghostButton} onClick={() => setEditing(true)}>
            <Icon name="pencil" size={14} />
            Edit
          </button>
        )
      }
    >
      <span className="flex items-center gap-2.5">
        <span
          aria-hidden="true"
          className="flex size-6.5 flex-none items-center justify-center rounded-full bg-tilebg text-[12px] text-muted"
        >
          {name.value.trim().charAt(0).toUpperCase()}
        </span>
        {editing ? (
          <TextField
            ref={field}
            size="sm"
            aria-label="Your name"
            {...name}
            onBlur={(e) => {
              name.onBlur(e);
              setEditing(false);
            }}
            onKeyDown={(e) => {
              if (e.key === "Enter") e.currentTarget.blur();
            }}
          />
        ) : (
          <span>{name.value}</span>
        )}
      </span>
      {rename.error && (
        <p role="alert" className="mt-1 text-xs text-del">
          {rename.error.message}
        </p>
      )}
    </Row>
  );
}
