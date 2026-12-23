import { useMutation } from "@tanstack/react-query";
import { useEffect, useRef, useState } from "react";
import type { Bot } from "@/api.gen";
import { Button, iconButton } from "@/components/button";
import { Creature } from "@/components/creature";
import { Icon } from "@/components/icons";
import { TextField } from "@/components/text-field";
import { rule, updateBot } from "@/lib/api-client";
import { ChangeLook } from "@/modules/bots/components/change-look";
import { useDraft } from "@/utils/use-draft";

// ProfileHeader is one row: the creature, and the name with Rename and Change look.
export function ProfileHeader({ bot }: { bot: Bot }) {
  const [changing, setChanging] = useState(false);
  const [renaming, setRenaming] = useState(false);
  const field = useRef<HTMLInputElement>(null);
  const rename = useMutation({
    mutationFn: (text: string) => updateBot(bot.id, { name: text }),
    // The save runs after a blur has closed the field, so a refusal opens it again to be put right.
    onError: () => setRenaming(true),
  });
  // A blank name is never sent: the server refuses it, and the field stays open saying why.
  const name = useDraft(bot.name, (text) =>
    text.trim() === "" ? Promise.resolve() : rename.mutateAsync(text.trim()),
  );
  const blank = name.value.trim() === "";
  const problem = blank
    ? "A bot needs a name."
    : rename.error && (rule(rename.error) ?? rename.error.message);
  useEffect(() => {
    if (renaming && document.activeElement !== field.current) field.current?.select();
  }, [renaming]);
  return (
    <>
      <header className="flex min-h-14 items-center gap-3">
        <Creature look={bot.look} colour={bot.colour} size={40} follows />
        {renaming ? (
          <div className="flex min-w-0 flex-1 flex-col gap-1">
            <TextField
              ref={field}
              aria-label="Name"
              className="h-9! text-xl! font-medium"
              {...name}
              onBlur={(e) => {
                name.onBlur(e);
                if (!blank) setRenaming(false);
              }}
              onKeyDown={(e) => {
                if (e.key === "Enter" || e.key === "Escape") {
                  e.preventDefault();
                  e.currentTarget.blur();
                }
              }}
            />
            {problem && (
              <p role="alert" className="text-xs text-del">
                {problem}
              </p>
            )}
          </div>
        ) : (
          <div className="flex min-w-0 flex-1 items-center gap-1">
            <h1 className="min-w-0 truncate text-xl font-medium">{bot.name}</h1>
            <button
              type="button"
              aria-label="Rename"
              className={`${iconButton} size-7`}
              onClick={() => setRenaming(true)}
            >
              <Icon name="pencil" size={14} />
            </button>
          </div>
        )}
        <Button variant="secondary" onClick={() => setChanging(true)}>
          <Icon name="pencil" size={14} />
          Change look
        </Button>
      </header>
      {changing && <ChangeLook bot={bot} onClose={() => setChanging(false)} />}
    </>
  );
}
