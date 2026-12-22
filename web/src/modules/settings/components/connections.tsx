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
import { ConnectionList, ConnectionRow } from "@/components/connection-row";
import { Empty } from "@/components/empty";
import { Icon } from "@/components/icons";
import { GitHubLogo, SlackLogo } from "@/components/logos";
import { MoreMenu } from "@/components/more-menu";
import { connectionsKey } from "@/components/slack-status";
import { fieldBox, TextField } from "@/components/text-field";
import { getConnections, refreshConnections, signInGitHub, signOutGitHub } from "@/lib/api-client";
import { Page } from "@/modules/settings/components/page";

// The row says what to do in Claude Code; a bot's profile points here instead.
const states: Record<string, { words: string; tone: string }> = {
  [ConnectionConnected]: { words: "Connected", tone: "text-ok" },
  [ConnectionNeedsAuth]: { words: "Sign in again in Claude Code (/mcp)", tone: "text-warn" },
  [ConnectionMissing]: { words: "Not set up in Claude Code", tone: "text-ink-2" },
  [ConnectionFailed]: { words: "Couldn't reach Slack", tone: "text-del" },
};

// What bots can read, as a list that more connections join. Slack is borrowed from Claude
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
  // A check that failed says nothing of either; one that came back may give a reason for each.
  const failed = (check.error ?? error)?.message;
  const problems = failed ? [failed] : [slack?.error, github?.error].filter((p) => p);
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
      <ConnectionList>
        {shown && (
          <ConnectionRow
            name="Slack"
            logo={<SlackLogo size={20} />}
            reads="Channels, DMs, threads"
            state={checking ? "Checking…" : state ? state.words : "Couldn't check"}
            tone={checking ? "text-ink-2" : state ? state.tone : "text-del"}
            from="Borrowed from Claude"
          >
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
          </ConnectionRow>
        )}
        {github && "github".includes(wanted) && <GitHubRow github={github} />}
        {!data && !error && "github".includes(wanted) && (
          <ConnectionRow
            name="GitHub"
            logo={<GitHubLogo size={20} />}
            reads="Repos, PRs, issues, CI"
            state="Checking…"
            from="Provided by Reef"
          />
        )}
      </ConnectionList>
      <p className="mt-3 text-xs text-ink-3">
        Borrowed connections sign in through Claude; Reef never holds their keys. Reef signs in to
        provided ones itself and keeps their token in your Mac's keychain.
      </p>
      {problems.length > 0 && (
        <div role="alert" className="mt-2 flex flex-col gap-1 text-xs text-del">
          {problems.map((p) => (
            <p key={p}>{p}</p>
          ))}
        </div>
      )}
    </Page>
  );
}

const githubStates: Record<string, { words: string; tone: string }> = {
  [ConnectionSigningIn]: { words: "Signing in…", tone: "text-ink-2" },
  [ConnectionNeedsAuth]: { words: "The sign-in expired", tone: "text-warn" },
  [ConnectionMissing]: { words: "Not signed in", tone: "text-ink-2" },
  [ConnectionFailed]: { words: "Couldn't check GitHub", tone: "text-del" },
};

// GitHubRow signs the owner in with GitHub's device code: Connect opens the code and the page that
// takes it under the row (reefd opens that page), and the page's refetch sees the sign-in finish.
function GitHubRow({ github }: { github: Connection }) {
  const queryClient = useQueryClient();
  const refetch = () => queryClient.invalidateQueries({ queryKey: connectionsKey });
  const signIn = useMutation({ mutationFn: signInGitHub, onSuccess: refetch });
  const signOut = useMutation({ mutationFn: signOutGitHub, onSuccess: refetch });
  const connected = github.status === ConnectionConnected;
  const expired = github.status === ConnectionNeedsAuth;
  const signingIn = github.status === ConnectionSigningIn;
  const state = githubStates[github.status];
  const error = signIn.error?.message ?? signOut.error?.message;
  const signOutItem = {
    label: "Sign out",
    disabled: signOut.isPending,
    onSelect: () => signOut.mutate(),
  };
  const again = {
    label: "Sign in again",
    disabled: signIn.isPending,
    onSelect: () => signIn.mutate(),
  };
  return (
    <ConnectionRow
      name="GitHub"
      logo={<GitHubLogo size={20} />}
      reads="Repos, PRs, issues, CI"
      state={connected ? `Signed in as @${github.login}` : state?.words}
      tone={connected ? "text-ok" : state?.tone}
      from="Provided by Reef"
      below={
        signingIn ? (
          <DeviceCode code={github.code ?? ""} url={github.url ?? ""} />
        ) : (
          error && (
            <p role="alert" className="text-xs text-del">
              {error}
            </p>
          )
        )
      }
    >
      {!connected && !signingIn && (
        <Button
          variant="secondary"
          className="h-7!"
          busy={signIn.isPending}
          onClick={() => signIn.mutate()}
        >
          {expired ? "Sign in again" : "Connect GitHub"}
        </Button>
      )}
      {(connected || expired) && (
        <MoreMenu
          label="More for GitHub"
          items={connected ? [again, signOutItem] : [signOutItem]}
        />
      )}
    </ConnectionRow>
  );
}

function DeviceCode({ code, url }: { code: string; url: string }) {
  const [copied, setCopied] = useState(false);
  return (
    <div className="flex items-center gap-4">
      <span className="flex min-w-0 flex-1 flex-col gap-0.5 text-xs text-ink-2">
        <span>Enter this code on the GitHub page that just opened.</span>
        <span className="truncate">
          Page didn't open?{" "}
          <a href={url} target="_blank" rel="noreferrer" className={link}>
            {url.replace(/^https?:\/\//, "")}
          </a>
        </span>
      </span>
      <code className="flex-none font-mono text-xl tracking-wider text-ink">{code}</code>
      <Button
        variant="secondary"
        className="h-7!"
        onClick={() => navigator.clipboard.writeText(code).then(() => setCopied(true))}
      >
        {copied ? "Copied" : "Copy"}
      </Button>
    </div>
  );
}
