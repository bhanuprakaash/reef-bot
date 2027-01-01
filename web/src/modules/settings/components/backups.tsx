import { useMutation, useQuery } from "@tanstack/react-query";
import { useState } from "react";
import type { Backup, Busy } from "@/api.gen";
import { Button } from "@/components/button";
import { DialogFooter, DialogHeader } from "@/components/dialog-parts";
import { NotLoaded } from "@/components/empty";
import { Modal } from "@/components/modal";
import { Lines, Placeholder } from "@/components/placeholder";
import { getBackups, getBusy, type RequestError, restoreBackup, said } from "@/lib/api-client";
import { Page, Row, rows, sub } from "@/modules/settings/components/page";
import { willStop } from "@/modules/settings/components/version";
import { past } from "@/utils/time";

const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;

// The copies of the data folder, each of which can be restored.
export function Backups() {
  const { data, error, refetch, isFetching } = useQuery({
    queryKey: ["backups"],
    queryFn: getBackups,
    gcTime: 0,
  });
  const [asking, setAsking] = useState<{ copy: Backup; busy: Busy }>();
  // Restore asks first, and says what work the restart stops.
  const ask = useMutation({
    mutationFn: async (copy: Backup) => ({ copy, busy: await getBusy() }),
    onSuccess: setAsking,
  });
  // Once it is taken, Reef restarts and the app loads this window again.
  const restore = useMutation({ mutationFn: (copy: Backup) => restoreBackup(copy.name) });
  // While the copy is staged the dialog stays, to say how it went.
  const close = () => {
    if (!restore.isPending) setAsking(undefined);
  };
  return (
    <Page title="Backups">
      <p className="mt-3 text-13 text-ink-2">
        Reef copies everything it keeps once a day, and keeps the last 7.
      </p>
      {data?.failed && (
        <p role="alert" className="mt-2 text-13 text-del">
          {data.failed}
        </p>
      )}
      {error && !data && (
        <NotLoaded what="backups" error={error} busy={isFetching} onRetry={() => refetch()} />
      )}
      {!data && !error && (
        <Placeholder label="Loading backups" className={`mt-4 ${rows}`}>
          {["w-24", "w-20", "w-28"].map((width) => (
            <div key={width} className="flex min-h-13 items-center">
              <Lines name={width} detail="w-16" />
            </div>
          ))}
        </Placeholder>
      )}
      {data && (
        <div className={`mt-4 ${rows}`}>
          {data.copies.map((copy) => (
            <Row
              key={copy.name}
              label={past(copy.made, zone)}
              action={
                <Button
                  variant="secondary"
                  className="h-7!"
                  busy={ask.isPending && ask.variables.name === copy.name}
                  onClick={() => {
                    restore.reset();
                    ask.mutate(copy);
                  }}
                >
                  Restore
                </Button>
              }
            >
              {copy.beforeRestore && <span className={sub}>Before restoring</span>}
              {ask.error && ask.variables.name === copy.name && (
                <span role="alert" className="text-xs text-del">
                  {said(ask.error)}
                </span>
              )}
            </Row>
          ))}
        </div>
      )}
      {asking && (
        <Modal
          label="Restore backup"
          onClose={close}
          held={restore.isPending}
          className="max-w-100 p-0!"
        >
          <div className="flex min-w-0 flex-1 flex-col">
            <DialogHeader
              title="Restore backup"
              sub={past(asking.copy.made, zone)}
              onClose={close}
            />
            {restore.isSuccess ? (
              <p role="status" className="px-5 py-4 text-sm">
                Reef is restarting…
              </p>
            ) : (
              <>
                <div className="flex flex-col gap-2 px-5 py-4 text-sm">
                  <p>
                    Chats, memory, skills, artifacts and settings go back to how they were then.
                  </p>
                  <p>What you have now is set aside and listed here for 30 days.</p>
                  <p>Cards that waited then wait again, also ones you dealt with since.</p>
                  <p>Reminders and routines that came due since then run once more.</p>
                  {asking.busy.runs + asking.busy.jobs > 0 && <p>{willStop(asking.busy)}.</p>}
                  <p>Reef restarts by itself.</p>
                  {restore.error && (
                    <p role="alert" className="text-xs text-del">
                      {(restore.error as RequestError).reason || said(restore.error)}
                    </p>
                  )}
                </div>
                <DialogFooter className="justify-end">
                  <Button
                    variant="secondary"
                    className="h-7!"
                    disabled={restore.isPending}
                    onClick={close}
                  >
                    Cancel
                  </Button>
                  <Button
                    className="h-7!"
                    busy={restore.isPending}
                    onClick={() => restore.mutate(asking.copy)}
                  >
                    Restore
                  </Button>
                </DialogFooter>
              </>
            )}
          </div>
        </Modal>
      )}
    </Page>
  );
}
