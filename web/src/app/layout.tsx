import { useQuery } from "@tanstack/react-query";
import { Navigate, useParams } from "react-router";
import { BotPage } from "@/app/bot-page";
import { getOwner } from "@/lib/api-client";
import { Sidebar } from "@/modules/bots/components/sidebar";
import { useBots } from "@/modules/bots/hooks/use-bots";
import { FirstRun } from "@/modules/onboarding/components/first-run";

export function Layout() {
  const bots = useBots();
  const { data: owner } = useQuery({ queryKey: ["owner"], queryFn: getOwner });
  const { botId } = useParams();
  if (!owner) return null;
  if (!owner.name) return <FirstRun />;
  if (!bots) return null;
  if (!botId) return <Navigate to={`/bots/${bots[0].id}`} replace />;
  const bot = bots.find((b) => String(b.id) === botId);
  return (
    <div className="flex h-screen">
      <Sidebar bots={bots} ownerName={owner.name} />
      <main className="flex min-w-0 flex-1">{bot && <BotPage bot={bot} />}</main>
    </div>
  );
}
