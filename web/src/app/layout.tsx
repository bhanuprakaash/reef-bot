import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { Navigate, useLocation, useMatch, useParams } from "react-router";
import { BotPage } from "@/app/bot-page";
import { ProfilePage } from "@/app/profile-page";
import { Button } from "@/components/button";
import { Creature } from "@/components/creature";
import { ErrorFallback } from "@/components/error-fallback";
import { Icon } from "@/components/icons";
import { Placeholder } from "@/components/placeholder";
import { getOwner, lostConnection, RequestError } from "@/lib/api-client";
import { useUpdate } from "@/lib/updater";
import { ArtifactDialog } from "@/modules/artifacts/components/artifact-dialog";
import { NewBotModal } from "@/modules/bots/components/new-bot-modal";
import { Sidebar } from "@/modules/bots/components/sidebar";
import { useBots } from "@/modules/bots/hooks/use-bots";
import { FirstRun } from "@/modules/onboarding/components/first-run";
import { SettingsDialog } from "@/modules/settings/components/settings-dialog";
import type { ArtifactFrom } from "@/utils/artifact";

export function Layout() {
  const { bots, lost, reconnect } = useBots();
  const {
    data: owner,
    error,
    refetch,
    isFetching,
  } = useQuery({ queryKey: ["owner"], queryFn: getOwner });
  useUpdate();
  const { botId } = useParams();
  const [creating, setCreating] = useState(false);
  // settings is the page of the Settings dialog that is open, if any.
  const [settings, setSettings] = useState<string>();
  const [panel, setPanel] = useState(false);
  const profile = useMatch("/bots/:botId/profile");
  const artifact = useMatch("/bots/:botId/artifacts/:name");
  const { state } = useLocation();
  const onProfile = profile || (artifact && (state as ArtifactFrom | null)?.from === "profile");
  if (error instanceof RequestError && error.status === 401 && !owner) return <NoSession />;
  if (!owner) {
    return error ? (
      <div className="flex h-screen flex-col">
        <div data-tauri-drag-region className="h-14 flex-none" />
        <ErrorFallback error={error} onRetry={() => refetch()} busy={isFetching} />
      </div>
    ) : (
      <div className="flex h-screen flex-col">
        <div data-tauri-drag-region className="h-14 flex-none" />
        <Placeholder label="Opening Reef" className="flex flex-1 items-center justify-center pb-14">
          <Creature size={72} still />
        </Placeholder>
      </div>
    );
  }
  if (!owner.name) return <FirstRun bots={bots} />;
  const bot = bots?.find((b) => String(b.id) === botId);
  // Until the list arrives, no bot is known to be missing.
  const redirect = bots && (botId ? (bot ? null : "/") : bots[0] && `/bots/${bots[0].id}`);
  const onNew = () => setCreating(true);
  // A redirect renders beside the modal, not instead of it: the first bot made from the empty
  // state would otherwise unmount the modal before it closes itself, and it would open again.
  return (
    // The side panel slides in from past the right edge; clipped, it can't make the window scroll.
    <div className="flex h-screen overflow-hidden">
      {redirect && <Navigate to={redirect} replace />}
      {bots?.length === 0 ? (
        <main className="flex flex-1 flex-col">
          <div data-tauri-drag-region className="h-14 flex-none" />
          <div className="flex flex-1 flex-col items-center justify-center gap-2.5 pb-14 text-center">
            <div aria-hidden="true" className="flex gap-2 opacity-50">
              {[
                { look: "octopus", colour: "sky" },
                { look: "whale", colour: "amber" },
                { look: "coral", colour: "teal" },
              ].map((c) => (
                <Creature key={c.look} look={c.look} colour={c.colour} size={36} still />
              ))}
            </div>
            <h1 className="text-chat font-medium">No bots yet</h1>
            <p className="text-ui text-ink-2">A bot does one job for you, in its own chat.</p>
            <Button onClick={onNew} className="mt-1">
              <Icon name="plus" size={14} />
              New bot
            </Button>
          </div>
        </main>
      ) : (
        <>
          <Sidebar
            bots={bots}
            ownerName={owner.name}
            ownerAvatar={owner.avatar}
            startWidth={owner.sidebarWidth}
            onNew={onNew}
            onSettings={() => setSettings("General")}
          />
          <main className="flex min-w-0 flex-1">
            {!bots && lost && <ErrorFallback error={lostConnection} onRetry={reconnect} />}
            {bot &&
              (onProfile ? (
                <ProfilePage key={bot.id} bot={bot} onSettings={setSettings} />
              ) : (
                <BotPage bot={bot} panel={panel} setPanel={setPanel} onSettings={setSettings} />
              ))}
            {bot && artifact?.params.name && (
              <ArtifactDialog
                key={`${bot.id}/${artifact.params.name}`}
                bot={bot}
                name={artifact.params.name}
              />
            )}
          </main>
        </>
      )}
      {creating && <NewBotModal bots={bots ?? []} onClose={() => setCreating(false)} />}
      {settings && <SettingsDialog page={settings} onClose={() => setSettings(undefined)} />}
    </div>
  );
}

// NoSession is a page opened without Reef's session cookie, as in a private window: it says how to
// get in instead of staying blank.
function NoSession() {
  return (
    <main className="flex h-screen flex-col items-center justify-center gap-2 px-4 pb-14 text-center">
      <h1 className="text-chat font-medium">Open Reef from the app</h1>
      <p className="max-w-90 text-ui text-ink-2">
        This page has no Reef session. Open the Reef app on this Mac, then open the page from there.
      </p>
    </main>
  );
}
