import { useQuery } from "@tanstack/react-query";
import { Link, useLocation, useNavigate, useSearchParams } from "react-router";
import type { ArtifactDetail, Bot } from "@/api.gen";
import { iconButton, quiet, row, selectedRow } from "@/components/button";
import { Icon } from "@/components/icons";
import { Modal } from "@/components/modal";
import { OpenFailed } from "@/components/open-failed";
import { Block, Placeholder } from "@/components/placeholder";
import { getArtifact, missing } from "@/lib/api-client";
import { DeleteArtifact } from "@/modules/artifacts/components/delete-artifact";
import { ExportView } from "@/modules/artifacts/components/export-view";
import { noWebRTC } from "@/modules/artifacts/components/html-frame";
import { ShowInFinder } from "@/modules/artifacts/components/show-in-finder";
import { useView, Viewer } from "@/modules/artifacts/components/viewer";
import { kindIcon, kindLabel, shownName } from "@/utils/artifact";
import { past } from "@/utils/time";

function Header({
  bot,
  artifact,
  older,
  onDeleted,
}: {
  bot: Bot;
  artifact: ArtifactDetail;
  older: boolean;
  onDeleted: () => void;
}) {
  const { kind, job, history } = artifact;
  const view = useView(bot.id, artifact.name, undefined, kind === "view" && !older);
  return (
    <header className="flex flex-none items-center gap-3.5 pr-15 pb-4 pl-6">
      <span className="flex size-11 flex-none items-center justify-center rounded-xl bg-s3 text-ink-2">
        <Icon name={kindIcon(kind)} size={20} />
      </span>
      <div className="flex min-w-0 flex-1 flex-col leading-snug">
        <h1 title={artifact.name} className="truncate text-xl font-medium">
          {shownName(artifact.name)}
        </h1>
        <p className="truncate text-xs text-ink-2">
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
      {!older && view.data && !view.data.why && (
        <div className="flex flex-col items-end gap-1">
          <ExportView botId={bot.id} name={artifact.name} view={view.data} />
        </div>
      )}
      <DeleteArtifact botId={bot.id} name={artifact.name} onDeleted={onDeleted} />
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
  const { state } = useLocation();
  return (
    <aside aria-label="History" className="w-56 flex-none overflow-y-auto">
      <h2 className="px-2 pb-1.5 text-xs font-medium text-ink-2">History</h2>
      <ul className="flex flex-col">
        {artifact.history.map((h, i) => (
          <li key={h.version}>
            <Link
              to={{ search: i === 0 ? "" : `?version=${h.version}` }}
              replace
              state={state}
              aria-current={(version ?? artifact.history[0].version) === h.version}
              className={`${(version ?? artifact.history[0].version) === h.version ? selectedRow : row} flex flex-col px-2 py-1.5 leading-snug`}
            >
              <span className="truncate text-13">{shownName(h.change)}</span>
              <span className="text-xs text-ink-2">{past(h.at, timezone)}</span>
            </Link>
          </li>
        ))}
      </ul>
      {artifact.history.length === 0 && (
        <p className="px-2 text-xs text-ink-3">No changes kept yet.</p>
      )}
    </aside>
  );
}

// ArtifactDialog is one artifact over the page it was opened from, which stays as it was. Closing it
// goes back there; opened by its address alone, it closes to the chat. ?version=<id> is an older
// version, read-only.
export function ArtifactDialog({ bot, name }: { bot: Bot; name: string }) {
  const [params] = useSearchParams();
  const { state } = useLocation();
  const navigate = useNavigate();
  const {
    data: artifact,
    error,
    isFetching,
    refetch,
  } = useQuery({
    queryKey: ["artifact", bot.id, name],
    queryFn: () => getArtifact(bot.id, name),
    gcTime: 0,
  });
  const close = () => (state ? navigate(-1) : navigate(`/bots/${bot.id}`, { replace: true }));
  const older = artifact?.history.findIndex((h) => h.version === params.get("version")) ?? -1;
  const version = older > 0 ? (params.get("version") ?? undefined) : undefined;
  const sealed = artifact?.kind === "html";
  const frame = sealed || artifact?.kind === "pdf";
  return (
    <Modal
      label={shownName(name)}
      onClose={close}
      className="h-[calc(100vh-48px)] max-w-[min(1200px,calc(100vw-48px))] overflow-hidden p-0!"
    >
      <div className="flex min-h-0 min-w-0 flex-1 flex-col pt-4">
        {error && (
          <OpenFailed
            name={name}
            trying={isFetching}
            onRetry={missing(error) ? undefined : refetch}
          />
        )}
        {!artifact && !error && (
          <Placeholder
            label={`Loading ${shownName(name)}`}
            className="flex flex-col gap-3 px-6 pt-1"
          >
            <Block className="h-5 w-52" />
            <Block className="h-2.5 w-80" />
          </Placeholder>
        )}
        {artifact && (
          <>
            <Header bot={bot} artifact={artifact} older={Boolean(version)} onDeleted={close} />
            <div className="flex min-h-0 flex-1 gap-4 px-6">
              <div className="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden rounded-xl border border-line bg-s0">
                {version && (
                  <div
                    role="status"
                    className="flex h-10 flex-none items-center gap-2.5 border-b border-line px-4 text-xs"
                  >
                    <Icon name="clock" size={14} />
                    <span className="font-medium">Older version · read only</span>
                    <span className="min-w-0 flex-1 truncate text-ink-2">
                      {shownName(artifact.history[older].change)} ·{" "}
                      {past(artifact.history[older].at, bot.timezone)}
                    </span>
                    <Link to={{ search: "" }} replace state={state} className={`${quiet} text-xs`}>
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
            <p className="flex-none px-6 pt-3 pb-4 text-xs text-ink-3">
              {sealed && `Runs sealed: ${noWebRTC ? "no network, " : ""}no Reef, no cookies. `}
              {bot.name} keeps this. Ask it in the chat to change it.
            </p>
          </>
        )}
      </div>
      <button
        type="button"
        aria-label="Close"
        onClick={close}
        className={`${iconButton} absolute top-4 right-4 size-8`}
      >
        <Icon name="x" size={16} />
      </button>
    </Modal>
  );
}
