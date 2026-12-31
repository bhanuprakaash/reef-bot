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
import { Button, link } from "@/components/button";
import { ConnectionList, ConnectionRow } from "@/components/connection-row";
import { Empty } from "@/components/empty";
import { Field } from "@/components/field";
import { Icon } from "@/components/icons";
import { GitHubLogo, SlackLogo } from "@/components/logos";
import { MoreMenu } from "@/components/more-menu";
import { connectionsKey } from "@/components/slack-status";
import { fieldBox, TextField } from "@/components/text-field";
import {
  getConnections,
  rule,
  signInGitHub,
  signInSlack,
  signOutGitHub,
  signOutSlack,
} from "@/lib/api-client";
import { Page } from "@/modules/settings/components/page";

const providers = [
  {
    id: "slack",
    name: "Slack",
    logo: <SlackLogo size={20} />,
    reads: "Channels, DMs, threads",
    signedIn: (team?: string) => `Signed in to ${team}`,
    signingIn: "Finish in your browser",
    signIn: signInSlack,
    signOut: signOutSlack,
  },
  {
    id: "github",
    name: "GitHub",
    logo: <GitHubLogo size={20} />,
    reads: "Repos, PRs, issues, CI",
    signedIn: (login?: string) => `Signed in as @${login}`,
    signingIn: "Signing in…",
    signIn: signInGitHub,
    signOut: signOutGitHub,
  },
];

// What bots can read, as a list that more connections join. Reef signs in to each and keeps its
// token.
export function Connections() {
  const [search, setSearch] = useState("");
  // While a sign-in waits on the owner the page asks each second whether it has finished.
  const { data, error } = useQuery({
    queryKey: connectionsKey,
    queryFn: getConnections,
    refetchInterval: (query) =>
      query.state.data?.some((c) => c.status === ConnectionSigningIn) ? 1000 : false,
  });
  const problems = error ? [error.message] : (data ?? []).flatMap((c) => c.error || []);
  const wanted = search.trim().toLowerCase();
  const shown = providers.filter((p) => p.id.includes(wanted));
  return (
    <Page title="Connections">
      <div className={`${fieldBox} mt-3 flex h-10 items-center gap-2 px-3 text-ink-2`}>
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
      {shown.length === 0 && (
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
        {shown.map((p) => {
          const connection = data?.find((c) => c.name === p.id);
          // Remounted as it connects: what the row held of the sign-in, a refused id too, is done with.
          if (connection)
            return (
              <ProvidedRow
                key={`${p.id} ${connection.status === ConnectionConnected}`}
                provider={p}
                connection={connection}
              />
            );
          return (
            !data && (
              <ConnectionRow
                key={p.id}
                name={p.name}
                logo={p.logo}
                reads={p.reads}
                state={error ? "Couldn't check" : "Checking…"}
                tone={error ? "text-del" : undefined}
              />
            )
          );
        })}
      </ConnectionList>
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

const states: Record<string, { words: string; tone: string }> = {
  [ConnectionNeedsAuth]: { words: "The sign-in expired", tone: "text-warn" },
  [ConnectionMissing]: { words: "Not signed in", tone: "text-ink-2" },
};

// ProvidedRow signs the owner in and out. reefd opens the page that takes the sign-in, and the
// page's refetch sees it finish. GitHub's also has a code to enter there, shown under the row, and
// Slack's first takes the Client ID of the owner's Slack app there.
function ProvidedRow({
  provider,
  connection,
}: {
  provider: (typeof providers)[number];
  connection: Connection;
}) {
  const { name } = provider;
  const queryClient = useQueryClient();
  const refetch = () => queryClient.invalidateQueries({ queryKey: connectionsKey });
  const signIn = useMutation({
    mutationFn: (clientId: string | undefined) => provider.signIn(clientId),
    onSuccess: refetch,
  });
  const signOut = useMutation({ mutationFn: provider.signOut, onSuccess: refetch });
  const { status, login, code, url = "" } = connection;
  const connected = status === ConnectionConnected;
  const expired = status === ConnectionNeedsAuth;
  const signingIn = status === ConnectionSigningIn;
  const [settingUp, setSettingUp] = useState(false);
  const setup = settingUp || (provider.id === "slack" && signingIn && !login);
  const state = connected
    ? { words: provider.signedIn(login), tone: "text-ok" }
    : signingIn
      ? { words: provider.signingIn, tone: "text-ink-2" }
      : status === ConnectionFailed
        ? { words: `Couldn't check ${name}`, tone: "text-del" }
        : states[status];
  const error = rule(signIn.error) ?? signIn.error?.message ?? signOut.error?.message;
  const signOutItem = {
    label: "Sign out",
    disabled: signOut.isPending,
    onSelect: () => signOut.mutate(),
  };
  const again = {
    label: "Sign in again",
    disabled: signIn.isPending,
    onSelect: () => signIn.mutate(undefined),
  };
  return (
    <ConnectionRow
      name={name}
      logo={provider.logo}
      reads={provider.reads}
      state={state?.words}
      tone={state?.tone}
      below={
        signingIn && code ? (
          <DeviceCode code={code} url={url} />
        ) : (
          (setup || error) && (
            <div className="flex flex-col gap-3">
              {setup && (
                <SlackSetup
                  createUrl={status === ConnectionMissing ? url : undefined}
                  busy={signIn.isPending}
                  onConnect={(clientId) => signIn.mutate(clientId)}
                />
              )}
              {error && (
                <p role="alert" className="text-xs text-del">
                  {error}
                </p>
              )}
            </div>
          )
        )
      }
    >
      {signingIn && !code && (
        <a href={url} target="_blank" rel="noreferrer" className={`${link} text-xs`}>
          Page didn't open?
        </a>
      )}
      {!connected && !signingIn && !setup && (
        <Button
          variant="secondary"
          className="h-7!"
          busy={signIn.isPending}
          onClick={() => {
            if (provider.id === "slack" && status === ConnectionMissing) setSettingUp(true);
            else signIn.mutate(undefined);
          }}
        >
          {expired ? "Sign in again" : `Connect ${name}`}
        </Button>
      )}
      {(connected || expired || (signingIn && login)) && (
        <MoreMenu
          label={`More for ${name}`}
          items={connected ? [again, signOutItem] : [signOutItem]}
        />
      )}
    </ConnectionRow>
  );
}

// SlackSetup is what the owner does at Slack before the first sign-in: Reef has no Slack app of its
// own. createUrl is Slack's page that creates one, absent once a sign-in is under way.
function SlackSetup({
  createUrl,
  busy,
  onConnect,
}: {
  createUrl?: string;
  busy: boolean;
  onConnect: (clientId: string) => void;
}) {
  const [clientId, setClientId] = useState("");
  const create = "Create your Slack app";
  return (
    <form
      className="flex flex-col gap-2 text-xs text-ink-2"
      onSubmit={(e) => {
        e.preventDefault();
        onConnect(clientId);
      }}
    >
      <p>
        1.{" "}
        {createUrl ? (
          <a href={createUrl} target="_blank" rel="noreferrer" className={link}>
            {create}
          </a>
        ) : (
          create
        )}
        : pick your workspace, then press Create.
      </p>
      <p>2. Paste its Client ID, from Basic Information › App Credentials.</p>
      <div className="flex items-end gap-2">
        <div className="min-w-0 flex-1">
          <Field label="Client ID">
            {(id) => (
              <TextField
                id={id}
                size="sm"
                autoComplete="off"
                spellCheck={false}
                value={clientId}
                onChange={(e) => setClientId(e.target.value)}
              />
            )}
          </Field>
        </div>
        <Button type="submit" busy={busy} disabled={!clientId.trim()}>
          Connect
        </Button>
      </div>
      <p>Never paste the Client Secret: Reef doesn't need it.</p>
    </form>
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
