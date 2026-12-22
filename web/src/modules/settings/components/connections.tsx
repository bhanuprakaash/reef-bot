import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import {
  type Connection,
  ConnectionConnected,
  ConnectionFailed,
  ConnectionMissing,
  ConnectionNeedsAuth,
  ConnectionSigningIn,
} from "@/api.gen";
import { Button, iconButton, link } from "@/components/button";
import { CardBody, ConnectionCard } from "@/components/connection-card";
import { Empty } from "@/components/empty";
import { Icon } from "@/components/icons";
import { GitHubLogo, SlackLogo } from "@/components/logos";
import { connectionsKey } from "@/components/slack-status";
import { fieldBox, TextField } from "@/components/text-field";
import { getConnections, refreshConnections, signInGitHub, signOutGitHub } from "@/lib/api-client";
import { Page } from "@/modules/settings/components/page";

// The card says what to do in Claude Code; a bot's profile points here instead.
const states: Record<string, { words: string; tone: string }> = {
  [ConnectionConnected]: { words: "Connected", tone: "text-ok" },
  [ConnectionNeedsAuth]: { words: "Sign in again in Claude Code (/mcp)", tone: "text-warn" },
  [ConnectionMissing]: { words: "Not set up in Claude Code", tone: "text-ink-2" },
  [ConnectionFailed]: { words: "Couldn't reach Slack", tone: "text-del" },
};

// What bots can read, as cards in a grid that more connections join. Slack is borrowed from Claude
// Code, which keeps its sign-in; GitHub is provided by Reef, which signs in and keeps the token.
export function Connections() {
  const queryClient = useQueryClient();
  const [search, setSearch] = useState("");
  // While the owner enters GitHub's code the page asks each second whether they have.
  const { data, error } = useQuery({
    queryKey: connectionsKey,
    queryFn: getConnections,
    refetchInterval: (query) =>
      query.state.data?.some((c) => c.status === ConnectionSigningIn) ? 1000 : false,
  });
  const check = useMutation({
    mutationFn: refreshConnections,
    onSuccess: (c) => queryClient.setQueryData(connectionsKey, c),
  });
  const slack = data?.find((c) => c.name === "slack");
  const github = data?.find((c) => c.name === "github");
  const state = slack && states[slack.status];
  const problem = check.error?.message ?? error?.message ?? slack?.error;
  const checking = check.isPending || (!data && !error);
  const wanted = search.trim().toLowerCase();
  const shown = "slack".includes(wanted);
  const none = !shown && !"github".includes(wanted);
  return (
    <Page
      title="Connections"
      lead="What your bots can read. Anything that reaches other people still asks you first."
    >
      <div className={`${fieldBox} mt-5 flex h-10 items-center gap-2 px-3 text-ink-2`}>
        <Icon name="search" />
        <TextField
          size="bare"
          width="flex-1"
          aria-label="Search connections"
          placeholder="Search connections"
          value={search}
          onChange={(e) => setSearch(e.target.value)}
        />
      </div>
      {none && (
        <Empty
          icon="search"
          title={`No connection called "${search.trim()}"`}
          detail="Slack and GitHub are the ones Reef has."
        >
          <Button variant="secondary" onClick={() => setSearch("")}>
            Clear search
          </Button>
        </Empty>
      )}
      <div className="mt-3 grid grid-cols-2 items-start gap-2.5">
        {shown && (
          <ConnectionCard
            name="Slack"
            logo={<SlackLogo size={24} />}
            detail="Channels, DMs, threads"
          >
            <CardBody>
              <span className="flex min-h-7 w-full items-center justify-between gap-2">
                <span className={checking ? "text-ink-2" : state ? state.tone : "text-del"}>
                  {checking ? "Checking…" : state ? state.words : "Couldn't check"}
                </span>
                {!checking && (
                  <button
                    type="button"
                    aria-label="Check Slack again"
                    onClick={() => check.mutate()}
                    className={`${iconButton} size-7`}
                  >
                    <Icon name="refresh" size={14} />
                  </button>
                )}
              </span>
              <span className="text-ink-3">Borrowed from Claude</span>
            </CardBody>
          </ConnectionCard>
        )}
        {github && "github".includes(wanted) && <GitHubCard github={github} />}
      </div>
      <p className="mt-3 text-xs text-ink-3">
        Borrowed connections sign in through Claude; Reef never holds their keys. Reef signs in to
        provided ones itself and keeps their token in your Mac's keychain.
      </p>
      {problem && (
        <p role="alert" className="mt-2 text-xs text-del">
          {problem}
        </p>
      )}
    </Page>
  );
}

// GitHub's state as a dot and a word in the card's header.
const githubDots: Record<string, { words: string; tone: string; dot: string }> = {
  [ConnectionConnected]: { words: "Connected", tone: "text-ok", dot: "bg-ok" },
  [ConnectionSigningIn]: { words: "Signing in…", tone: "text-ink-2", dot: "bg-ink-2" },
  [ConnectionNeedsAuth]: { words: "Expired", tone: "text-warn", dot: "bg-warn" },
};

// GitHubCard signs the owner in with GitHub's device code: Connect shows the code and the page that
// takes it (reefd opens that page), and the page's refetch sees the sign-in finish.
function GitHubCard({ github }: { github: Connection }) {
  const queryClient = useQueryClient();
  const refetch = () => queryClient.invalidateQueries({ queryKey: connectionsKey });
  const signIn = useMutation({
    mutationFn: signInGitHub,
    onSuccess: refetch,
  });
  const signOut = useMutation({ mutationFn: signOutGitHub, onSuccess: refetch });
  const [copied, setCopied] = useState(false);
  const error = github.error ?? signIn.error?.message ?? signOut.error?.message;
  const dot = githubDots[github.status];
  const connect = (label: string) => (
    <Button
      variant="secondary"
      className="h-7!"
      busy={signIn.isPending}
      onClick={() => signIn.mutate()}
    >
      {label}
    </Button>
  );
  const actions = (
    <span className="flex gap-1">
      {connect("Sign in again")}
      <Button
        variant="ghost"
        className="h-7!"
        busy={signOut.isPending}
        onClick={() => signOut.mutate()}
      >
        Sign out
      </Button>
    </span>
  );
  const from = <span className="text-ink-3">Provided by Reef</span>;
  return (
    <ConnectionCard
      name="GitHub"
      logo={<GitHubLogo size={24} />}
      detail="Repos, PRs, issues, CI"
      status={
        dot && (
          <span className={`flex flex-none items-center gap-1.5 text-xs ${dot.tone}`}>
            <span aria-hidden="true" className={`size-1.75 rounded-full ${dot.dot}`} />
            {dot.words}
          </span>
        )
      }
    >
      <CardBody>
        {github.status === ConnectionSigningIn && (
          <>
            <span className="text-ink-2">Enter this code on the GitHub page that just opened:</span>
            <span className="flex items-center gap-2.5">
              <code className="font-mono text-2xl tracking-wider text-ink">{github.code}</code>
              <Button
                variant="secondary"
                onClick={() =>
                  navigator.clipboard.writeText(github.code ?? "").then(() => setCopied(true))
                }
              >
                {copied ? "Copied" : "Copy"}
              </Button>
            </span>
            <span className="text-ink-2">
              Page didn't open?{" "}
              <a href={github.url} target="_blank" rel="noreferrer" className={link}>
                {github.url?.replace(/^https?:\/\//, "")}
              </a>
            </span>
          </>
        )}
        {github.status === ConnectionConnected && (
          <>
            <span className="flex flex-col gap-0.5">
              <span className="text-13 text-ink">Signed in as @{github.login}</span>
              {from}
            </span>
            {actions}
          </>
        )}
        {github.status === ConnectionNeedsAuth && (
          <>
            <span className="flex flex-col gap-0.5">
              <span className="text-13 text-warn">The sign-in expired</span>
              {from}
            </span>
            {actions}
          </>
        )}
        {(github.status === ConnectionMissing || github.status === ConnectionFailed) && (
          <>
            {from}
            {connect("Connect GitHub")}
          </>
        )}
        {error && (
          <span role="alert" className="text-del">
            {error}
          </span>
        )}
      </CardBody>
    </ConnectionCard>
  );
}
