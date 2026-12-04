import { useQuery } from "@tanstack/react-query";
import {
  ConnectionConnected,
  ConnectionFailed,
  ConnectionMissing,
  ConnectionNeedsAuth,
} from "@/api.gen";
import { getConnections } from "@/lib/api-client";

export const connectionsKey = ["connections"];

const words: Record<string, string> = {
  [ConnectionConnected]: "Connected",
  [ConnectionNeedsAuth]: "Sign in again in Claude Code (/mcp)",
  [ConnectionMissing]: "Not set up: add Slack in Claude Code (/mcp)",
  [ConnectionFailed]: "Couldn't reach Slack",
};

export function SlackStatus({ className }: { className?: string }) {
  const { data } = useQuery({ queryKey: connectionsKey, queryFn: getConnections });
  const status = data?.find((c) => c.name === "slack")?.status;
  return status ? <p className={className}>{words[status]}</p> : null;
}
