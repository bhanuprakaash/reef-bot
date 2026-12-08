import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import {
  type Connection,
  ConnectionConnected,
  ConnectionFailed,
  ConnectionMissing,
  ConnectionNeedsAuth,
  ConnectionSigningIn,
  ConnectionUnavailable,
} from "@/api.gen";
import { Button } from "@/components/button";
import { CardBody, ConnectionCard } from "@/components/connection-card";
import { Icon } from "@/components/icons";
import { GitHubLogo, GmailLogo, SlackLogo } from "@/components/logos";
import { connectionsKey } from "@/components/slack-status";
import { TextField } from "@/components/text-field";
import {
  getConnections,
  refreshConnections,
  signInGitHub,
  signInGmail,
  signOutGitHub,
  signOutGmail,
} from "@/lib/api-client";
import { Page } from "@/modules/settings/components/page";
import { expiry } from "@/utils/time";

// The card says what to do in Claude Code; a bot's profile points here instead.
const states: Record<string, { words: string; tone: string }> = {
  [ConnectionConnected]: { words: "Connected", tone: "text-ok" },
  [ConnectionNeedsAuth]: { words: "Sign in again in Claude Code (/mcp)", tone: "text-warn" },
  [ConnectionMissing]: { words: "Not set up in Claude Code", tone: "text-muted" },
  [ConnectionFailed]: { words: "Couldn't reach Slack", tone: "text-del" },
};

// What bots can read, as cards in a grid that more connections join. Slack is borrowed from Claude
// Code, which keeps its sign-in; GitHub and Gmail are provided by Reef, which signs in and keeps the
// token.
export function Connections() {
  const queryClient = useQueryClient();
  const [search, setSearch] = useState("");
  // While the owner enters GitHub's code or signs in at Google the page asks each second whether
  // they have.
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
  const gmail = data?.find((c) => c.name === "gmail");
  const state = slack && states[slack.status];
  const problem = check.error?.message ?? error?.message ?? slack?.error;
  const checking = check.isPending || (!data && !error);
  const wanted = search.trim().toLowerCase();
  const shown = "slack".includes(wanted);
  return (
    <Page
      title="Connections"
      lead="What your bots can read. Anything that reaches other people still asks you first."
    >
      <div className="mt-5 flex h-9.5 items-center gap-2 rounded-lg bg-field px-3 text-label">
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
      <div className="mt-3 grid grid-cols-2 items-start gap-2.5">
        {shown && (
          <ConnectionCard
            name="Slack"
            logo={<SlackLogo size={24} />}
            detail="Channels, DMs, threads"
          >
            <CardBody>
              <span className="flex min-h-7 w-full items-center justify-between gap-2">
                <span className={checking ? "text-label" : state ? state.tone : "text-del"}>
                  {checking ? "Checking…" : state ? state.words : "Couldn't check"}
                </span>
                {!checking && (
                  <button
                    type="button"
                    aria-label="Check Slack again"
                    onClick={() => check.mutate()}
                    className="motion-state flex size-7 flex-none items-center justify-center rounded-lg text-label hover:bg-button hover:text-ink"
                  >
                    <Icon name="refresh" size={14} />
                  </button>
                )}
              </span>
              <span className="text-hint">Borrowed from Claude</span>
            </CardBody>
          </ConnectionCard>
        )}
        {github && "github".includes(wanted) && <GitHubCard github={github} />}
        {gmail && "gmail".includes(wanted) && <GmailCard gmail={gmail} />}
      </div>
      <p className="mt-3 text-[12.5px] text-hint">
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
  [ConnectionSigningIn]: { words: "Signing in…", tone: "text-label", dot: "bg-label" },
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
    <Button variant="secondary" disabled={signIn.isPending} onClick={() => signIn.mutate()}>
      {label}
    </Button>
  );
  const actions = (
    <span className="flex gap-1">
      {connect("Sign in again")}
      <Button variant="ghost" disabled={signOut.isPending} onClick={() => signOut.mutate()}>
        Sign out
      </Button>
    </span>
  );
  const from = <span className="text-hint">Provided by Reef</span>;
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
            <span className="text-label">Enter this code on the GitHub page that just opened:</span>
            <span className="flex items-center gap-2.5">
              <code className="font-mono text-[22px] tracking-wider text-ink">{github.code}</code>
              <Button
                variant="secondary"
                onClick={() =>
                  navigator.clipboard.writeText(github.code ?? "").then(() => setCopied(true))
                }
              >
                {copied ? "Copied" : "Copy"}
              </Button>
            </span>
            <span className="text-label">
              Page didn't open?{" "}
              <a
                href={github.url}
                target="_blank"
                rel="noreferrer"
                className="underline underline-offset-3 hover:text-ink"
              >
                {github.url?.replace(/^https?:\/\//, "")}
              </a>
            </span>
          </>
        )}
        {github.status === ConnectionConnected && (
          <>
            <span className="flex flex-col gap-0.5">
              <span className="text-[13px] text-ink">Signed in as @{github.login}</span>
              {from}
            </span>
            {actions}
          </>
        )}
        {github.status === ConnectionNeedsAuth && (
          <>
            <span className="flex flex-col gap-0.5">
              <span className="text-[13px] text-warn">The sign-in expired</span>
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

// GmailCard signs the owner in at Google: Connect has reefd open Google's sign-in page, which sends
// the browser back to reefd, and the page's refetch sees the sign-in finish.
function GmailCard({ gmail }: { gmail: Connection }) {
  const queryClient = useQueryClient();
  const refetch = () => queryClient.invalidateQueries({ queryKey: connectionsKey });
  const signIn = useMutation({
    mutationFn: signInGmail,
    onSuccess: refetch,
  });
  const signOut = useMutation({ mutationFn: signOutGmail, onSuccess: refetch });
  const error = gmail.error ?? signIn.error?.message ?? signOut.error?.message;
  const connect = (label: string) => (
    <Button variant="secondary" disabled={signIn.isPending} onClick={() => signIn.mutate()}>
      {label}
    </Button>
  );
  const signOutButton = (
    <Button variant="ghost" disabled={signOut.isPending} onClick={() => signOut.mutate()}>
      Sign out
    </Button>
  );
  return (
    <ConnectionCard
      name="Gmail"
      logo={<GmailLogo size={24} />}
      reads="Email: search and read"
      from="Provided by Reef"
    >
      <span className="flex flex-wrap items-center justify-end gap-x-2 gap-y-1.5 text-[12.5px] leading-snug">
        {gmail.status === ConnectionUnavailable && (
          <span className="text-muted">Gmail isn't set up in this build.</span>
        )}
        {gmail.status === ConnectionSigningIn && (
          <span className="text-label">
            Finish signing in in your browser…{" "}
            <a
              href={gmail.url}
              target="_blank"
              rel="noreferrer"
              className="underline underline-offset-3 hover:text-ink"
            >
              Open the sign-in page
            </a>
          </span>
        )}
        {gmail.status === ConnectionConnected && (
          <>
            <span className="text-ok">Signed in as {gmail.login}</span>
            {gmail.expires && (
              <span className="whitespace-nowrap text-label">{expiry(gmail.expires)}</span>
            )}
            {connect("Sign in again")}
            {signOutButton}
          </>
        )}
        {gmail.status === ConnectionNeedsAuth && (
          <>
            <span className="text-warn">The sign-in expired</span>
            {connect("Sign in again")}
            {signOutButton}
          </>
        )}
        {(gmail.status === ConnectionMissing || gmail.status === ConnectionFailed) &&
          connect("Connect Gmail")}
        {error && (
          <span role="alert" className="basis-full text-del">
            {error}
          </span>
        )}
      </span>
    </ConnectionCard>
  );
}
