import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Avatar, AvatarPicker } from "@/components/avatar";
import { secondaryButton } from "@/components/button";
import { TextField } from "@/components/text-field";
import { getHome, getOwner, setOwner, setOwnerAvatar, showHome } from "@/lib/api-client";
import { box, Page, RowText, row, Section } from "@/modules/settings/components/page";
import { useDraft } from "@/utils/use-draft";

// The owner's name, saved as they type; where Reef keeps its data; and the app's version.
export function General() {
  const queryClient = useQueryClient();
  const { data: owner } = useQuery({ queryKey: ["owner"], queryFn: getOwner });
  const { data: home } = useQuery({ queryKey: ["home"], queryFn: getHome });
  const rename = useMutation({
    mutationFn: setOwner,
    onSettled: () => queryClient.invalidateQueries({ queryKey: ["owner"] }),
  });
  const pick = useMutation({
    mutationFn: setOwnerAvatar,
    onSettled: () => queryClient.invalidateQueries({ queryKey: ["owner"] }),
  });
  const name = useDraft(
    owner?.name ?? "",
    (text) => rename.mutateAsync({ name: text, from: "" }),
    (text, from) => rename.mutateAsync({ name: text, from }),
  );
  const show = useMutation({ mutationFn: showHome });
  return (
    <Page title="General" lead="Where Reef keeps your things, and how it runs.">
      <div className={box}>
        <div className="flex flex-col gap-2 px-4 py-3">
          <span className="flex flex-col leading-snug">
            <label htmlFor="owner-name" className="text-sm">
              Your name
            </label>
            <span id="owner-name-about" className="text-xs text-muted">
              Bots call you this. Changing it updates their personas too.
            </span>
          </span>
          <div className="flex items-center gap-2.5">
            <Avatar name={owner?.avatar ?? ""} size={26} />
            <TextField id="owner-name" aria-describedby="owner-name-about" {...name} />
          </div>
          {rename.error && (
            <p role="alert" className="text-xs text-del">
              {rename.error.message}
            </p>
          )}
        </div>
        <div className="flex flex-col gap-2 px-4 py-3">
          <span className="text-sm">Avatar</span>
          <AvatarPicker value={owner?.avatar ?? ""} onPick={pick.mutate} />
        </div>
        <div className={row}>
          <RowText title="Data folder" detail={<span className="font-mono">{home?.path}</span>} />
          <button
            type="button"
            className={secondaryButton}
            disabled={show.isPending}
            onClick={() => show.mutate()}
          >
            Show in Finder
          </button>
        </div>
      </div>
      {show.error && (
        <p role="alert" className="pl-1 text-xs text-del">
          {show.error.message}
        </p>
      )}
      <Section label="About">
        <div className={box}>
          <div className={row}>
            <RowText title={`Reef ${__REEF_VERSION__}`} />
          </div>
        </div>
      </Section>
    </Page>
  );
}
