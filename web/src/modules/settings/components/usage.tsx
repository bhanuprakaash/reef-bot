import { useQuery } from "@tanstack/react-query";
import { Creature } from "@/components/creature";
import { Empty, NotLoaded } from "@/components/empty";
import { Block, Placeholder } from "@/components/placeholder";
import { getUsage } from "@/lib/api-client";
import { Page, rows, Section } from "@/modules/settings/components/page";

const usd = (n: number) => `$${n.toFixed(2)}`;
const weekday = (date: string) =>
  new Date(`${date}T12:00:00`).toLocaleDateString("en-US", { weekday: "short" });
const barRoom = 106;

// What runs and jobs cost, in claude's own numbers: the last 7 days, by day and by bot.
export function Usage() {
  const { data, error, refetch, isFetching } = useQuery({
    queryKey: ["usage"],
    queryFn: getUsage,
    gcTime: 0,
  });
  const dayMax = Math.max(...(data?.days.map((d) => d.usd) ?? []), 0);
  const botMax = Math.max(...(data?.bots.map((b) => b.usd) ?? []), 0);
  const totals = [
    {
      label: "Today",
      total: data?.today ?? 0,
      note: new Date().toLocaleDateString("en-US", { weekday: "long" }),
    },
    { label: "Last 7 days", total: data?.week ?? 0, note: "All bots" },
    { label: "Jobs", total: data?.jobs ?? 0, note: "Last 7 days" },
  ];
  return (
    <Page
      title="Usage"
      lead="API-equivalent cost, from Claude's own numbers. On a subscription, this isn't what you pay."
    >
      {error && !data ? (
        <NotLoaded what="usage" error={error} busy={isFetching} onRetry={() => refetch()} />
      ) : (
        <dl className="mt-6 grid grid-cols-3 gap-6">
          {totals.map(({ label, total, note }) => (
            <div key={label} className="flex flex-col gap-0.5">
              <dt className="text-xs text-ink-2">{label}</dt>
              <dd className="flex min-h-8 items-center text-2xl font-medium tracking-tight tabular-nums">
                {data ? (
                  usd(total)
                ) : (
                  <Placeholder label={`Loading ${label}`}>
                    <Block className="h-5 w-18" />
                  </Placeholder>
                )}
              </dd>
              <dd className="text-xs text-ink-3">{note}</dd>
            </div>
          ))}
        </dl>
      )}
      {!data && !error && (
        <Section label="Last 7 days">
          <Placeholder
            label="Loading cost per day"
            className="flex h-40 items-end gap-2 border-b border-line pb-1"
          >
            {["h-12", "h-17", "h-5", "h-4", "h-27", "h-23", "h-22"].map((height) => (
              <span key={height} className="flex flex-1 justify-center">
                <Block className={`w-7 ${height}`} />
              </span>
            ))}
          </Placeholder>
        </Section>
      )}
      {data && data.week === 0 && data.bots.length === 0 && (
        <Empty
          icon="chart"
          title="Nothing to count yet"
          detail="Costs show up here after a bot's first run."
        />
      )}
      {data && (data.week > 0 || data.bots.length > 0) && (
        <>
          <Section label="Last 7 days">
            <ol
              aria-label="Cost per day"
              className="flex h-40 items-end gap-2 border-b border-line pb-1"
            >
              {data.days.map((d, i) => {
                const today = i === data.days.length - 1;
                return (
                  <li
                    key={d.date}
                    aria-label={`${weekday(d.date)} ${usd(d.usd)}`}
                    title={`${weekday(d.date)} ${d.date}: ${usd(d.usd)}`}
                    className="flex flex-1 flex-col items-center gap-1.5"
                  >
                    <span
                      aria-hidden="true"
                      className={`text-xs tabular-nums ${today ? "text-ink" : "text-ink-3"}`}
                    >
                      {usd(d.usd)}
                    </span>
                    <span
                      aria-hidden="true"
                      style={{ height: dayMax > 0 ? (d.usd / dayMax) * barRoom : 0 }}
                      className={`w-7 rounded-md ${today ? "bg-ink" : "bg-ink-off"}`}
                    />
                    <span
                      aria-hidden="true"
                      className={`text-xs ${today ? "text-ink" : "text-ink-2"}`}
                    >
                      {today ? "Today" : weekday(d.date)}
                    </span>
                  </li>
                );
              })}
            </ol>
          </Section>
          <Section label="By bot">
            {data.bots.length > 0 ? (
              <ul aria-label="Cost per bot" className={rows}>
                {data.bots.map((b) => (
                  <li
                    key={b.id}
                    aria-label={`${b.name} ${usd(b.usd)}`}
                    className="flex min-h-13 items-center gap-3 py-1.5"
                  >
                    <Creature look={b.look} colour={b.colour} size={28} still />
                    <span className="flex w-32.5 flex-none flex-col leading-snug">
                      <span className="truncate">{b.name}</span>
                      {b.jobs > 0 && <span className="text-xs text-ink-2">Jobs {usd(b.jobs)}</span>}
                    </span>
                    <span
                      aria-hidden="true"
                      className="h-1.5 flex-1 overflow-hidden rounded-sm bg-s3"
                    >
                      <span
                        style={{ width: `${(b.usd / botMax) * 100}%` }}
                        className="block h-full rounded-sm bg-ink-2"
                      />
                    </span>
                    <span className="w-14 text-right tabular-nums">{usd(b.usd)}</span>
                  </li>
                ))}
              </ul>
            ) : (
              <p className="py-3.5 text-13 text-ink-2">Nothing yet</p>
            )}
          </Section>
        </>
      )}
    </Page>
  );
}
