import { useInfiniteQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef } from "react";
import { Link } from "react-router";
import type { Artifact, Bot } from "@/api.gen";
import { secondaryButton } from "@/components/button";
import { Icon } from "@/components/icons";
import { getArtifacts } from "@/lib/api-client";
import { EmptyRow, SectionHead } from "@/modules/bots/components/profile-parts";
import { artifactListKey, artifactPath, kindIcon, kindLabel } from "@/utils/artifact";
import { past } from "@/utils/time";

// ProfileArtifacts is the bot's artifacts as a grid, the one changed last first; each opens its page.
// The list route pages them, 50 at a time; latest is the chat snapshot's newest, which changes when
// an artifact is made, changed or deleted: that reloads the loaded pages.
export function ProfileArtifacts({ bot, latest }: { bot: Bot; latest: Artifact[] }) {
  const queryClient = useQueryClient();
  const list = useInfiniteQuery({
    queryKey: artifactListKey(bot.id),
    queryFn: ({ pageParam }) => getArtifacts(bot.id, pageParam),
    initialPageParam: 0,
    getNextPageParam: (last, pages) => {
      const loaded = pages.reduce((n, p) => n + p.artifacts.length, 0);
      return loaded < last.total ? loaded : undefined;
    },
  });
  const now = latest.map((a) => `${a.name}:${a.updated}`).join("|");
  const seen = useRef(now);
  useEffect(() => {
    if (seen.current === now) return;
    seen.current = now;
    queryClient.invalidateQueries({ queryKey: artifactListKey(bot.id) });
  }, [now, bot.id, queryClient]);

  if (list.error)
    return (
      <p role="alert" className="mt-5 text-[13px] text-del">
        Couldn't load the artifacts. Try again.
      </p>
    );
  if (!list.data) return <SectionHead title="Artifacts" />;
  const artifacts = list.data.pages.flatMap((p) => p.artifacts);
  const total = list.data.pages.at(-1)?.total ?? 0;
  return total === 0 ? (
    <div className="mt-5">
      <EmptyRow icon="file">No artifacts yet. {bot.name} makes them as it works.</EmptyRow>
    </div>
  ) : (
    <>
      <SectionHead title={`${total} ${total === 1 ? "artifact" : "artifacts"}`} />
      <div className="grid grid-cols-2 gap-3">
        {artifacts.map((a) => (
          <Link
            key={a.name}
            to={artifactPath(bot.id, a.name)}
            className="motion-state flex min-w-0 flex-col gap-3 rounded-xl border border-line bg-card p-3.5 hover:border-tile hover:bg-field"
          >
            <span className="flex items-center gap-2 text-xs text-label">
              <Icon name={kindIcon(a.kind)} size={15} />
              {kindLabel(a.kind)}
            </span>
            <span className="flex min-w-0 flex-col leading-snug">
              <span className="truncate font-mono text-[13.5px]">{a.name}</span>
              <span className="truncate text-[12.5px] text-label">
                {past(a.updated, bot.timezone)}
              </span>
            </span>
          </Link>
        ))}
      </div>
      {list.hasNextPage && (
        <div className="mt-3 flex justify-center">
          <button
            type="button"
            className={secondaryButton}
            disabled={list.isFetchingNextPage}
            onClick={() => list.fetchNextPage()}
          >
            Show more
          </button>
        </div>
      )}
    </>
  );
}
