import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { Navigate, useParams } from "react-router";
import { BotPage } from "@/app/bot-page";
import { Button } from "@/components/button";
import { getOwner } from "@/lib/api-client";
import { NewBotModal } from "@/modules/bots/components/new-bot-modal";
import { Sidebar } from "@/modules/bots/components/sidebar";
import { useBots } from "@/modules/bots/hooks/use-bots";
import { FirstRun } from "@/modules/onboarding/components/first-run";
import { SettingsDialog } from "@/modules/settings/components/settings-dialog";

export function Layout() {
  const bots = useBots();
  const { data: owner } = useQuery({ queryKey: ["owner"], queryFn: getOwner });
  const { botId } = useParams();
  const [creating, setCreating] = useState(false);
  const [settings, setSettings] = useState(false);
  if (!owner) return null;
  if (!owner.name) return <FirstRun bots={bots} />;
  if (!bots) return null;
  const bot = bots.find((b) => String(b.id) === botId);
  const redirect = botId ? (bot ? null : "/") : bots[0] && `/bots/${bots[0].id}`;
  const onNew = () => setCreating(true);
  // A redirect renders beside the modal, not instead of it: the first bot made from the empty
  // state would otherwise unmount the modal before it closes itself, and it would open again.
  return (
    <div className="flex h-screen">
      {redirect && <Navigate to={redirect} replace />}
      <Sidebar
        bots={bots}
        ownerName={owner.name}
        ownerAvatar={owner.avatar}
        onNew={onNew}
        onSettings={() => setSettings(true)}
      />
      <main className="flex min-w-0 flex-1">
        {bot ? (
          <BotPage bot={bot} />
        ) : (
          bots.length === 0 && (
            <div className="flex flex-1 flex-col items-center justify-center gap-4 text-muted">
              <p>No bots yet</p>
              <Button onClick={onNew}>New bot</Button>
            </div>
          )
        )}
      </main>
      {creating && <NewBotModal bots={bots} onClose={() => setCreating(false)} />}
      {settings && <SettingsDialog onClose={() => setSettings(false)} />}
    </div>
  );
}
