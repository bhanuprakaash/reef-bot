import { useQuery } from "@tanstack/react-query";
import { Link, useSearchParams } from "react-router";
import type { ArtifactDetail, Bot } from "@/api.gen";
import { ghostButton } from "@/components/button";
import { Icon } from "@/components/icons";
import { getArtifact } from "@/lib/api-client";
import { DeleteArtifact } from "@/modules/artifacts/components/delete-artifact";
import { ShowInFinder } from "@/modules/artifacts/components/show-in-finder";
import { Viewer } from "@/modules/artifacts/components/viewer";
import { artifactsTab, kindIcon, kindLabel } from "@/utils/artifact";
import { past } from "@/utils/time";

// The page holds the app's height: its header and History stay put, and the content scrolls
// inside its own box (an HTML page inside its frame).
function Header({ bot, artifact }: { bot: Bot; artifact: ArtifactDetail }) {
  const { kind, job, history } = artifact;
  return (
    <header className="flex flex-none items-center gap-3.5 px-6 pb-4">
      <span className="flex size-11 flex-none items-center justify-center rounded-xl bg-card text-muted">
        <Icon name={kindIcon(kind)} size={20} />
      </span>
      <div className="flex min-w-0 flex-1 flex-col leading-snug">
        <h1 className="truncate text-xl font-medium">{artifact.name}</h1>
        <p className="truncate text-[12.5px] text-label">
          {[
            kindLabel(kind),
            job && `made by job ${job}`,
            `created ${past(artifact.created, bot.timezone)}`,
            `updated ${past(artifact.updated, bot.timezone)}`,
            `${history.length} ${history.length === 1 ? "version" : "versions"}`,
          ]
            .filter(Boolean)
            .join(" · ")}
        </p>
      </div>
      {kind !== "file" && (
        <div className="flex flex-col items-end gap-1">
          <ShowInFinder botId={bot.id} name={artifact.name} />
        </div>
      )}
      <DeleteArtifact botId={bot.id} name={artifact.name} />
    </header>
  );
}

// History lists the changes, newest first; each opens as it was, the newest as it is now.
function History({
  artifact,
  version,
  timezone,
}: {
  artifact: ArtifactDetail;
  version?: string;
  timezone: string;
}) {
  return (
    <aside aria-label="History" className="w-56 flex-none overflow-y-auto">
      <h2 className="px-2 pb-1.5 text-[12.5px] font-medium text-label">History</h2>
      <ul className="flex flex-col">
        {artifact.history.map((h, i) => (
          <li key={h.version}>
            <Link
              to={{ search: i === 0 ? "" : `?version=${h.version}` }}
              aria-current={(version ?? artifact.history[0].version) === h.version}
              className="motion-state flex flex-col rounded-lg px-2 py-1.5 leading-snug hover:bg-field aria-[current=true]:bg-selected"
            >
              <span className="truncate text-[13px]">{h.change}</span>
              <span className="text-xs text-label">{past(h.at, timezone)}</span>
            </Link>
          </li>
        ))}
      </ul>
      {artifact.history.length === 0 && (
        <p className="px-2 text-[12.5px] text-hint">No changes kept yet.</p>
      )}
    </aside>
  );
}

// ArtifactPage is one artifact beside the sidebar, like the profile. Back returns to the bot's
// Artifacts tab. ?version=<id> is an older version, read-only.
export function ArtifactPage({ bot, name }: { bot: Bot; name: string }) {
  const [params] = useSearchParams();
  const { data: artifact, error } = useQuery({
    queryKey: ["artifact", bot.id, name],
    queryFn: () => getArtifact(bot.id, name),
    gcTime: 0,
  });
  const older = artifact?.history.findIndex((h) => h.version === params.get("version")) ?? -1;
  const version = older > 0 ? (params.get("version") ?? undefined) : undefined;
  const sealed = artifact?.kind === "html";
  const frame = sealed || artifact?.kind === "pdf";
  return (
    <section aria-label={name} className="flex min-h-0 min-w-0 flex-1 flex-col">
      <div data-tauri-drag-region className="flex h-13 flex-none items-center px-6">
        <Link
          to={artifactsTab(bot.id)}
          aria-label="Back to artifacts"
          className={`${ghostButton} -ml-2 pr-2.5 pl-1`}
        >
          <Icon name="chevronLeft" />
          {bot.name} · Artifacts
        </Link>
      </div>
      {error && (
        <p role="alert" className="px-6 text-[13px] text-del">
          Couldn't open {name}. It may be gone.
        </p>
      )}
      {artifact && (
        <>
          <Header bot={bot} artifact={artifact} />
          <div className="flex min-h-0 flex-1 gap-4 px-6">
            <div className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden rounded-xl border border-line bg-card">
              {version && (
                <div
                  role="status"
                  className="flex h-10 flex-none items-center gap-2.5 border-b border-line px-4 text-[12.5px]"
                >
                  <Icon name="clock" size={14} />
                  <span className="font-medium">Older version · read only</span>
                  <span className="min-w-0 flex-1 truncate text-label">
                    {artifact.history[older].change} ·{" "}
                    {past(artifact.history[older].at, bot.timezone)}
                  </span>
                  <Link to={{ search: "" }} className="motion-state text-muted hover:text-ink">
                    Back to latest
                  </Link>
                </div>
              )}
              <div
                className={`min-h-0 flex-1 ${frame ? "overflow-hidden" : "overflow-y-auto p-6"} ${artifact.kind === "svg" ? "bg-white" : ""}`}
              >
                <Viewer botId={bot.id} artifact={artifact} version={version} />
              </div>
            </div>
            <History artifact={artifact} version={version} timezone={bot.timezone} />
          </div>
          <p className="flex-none px-6 pt-3 pb-5 text-[12.5px] text-hint">
            {sealed && "Runs sealed: no network, no Reef, no cookies. "}
            {bot.name} keeps this. Ask it in the chat to change it.
          </p>
        </>
      )}
    </section>
  );
}
