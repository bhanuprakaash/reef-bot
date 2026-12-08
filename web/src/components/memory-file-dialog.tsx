import { useState } from "react";
import type { MemoryText } from "@/api.gen";
import { primaryButton, secondaryButton } from "@/components/button";
import { DialogFooter, DialogHeader } from "@/components/dialog-parts";
import { Icon } from "@/components/icons";
import { Modal } from "@/components/modal";
import { said } from "@/lib/api-client";

const mono = "font-mono text-[13px] leading-[1.7] whitespace-pre-wrap";
const hint = "min-w-0 truncate text-[12.5px] text-label";

// A memory file in a dialog. With onSave it is the owner's to edit: Save writes the text as it is
// in the box. Without, it is read-only and says whose bot keeps it (owner). onReload, set once a
// save found the file changed, offers to put the file's new text in the box in place of the
// owner's.
export function MemoryFileDialog({
  name,
  owner,
  file,
  error,
  onSave,
  onReload,
  onClose,
}: {
  name: string;
  owner?: string;
  file?: MemoryText;
  error?: Error | null;
  onSave?: (text: string) => Promise<unknown>;
  onReload?: () => Promise<string | undefined>;
  onClose: () => void;
}) {
  return (
    <Modal label={name} onClose={onClose} className={`max-w-130 p-0! ${error ? "h-40" : "h-110"}`}>
      <div className="flex min-h-0 min-w-0 flex-1 flex-col">
        <DialogHeader
          title={name}
          sub={onSave ? "Shared by every bot" : `${owner} · read-only`}
          onClose={onClose}
        />
        {error ? (
          <p
            role="alert"
            className="flex flex-1 items-center justify-center gap-2 text-[13px] text-del"
          >
            <Icon name="x" size={14} />
            Couldn't open {name}. Try again.
          </p>
        ) : onSave ? (
          file && (
            <Editor
              key={file.name}
              file={file}
              onSave={onSave}
              onReload={onReload}
              onClose={onClose}
            />
          )
        ) : (
          <>
            <pre className={`min-h-0 flex-1 overflow-auto px-5 py-4 text-ink/85 ${mono}`}>
              {file?.text}
            </pre>
            <DialogFooter>
              <span className={hint}>
                The bot keeps this file. Ask it in the chat to change it.
              </span>
              <span className="flex-1" />
              <button type="button" className={secondaryButton} onClick={onClose}>
                Close
              </button>
            </DialogFooter>
          </>
        )}
      </div>
    </Modal>
  );
}

function Editor({
  file,
  onSave,
  onReload,
  onClose,
}: {
  file: MemoryText;
  onSave: (text: string) => Promise<unknown>;
  onReload?: () => Promise<string | undefined>;
  onClose: () => void;
}) {
  const [text, setText] = useState(file.text);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string>();
  async function save() {
    setSaving(true);
    try {
      await onSave(text);
      onClose();
    } catch (e) {
      setError(said(e));
      setSaving(false);
    }
  }
  async function reload() {
    const fresh = await onReload?.();
    if (fresh === undefined) return;
    setText(fresh);
    setError(undefined);
  }
  return (
    <>
      <div className="flex min-h-0 flex-1 px-5 py-3.5">
        <textarea
          aria-label={file.name}
          value={text}
          onChange={(e) => setText(e.target.value)}
          className={`motion-state w-full resize-none rounded-lg border border-segment bg-field p-3 text-ink outline-none ${mono}`}
        />
      </div>
      <DialogFooter>
        {error ? (
          <p role="alert" className={`${hint} text-del`}>
            {error}
          </p>
        ) : (
          <span className={hint}>Saved as it is, with no card.</span>
        )}
        <span className="flex-1" />
        {onReload && (
          <button type="button" className={secondaryButton} onClick={reload}>
            Reload
          </button>
        )}
        <button type="button" className={secondaryButton} onClick={onClose}>
          Cancel
        </button>
        <button
          type="button"
          className={`${primaryButton} px-3.5 font-medium`}
          disabled={saving}
          onClick={save}
        >
          Save
        </button>
      </DialogFooter>
    </>
  );
}
