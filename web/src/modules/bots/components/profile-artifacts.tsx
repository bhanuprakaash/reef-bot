import { Link } from "react-router";
import type { Artifact, Bot } from "@/api.gen";
import { Icon } from "@/components/icons";
import { EmptyRow, SectionHead } from "@/modules/bots/components/profile-parts";
import { artifactPath, kindIcon, kindLabel } from "@/utils/artifact";
import { past } from "@/utils/time";

// ProfileArtifacts is the bot's artifacts as a grid, the one changed last first; each opens its page.
export function ProfileArtifacts({ bot, artifacts }: { bot: Bot; artifacts: Artifact[] }) {
  return artifacts.length === 0 ? (
    <div className="mt-5">
      <EmptyRow icon="file">No artifacts yet. {bot.name} makes them as it works.</EmptyRow>
    </div>
  ) : (
    <>
      <SectionHead
        title={`${artifacts.length} ${artifacts.length === 1 ? "artifact" : "artifacts"}`}
      />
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
    </>
  );
}
