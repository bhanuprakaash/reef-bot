import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import type { Bot, MemoryFile } from "@/api.gen";
import { MemoryFileDialog } from "@/components/memory-file-dialog";
import { getMemoryFile } from "@/lib/api-client";
import { EmptyRow, ListRow, SectionHead } from "@/modules/bots/components/profile-parts";

// BotFileDialog opens one of the bot's memory files read-only.
export function BotFileDialog({
  bot,
  name,
  onClose,
}: {
  bot: Bot;
  name: string;
  onClose: () => void;
}) {
  const { data, error, isFetching, refetch } = useQuery({
    queryKey: ["memory", bot.id, name],
    queryFn: () => getMemoryFile(bot.id, name),
    gcTime: 0,
  });
  return (
    <MemoryFileDialog
      name={name}
      owner={bot.name}
      file={data}
      error={error}
      onRetry={refetch}
      trying={isFetching}
      onClose={onClose}
    />
  );
}

// ProfileMemory lists the bot's own files; each opens read-only, since the bot keeps them.
export function ProfileMemory({ bot, files }: { bot: Bot; files: MemoryFile[] }) {
  const [file, setFile] = useState<string>();
  return (
    <>
      {files.length === 0 ? (
        <div className="mt-5">
          <EmptyRow icon="file">No memory files yet. {bot.name} writes them as it learns.</EmptyRow>
        </div>
      ) : (
        <>
          <SectionHead title={`${files.length} ${files.length === 1 ? "file" : "files"}`} />
          <div className="divide-y divide-line">
            {files.map((f) => (
              <ListRow
                key={f.name}
                icon="file"
                name={f.name}
                detail={[f.about, `${f.lines} ${f.lines === 1 ? "line" : "lines"}`]
                  .filter(Boolean)
                  .join(" · ")}
                onOpen={() => setFile(f.name)}
              />
            ))}
          </div>
          <p className="mt-3 text-xs text-ink-3">
            me.md and people.md are shared by every bot, in Settings.
          </p>
        </>
      )}
      {file && <BotFileDialog bot={bot} name={file} onClose={() => setFile(undefined)} />}
    </>
  );
}
