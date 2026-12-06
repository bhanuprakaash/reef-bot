import { useQuery } from "@tanstack/react-query";
import type { CSSProperties } from "react";
import { getUsage } from "@/lib/api-client";
import { box, Page, Section } from "@/modules/settings/components/page";

const usd = (n: number) => `$${n.toFixed(2)}`;
const weekday = (date: string) =>
  new Date(`${date}T12:00:00`).toLocaleDateString("en-US", { weekday: "short" });

// What runs and jobs cost, in claude's own numbers: the last 7 days, by day and by bot.
export function Usage() {
  const { data } = useQuery({ queryKey: ["usage"], queryFn: getUsage, gcTime: 0 });
  const dayMax = Math.max(...(data?.days.map((d) => d.usd) ?? []), 0);
  const botMax = Math.max(...(data?.bots.map((b) => b.usd) ?? []), 0);
  const tiles = [
    { label: "Today", total: data?.today ?? 0 },
    { label: "Last 7 days", total: data?.week ?? 0 },
    { label: "Coding jobs", total: data?.jobs ?? 0 },
  ];
  return (
    <Page
      title="Usage"
      lead="API-equivalent cost, from Claude's own numbers. On a subscription, this isn't what you pay."
    >
      {data && (
        <>
          <dl className="grid grid-cols-3 gap-3">
            {tiles.map(({ label, total }) => (
              <div
                key={label}
                className="flex flex-col gap-1 rounded-2xl border border-tile bg-box p-4"
              >
                <dt className="text-xs text-label">{label}</dt>
                <dd className="text-[22px] tabular-nums">{usd(total)}</dd>
              </div>
            ))}
          </dl>
          <Section label="Last 7 days">
            <ol
              aria-label="Cost per day"
              className="flex h-32 items-end gap-2 rounded-2xl border border-tile bg-box px-4 pt-4 pb-3"
            >
              {data.days.map((d, i) => (
                <li
                  key={d.date}
                  aria-label={`${weekday(d.date)} ${usd(d.usd)}`}
                  title={`${weekday(d.date)} ${d.date}: ${usd(d.usd)}`}
                  className="flex h-full flex-1 flex-col items-center justify-end gap-1.5"
                >
                  <span
                    aria-hidden="true"
                    style={{ height: dayMax > 0 ? `${(d.usd / dayMax) * 100}%` : 0 }}
                    className={`w-full max-w-9 rounded-t ${i === data.days.length - 1 ? "bg-ink" : "bg-segment"}`}
                  />
                  <span aria-hidden="true" className="text-xs text-label">
                    {weekday(d.date)}
                  </span>
                </li>
              ))}
            </ol>
          </Section>
          <Section label="By bot, last 7 days">
            {data.bots.length > 0 ? (
              <ul aria-label="Cost per bot" className={box}>
                {data.bots.map((b) => (
                  <li
                    key={b.id}
                    aria-label={`${b.name} ${usd(b.usd)}`}
                    style={{ "--bot": `var(--color-bot-${b.colour})` } as CSSProperties}
                    className="flex items-center gap-3 px-4 py-3"
                  >
                    <span aria-hidden="true" className="size-2 flex-none rounded-full bg-(--bot)" />
                    <span className="w-28 truncate text-sm">{b.name}</span>
                    <span aria-hidden="true" className="h-2 flex-1 rounded-full bg-tile">
                      <span
                        style={{ width: `${(b.usd / botMax) * 100}%` }}
                        className="block h-full rounded-full bg-(--bot)"
                      />
                    </span>
                    <span className="w-16 text-right text-sm tabular-nums">{usd(b.usd)}</span>
                  </li>
                ))}
              </ul>
            ) : (
              <p className="rounded-2xl border border-tile bg-box p-4 text-[13px] text-muted">
                Nothing yet
              </p>
            )}
          </Section>
        </>
      )}
    </Page>
  );
}
