import { useInfiniteQuery, useQueryClient } from "@tanstack/react-query";
import { type ReactNode, useEffect, useRef, useState } from "react";
import { Link } from "react-router";
import type { Artifact, Bot } from "@/api.gen";
import { Button, secondaryButton } from "@/components/button";
import { Empty, NotLoaded } from "@/components/empty";
import { Icon } from "@/components/icons";
import { Block, Lines, Placeholder } from "@/components/placeholder";
import { fieldBox, TextField } from "@/components/text-field";
import { getArtifacts } from "@/lib/api-client";
import { SectionHead } from "@/modules/bots/components/profile-parts";
import { artifactListKey, artifactPath, fromProfile, kindLabel, shownName } from "@/utils/artifact";
import { past } from "@/utils/time";

// ProfileArtifacts is the bot's artifacts as a grid, the one changed last first; each shows its
// preview and opens its page.
// The list route pages them, 50 at a time; latest is the chat snapshot's newest, which changes when
// an artifact is made, changed or deleted: that reloads the loaded pages. The search is the server's,
// as it covers the pages not loaded too.
export function ProfileArtifacts({
  bot,
  latest,
  preview,
}: {
  bot: Bot;
  latest: Artifact[];
  preview: (artifact: Artifact) => ReactNode;
}) {
  const queryClient = useQueryClient();
  const [search, setSearch] = useState("");
  const wanted = search.trim();
  const list = useInfiniteQuery({
    queryKey: [...artifactListKey(bot.id), wanted],
    queryFn: ({ pageParam }) => getArtifacts(bot.id, pageParam, wanted),
    // While the next search loads, what the last one found stays, or the grid would blink at each key.
    // Finding nothing doesn't stay: it would name the new search.
    placeholderData: (last) => (last?.pages[0].total ? last : undefined),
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

  const artifacts = list.data?.pages.flatMap((p) => p.artifacts) ?? [];
  const total = list.data?.pages.at(-1)?.total ?? 0;
  return (
    <>
      {(latest.length > 0 || search) && (
        <div className={`${fieldBox} mt-5 flex h-10 items-center gap-2 px-3 text-ink-2`}>
          <Icon name="search" />
          <TextField
            size="bare"
            width="flex-1"
            aria-label="Search artifacts"
            placeholder="Search artifacts"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
          />
        </div>
      )}
      {list.error ? (
        <NotLoaded
          what="the artifacts"
          error={list.error}
          busy={list.isFetching}
          onRetry={() => list.refetch()}
        />
      ) : !list.data ? (
        <Loading />
      ) : total > 0 ? (
        <>
          <SectionHead title={`${total} ${total === 1 ? "artifact" : "artifacts"}`} />
          <div className="grid grid-cols-2 gap-3">
            {artifacts.map((a) => (
              <Link
                key={a.name}
                to={artifactPath(bot.id, a.name)}
                state={fromProfile}
                className="motion-state flex min-w-0 flex-col overflow-hidden rounded-xl border border-line bg-s1 hover:border-line-2 hover:bg-s2 active:bg-s3"
              >
                {preview(a)}
                <span className="flex min-w-0 flex-col px-3 py-2 leading-snug">
                  <span className="truncate font-mono text-13">{shownName(a.name)}</span>
                  <span className="truncate text-xs text-ink-2">
                    {kindLabel(a.kind)} · {past(a.updated, bot.timezone)}
                  </span>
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
      ) : wanted ? (
        <Empty
          icon="search"
          title={`No artifact called "${wanted}"`}
          detail="Search looks at the names of the files."
        >
          <Button variant="secondary" onClick={() => setSearch("")}>
            Clear search
          </Button>
        </Empty>
      ) : (
        <Empty
          icon="file"
          title="No artifacts yet"
          detail={`Ask ${bot.name} for a table, a write-up or a page. It lands here.`}
        >
          <Link to={`/bots/${bot.id}`} className={secondaryButton}>
            Open the chat
          </Link>
        </Empty>
      )}
    </>
  );
}

function Loading() {
  return (
    <>
      <SectionHead title="Artifacts" />
      <Placeholder label="Loading artifacts" className="grid grid-cols-2 gap-3">
        {["w-[60%]", "w-[50%]", "w-[55%]", "w-[45%]"].map((name) => (
          <span key={name} className="flex h-44 flex-col rounded-xl border border-line">
            <span className="h-30 flex-none border-b border-line px-3 py-3">
              <Block className="h-2 w-[70%]" />
            </span>
            <span className="flex px-3 py-3">
              <Lines name={name} detail="w-[36%]" />
            </span>
          </span>
        ))}
      </Placeholder>
    </>
  );
}
