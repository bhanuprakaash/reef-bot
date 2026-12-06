import { useState } from "react";
import type { MemoryText } from "@/api.gen";
import { primaryButton, secondaryButton } from "@/components/button";
import { Modal } from "@/components/modal";

const textClass =
  "max-h-130 min-h-20 overflow-auto rounded-xl border border-composer-line bg-field px-4 py-3.5 font-mono text-[12.5px] leading-[1.7] whitespace-pre-wrap text-ink/85";

// A memory file in a dialog. With onSave it is the owner's to edit: Save writes the text as it is
// in the box. Without, it is read-only and says who keeps it. onReload, set once a save found the
// file changed, offers to put the file's new text in the box in place of the owner's.
export function MemoryFileDialog({
  name,
  file,
  error,
  onSave,
  onReload,
  onClose,
}: {
  name: string;
  file?: MemoryText;
  error?: Error | null;
  onSave?: (text: string) => Promise<unknown>;
  onReload?: () => Promise<string | undefined>;
  onClose: () => void;
}) {
  return (
    <Modal label={name} onClose={onClose} className="max-w-140">
      <div className="flex min-h-0 flex-1 flex-col gap-4">
        <div className="flex items-baseline justify-between gap-3">
          <h2 className="font-mono text-[15px]">{name}</h2>
          {!onSave && <span className="text-xs text-label">Read-only</span>}
        </div>
        {error ? (
          <p role="alert" className="text-sm text-danger">
            {error.message}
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
            <pre className={textClass}>{file?.text}</pre>
            <span className="text-xs text-label">
              The bot keeps this file. Tell it in chat to change something.
            </span>
            <div className="flex justify-end">
              <button type="button" className={primaryButton} onClick={onClose}>
                Close
              </button>
            </div>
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
      setError(e instanceof Error ? e.message : String(e));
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
      <textarea
        aria-label={file.name}
        rows={16}
        value={text}
        onChange={(e) => setText(e.target.value)}
        className={`${textClass} resize-none outline-none`}
      />
      <span className="text-xs text-label">
        Every bot reads this file. Your edit is saved as it is, with no card.
      </span>
      {error && (
        <p role="alert" className="text-sm text-danger">
          {error}
        </p>
      )}
      <div className="flex justify-end gap-2">
        {onReload && (
          <button type="button" className={secondaryButton} onClick={reload}>
            Reload
          </button>
        )}
        <button type="button" className={secondaryButton} onClick={onClose}>
          Cancel
        </button>
        <button type="button" className={primaryButton} disabled={saving} onClick={save}>
          Save
        </button>
      </div>
    </>
  );
}
