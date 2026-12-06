import { useState } from "react";
import type { MemoryText } from "@/api.gen";
import { Modal } from "@/components/modal";
import { outlineButton, solidButton } from "@/components/settings-ui";

const textClass =
  "max-h-130 min-h-20 overflow-auto rounded-[14px] border border-composer-line bg-field px-4 py-3.5 font-mono text-[12.5px] leading-[1.7] whitespace-pre-wrap text-ink/85";

// A memory file in a dialog. With onSave it is the owner's to edit: Save writes the text as it is
// in the box. Without, it is read-only and says who keeps it.
export function MemoryFileDialog({
  name,
  file,
  error,
  onSave,
  onClose,
}: {
  name: string;
  file?: MemoryText;
  error?: Error | null;
  onSave?: (text: string) => Promise<unknown>;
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
          file && <Editor key={file.text} file={file} onSave={onSave} onClose={onClose} />
        ) : (
          <>
            <pre className={textClass}>{file?.text}</pre>
            <span className="text-xs text-label">
              The bot keeps this file. Tell it in chat to change something.
            </span>
            <div className="flex justify-end">
              <button type="button" className={solidButton} onClick={onClose}>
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
  onClose,
}: {
  file: MemoryText;
  onSave: (text: string) => Promise<unknown>;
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
        <button type="button" className={outlineButton} onClick={onClose}>
          Cancel
        </button>
        <button type="button" className={solidButton} disabled={saving} onClick={save}>
          Save
        </button>
      </div>
    </>
  );
}
