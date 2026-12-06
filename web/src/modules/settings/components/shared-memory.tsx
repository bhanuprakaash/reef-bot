import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { MemoryFileDialog } from "@/components/memory-file-dialog";
import { outlineButton } from "@/components/settings-ui";
import { getSharedFile, getSharedMemory, RequestError, setSharedFile } from "@/lib/api-client";
import { box, Page, RowText, row } from "@/modules/settings/components/page";
import { when } from "@/utils/time";

const sharedKey = ["shared-memory"];

function FileDialog({ name, onClose }: { name: string; onClose: () => void }) {
  const queryClient = useQueryClient();
  const [changed, setChanged] = useState(false);
  const { data, error, refetch } = useQuery({
    queryKey: [...sharedKey, name],
    queryFn: () => getSharedFile(name),
    gcTime: 0,
    staleTime: Number.POSITIVE_INFINITY,
  });
  const save = async (text: string) => {
    try {
      await setSharedFile({ name, text, hash: data?.hash ?? "" });
    } catch (e) {
      if (e instanceof RequestError && e.status === 409) setChanged(true);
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
      onSave={save}
      onReload={changed ? reload : undefined}
      onClose={onClose}
    />
  );
}

// me.md and people.md, which every bot reads, opened in the Memory tab's dialog to edit; and the
// nightly tidy.
export function SharedMemory() {
  const { data } = useQuery({ queryKey: sharedKey, queryFn: getSharedMemory });
  const [open, setOpen] = useState<string>();
  const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;
  return (
    <Page title="Shared memory" lead="What every bot knows about you and the people around you.">
      {data && (
        <>
          <div className={box}>
            {data.files.map((f) => (
              <div key={f.name} className={row}>
                <RowText
                  title={<span className="font-mono text-[13px]">{f.name}</span>}
                  detail={[f.about, `${f.lines} ${f.lines === 1 ? "line" : "lines"}`]
                    .filter(Boolean)
                    .join(" · ")}
                />
                <button
                  type="button"
                  aria-label={`Edit ${f.name}`}
                  className={outlineButton}
                  onClick={() => setOpen(f.name)}
                >
                  Edit
                </button>
              </div>
            ))}
          </div>
          <div className={box}>
            <div className={row}>
              <RowText
                title="Daily tidy"
                detail={`${data.tidyAt} · ${data.tidyLast ? `last ran ${when(data.tidyLast, zone)}` : "Not run yet"}`}
              />
            </div>
          </div>
        </>
      )}
      {open && <FileDialog name={open} onClose={() => setOpen(undefined)} />}
    </Page>
  );
}
