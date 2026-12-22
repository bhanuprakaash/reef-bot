import { useInfiniteQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef } from "react";
import { Link } from "react-router";
import type { Artifact, Bot } from "@/api.gen";
import { Button, secondaryButton } from "@/components/button";
import { Empty, NotLoaded } from "@/components/empty";
import { Icon } from "@/components/icons";
import { Block, Lines, Placeholder } from "@/components/placeholder";
import { getArtifacts } from "@/lib/api-client";
import { SectionHead } from "@/modules/bots/components/profile-parts";
import { artifactListKey, artifactPath, fromProfile, kindIcon, kindLabel } from "@/utils/artifact";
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
      <NotLoaded
        what="the artifacts"
        error={list.error}
        busy={list.isFetching}
        onRetry={() => list.refetch()}
      />
    );
  if (!list.data)
    return (
      <>
        <SectionHead title="Artifacts" />
        <Placeholder label="Loading artifacts" className="grid grid-cols-2 gap-3">
          {["w-[60%]", "w-[50%]", "w-[55%]", "w-[45%]"].map((name) => (
            <span key={name} className="flex h-24 flex-col rounded-xl border border-line p-3.5">
              <Block className="h-2 w-[30%]" />
              <span className="mt-6 flex">
                <Lines name={name} detail="w-[36%]" />
              </span>
            </span>
          ))}
        </Placeholder>
      </>
    );
  const artifacts = list.data.pages.flatMap((p) => p.artifacts);
  const total = list.data.pages.at(-1)?.total ?? 0;
  return total === 0 ? (
    <Empty
      icon="file"
      title="No artifacts yet"
      detail={`Ask ${bot.name} for a table, a write-up or a page. It lands here.`}
    >
      <Link to={`/bots/${bot.id}`} className={secondaryButton}>
        Open the chat
      </Link>
    </Empty>
  ) : (
    <>
      <SectionHead title={`${total} ${total === 1 ? "artifact" : "artifacts"}`} />
      <div className="grid grid-cols-2 gap-3">
        {artifacts.map((a) => (
          <Link
            key={a.name}
            to={artifactPath(bot.id, a.name)}
            state={fromProfile}
            className="motion-state flex min-w-0 flex-col gap-3 rounded-xl border border-line bg-s1 p-3.5 hover:border-line-2 hover:bg-s2 active:bg-s3"
          >
            <span className="flex items-center gap-2 text-xs text-ink-2">
              <Icon name={kindIcon(a.kind)} size={15} />
              {kindLabel(a.kind)}
            </span>
            <span className="flex min-w-0 flex-col leading-snug">
              <span className="truncate font-mono text-13">{a.name}</span>
              <span className="truncate text-xs text-ink-2">{past(a.updated, bot.timezone)}</span>
            </span>
          </Link>
        ))}
      </div>
      {list.hasNextPage && (
        <div className="mt-3 flex justify-center">
          <Button
            variant="secondary"
            busy={list.isFetchingNextPage}
            onClick={() => list.fetchNextPage()}
          >
            Show more
          </Button>
        </div>
      )}
    </>
  );
}
