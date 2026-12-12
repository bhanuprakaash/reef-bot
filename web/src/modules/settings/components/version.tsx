import { useMutation } from "@tanstack/react-query";
import { relaunch } from "@tauri-apps/plugin-process";
import { useState } from "react";
import type { Busy } from "@/api.gen";
import { primaryButton, secondaryButton } from "@/components/button";
import { DialogFooter, DialogHeader } from "@/components/dialog-parts";
import { Modal } from "@/components/modal";
import { getBusy } from "@/lib/api-client";
import { inApp } from "@/lib/tauri";
import { useUpdate } from "@/lib/updater";
import { Row, sub } from "@/modules/settings/components/page";
import { when } from "@/utils/time";

const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;

const count = (n: number, noun: string) => (n === 0 ? [] : [`${n} ${noun}${n === 1 ? "" : "s"}`]);

// The app's version. In the app it also says whether a newer one is ready, and installs it.
export function VersionRow() {
  const update = useUpdate();
  const [stopping, setStopping] = useState<Busy>();
  const install = useMutation({
    mutationFn: async () => {
      await update.data?.downloadAndInstall();
      await relaunch();
    },
  });
  // Install asks first when work is running, since the relaunch stops it.
  const ask = useMutation({
    mutationFn: getBusy,
    onSuccess: (busy) => (busy.runs + busy.jobs > 0 ? setStopping(busy) : install.mutate()),
  });
  const version = <span>Reef {__REEF_VERSION__}</span>;
  if (!inApp) return <Row label="Version">{version}</Row>;

  const checkNow = (
    <button
      type="button"
      className={secondaryButton}
      disabled={update.isFetching}
      onClick={() => update.refetch()}
    >
      Check now
    </button>
  );
  let text: string | undefined;
  let action = checkNow;
  if (install.isPending) {
    text = "Downloading…";
    action = (
      <button type="button" className={secondaryButton} disabled>
        Install
      </button>
    );
  } else if (update.isError) {
    text = `Couldn't check: ${update.error}`;
  } else if (update.data) {
    text = install.isError
      ? `Couldn't install: ${install.error}`
      : `Reef ${update.data.version} is ready`;
    action = (
      <button
        type="button"
        className={secondaryButton}
        disabled={ask.isPending}
        onClick={() => ask.mutate()}
      >
        Install
      </button>
    );
  } else if (update.data === null) {
    text = `Up to date · checked ${when(update.dataUpdatedAt, zone)}`;
  }
  return (
    <Row label="Version" action={action}>
      {version}
      {text && <span className={`${sub} truncate`}>{text}</span>}
      {ask.error && (
        <span role="alert" className="text-[12.5px] text-danger">
          {ask.error.message}
        </span>
      )}
      {stopping && (
        <Modal
          label="Install update"
          onClose={() => setStopping(undefined)}
          className="max-w-100 p-0!"
        >
          <div className="flex min-w-0 flex-1 flex-col">
            <DialogHeader title="Install update" onClose={() => setStopping(undefined)} />
            <p className="px-5 py-4 text-sm">
              {[...count(stopping.jobs, "job"), ...count(stopping.runs, "run")].join(" and ")} will
              stop
            </p>
            <DialogFooter className="justify-end">
              <button
                type="button"
                className={secondaryButton}
                onClick={() => setStopping(undefined)}
              >
                Cancel
              </button>
              <button
                type="button"
                className={primaryButton}
                onClick={() => {
                  setStopping(undefined);
                  install.mutate();
                }}
              >
                Install
              </button>
            </DialogFooter>
          </div>
        </Modal>
      )}
    </Row>
  );
}
