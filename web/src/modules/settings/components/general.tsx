import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { AvatarPicker } from "@/components/avatar";
import { secondaryButton } from "@/components/button";
import { getHome, getOwner, setOwnerAvatar, showHome } from "@/lib/api-client";
import { inApp } from "@/lib/tauri";
import { NameRow } from "@/modules/settings/components/name-row";
import { OpenAtLogin } from "@/modules/settings/components/open-at-login";
import { mono, Page, Row, rows, Section } from "@/modules/settings/components/page";
import { VersionRow } from "@/modules/settings/components/version";

// Who the bots call the owner; where Reef keeps its data; and the app's version.
export function General() {
  const { data: home } = useQuery({ queryKey: ["home"], queryFn: getHome });
  const queryClient = useQueryClient();
  const { data: owner } = useQuery({ queryKey: ["owner"], queryFn: getOwner });
  const pick = useMutation({
    mutationFn: setOwnerAvatar,
    onSettled: () => queryClient.invalidateQueries({ queryKey: ["owner"] }),
  });
  const show = useMutation({ mutationFn: showHome });
  return (
    <Page title="General" lead="Where Reef keeps your things, and how it runs.">
      <Section label="You">
        <div className={rows}>
          <NameRow />
          <Row label="Avatar">
            <AvatarPicker value={owner?.avatar ?? ""} onPick={pick.mutate} />
          </Row>
        </div>
        {pick.error && (
          <p role="alert" className="text-xs text-del">
            {pick.error.message}
          </p>
        )}
      </Section>
      <Section label="Reef">
        <div className={rows}>
          <Row
            label="Data folder"
            action={
              <button
                type="button"
                className={secondaryButton}
                disabled={show.isPending}
                onClick={() => show.mutate()}
              >
                Show in Finder
              </button>
            }
          >
            <span className={`${mono} truncate`}>{home?.path}</span>
          </Row>
          {inApp && <OpenAtLogin />}
          <VersionRow />
        </div>
        {show.error && (
          <p role="alert" className="text-xs text-del">
            {show.error.message}
          </p>
        )}
      </Section>
    </Page>
  );
}
