import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import { Avatar } from "@/components/avatar";
import { Button } from "@/components/button";
import { Icon } from "@/components/icons";
import { TextField } from "@/components/text-field";
import { getOwner, rule, setOwner } from "@/lib/api-client";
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
    // A blank name is never sent: the server refuses it, and the field stays open saying why.
    (text) =>
      text.trim() === "" ? Promise.resolve() : rename.mutateAsync({ name: text, from: "" }),
    (text, from) => rename.mutateAsync({ name: text, from }),
  );
  const [editing, setEditing] = useState(false);
  const blank = owner !== undefined && name.value.trim() === "";
  const problem =
    editing && blank
      ? "Enter your name. Your bots call you by it."
      : rename.error && (rule(rename.error) ?? rename.error.message);
  const field = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (editing) field.current?.focus();
  }, [editing]);
  return (
    <Row
      label="Your name"
      action={
        !editing && (
          <Button variant="ghost" className="h-7!" onClick={() => setEditing(true)}>
            <Icon name="pencil" size={14} />
            Edit
          </Button>
        )
      }
    >
      <span className="flex items-center gap-2.5">
        <Avatar name={owner?.avatar ?? ""} size={26} />
        {editing ? (
          <TextField
            ref={field}
            size="sm"
            aria-label="Your name"
            {...name}
            onBlur={(e) => {
              // The edit goes on while blank, so the name it began from is still the one replaced in
              // every persona.
              if (blank) return;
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
      {problem && (
        <p role="alert" className="mt-1 text-xs text-del">
          {problem}
        </p>
      )}
    </Row>
  );
}
