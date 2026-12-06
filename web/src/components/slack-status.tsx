import { useQuery } from "@tanstack/react-query";
import {
  ConnectionConnected,
  ConnectionFailed,
  ConnectionMissing,
  ConnectionNeedsAuth,
} from "@/api.gen";
import { getConnections } from "@/lib/api-client";

export const connectionsKey = ["connections"];

// Anything but connected points to Settings › Connections, which says what to do.
const words: Record<string, string> = {
  [ConnectionConnected]: "Connected",
  [ConnectionNeedsAuth]: "Signed out: see Settings › Connections",
  [ConnectionMissing]: "Not connected: see Settings › Connections",
  [ConnectionFailed]: "Couldn't reach Slack: see Settings › Connections",
};

export function SlackStatus({ className }: { className?: string }) {
  const { data } = useQuery({ queryKey: connectionsKey, queryFn: getConnections });
  const status = data?.find((c) => c.name === "slack")?.status;
  return status ? <p className={className}>{words[status]}</p> : null;
}
