import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { TidyFailed, TidyOK } from "@/api.gen";
import { Button } from "@/components/button";
import { NotLoaded } from "@/components/empty";
import { Icon } from "@/components/icons";
import { MemoryFileDialog } from "@/components/memory-file-dialog";
import { getSharedFile, getSharedMemory, RequestError, setSharedFile } from "@/lib/api-client";
import { Page, rows, Section, sub } from "@/modules/settings/components/page";
import { when } from "@/utils/time";

const sharedKey = ["shared-memory"];
const item = "flex min-h-14 items-center gap-3 py-1.5";

// SharedFileDialog opens me.md or people.md to edit, as Settings › Shared memory does.
export function SharedFileDialog({ name, onClose }: { name: string; onClose: () => void }) {
  const queryClient = useQueryClient();
  const [changed, setChanged] = useState(false);
  const { data, error, isFetching, refetch } = useQuery({
    queryKey: [...sharedKey, name],
    queryFn: () => getSharedFile(name),
    gcTime: 0,
    staleTime: Number.POSITIVE_INFINITY,
  });
  const save = async (text: string) => {
    try {
      await setSharedFile({ name, text, hash: data?.hash ?? "" });
    } catch (e) {
      if (e instanceof RequestError && e.status === 409) {
        setChanged(true);
        throw new RequestError(`${name} changed since you opened it`, 409);
      }
      throw e;
    }
    await queryClient.invalidateQueries({ queryKey: sharedKey });
  };
  const reload = async () => {
    setChanged(false);
    return (await refetch()).data?.text;
  };
  return (
    <MemoryFileDialog
      name={name}
      file={data}
      error={error}
      onRetry={refetch}
      trying={isFetching}
      onSave={save}
      onReload={changed ? reload : undefined}
      onClose={onClose}
    />
  );
}

// me.md and people.md, which every bot reads, opened in the Memory tab's dialog to edit; and the
// nightly tidy.
export function SharedMemory() {
  const { data, error, refetch, isFetching } = useQuery({
    queryKey: sharedKey,
    queryFn: getSharedMemory,
  });
  const [open, setOpen] = useState<string>();
  const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;
  const lastRan = Math.max(
    0,
    ...(data?.tidies ?? []).filter((t) => t.state === TidyOK).map((t) => t.at),
  );
  return (
    <Page title="Shared memory" lead="What every bot knows about you and the people around you.">
      {error && !data && (
        <NotLoaded what="shared memory" error={error} busy={isFetching} onRetry={() => refetch()} />
      )}
      {data && (
        <>
          <Section label="Files">
            <div className={rows}>
              {data.files.map((f) => (
                <div key={f.name} className={item}>
                  <Icon name="file" size={17} className="mx-0.5 text-ink-2" />
                  <span className="flex min-w-0 flex-1 flex-col leading-snug">
                    <span className="font-mono text-13">{f.name}</span>
                    <span className={`truncate ${sub}`}>
                      {[f.about, `${f.lines} ${f.lines === 1 ? "line" : "lines"}`]
                        .filter(Boolean)
                        .join(" · ")}
                    </span>
                  </span>
                  <Button
                    aria-label={`Edit ${f.name}`}
                    variant="ghost"
                    className="h-7!"
                    onClick={() => setOpen(f.name)}
                  >
                    <Icon name="pencil" size={14} />
                    Edit
                  </Button>
                </div>
              ))}
            </div>
          </Section>
          <Section label="Upkeep">
            <div className={item}>
              <Icon name="clock" size={17} className="mx-0.5 text-ink-2" />
              <span className="flex min-w-0 flex-1 flex-col leading-snug">
                <span>Daily tidy</span>
                <span className={sub}>
                  Every night at {data.tidyAt.replace(/^0/, "")}
                  {lastRan
                    ? ` · last ran ${when(lastRan, zone)}`
                    : data.tidies.length === 0 && " · Not run yet"}
                </span>
                {data.tidies
                  .filter((t) => t.state === TidyFailed)
                  .map((t) => (
                    <span key={`${t.bot}-${t.at}`} className="text-xs text-del">
                      {t.bot}'s last tidy failed: {t.error}
                    </span>
                  ))}
              </span>
            </div>
          </Section>
        </>
      )}
      {open && <SharedFileDialog name={open} onClose={() => setOpen(undefined)} />}
    </Page>
  );
}
