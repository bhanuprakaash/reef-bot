import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { CrabTile } from "@/components/crab";
import { Empty, NotLoaded } from "@/components/empty";
import { Icon } from "@/components/icons";
import { models } from "@/components/model-choice";
import { MoreMenu } from "@/components/more-menu";
import { Segmented } from "@/components/segmented";
import { TextField } from "@/components/text-field";
import { deleteRepo, getCoding, getRepos, refused, setCoding } from "@/lib/api-client";
import { Page, rows, Section, sub } from "@/modules/settings/components/page";

const modelRows: {
  key: "jobModel" | "verifierModel";
  label: string;
  title: string;
  about: string;
}[] = [
  {
    key: "jobModel",
    label: "Job model",
    title: "Does the work",
    about: "Writes the code in the job",
  },
  {
    key: "verifierModel",
    label: "Verifier model",
    title: "Checks the work",
    about: "Must differ from the one doing it",
  },
];

const budgetRows: {
  key: "codeUSD" | "exploreUSD" | "researchUSD" | "verifierUSD";
  title: string;
  about: string;
}[] = [
  { key: "codeUSD", title: "Code job", about: "Most a code job costs unless its brief sets one" },
  {
    key: "exploreUSD",
    title: "Explore job",
    about: "Most an explore job costs unless its brief sets one",
  },
  {
    key: "researchUSD",
    title: "Research job",
    about: "Most a research job costs unless its brief sets one",
  },
  { key: "verifierUSD", title: "Verifier", about: "Most checking one job's work costs" },
];

// The Reef agent's settings: the models it runs on, what each kind of session may cost, and the
// repos its jobs may work in. A model choice is saved at once; the server refuses the same model
// for both, and the control then stays at what is saved. A budget is saved when its field is left,
// and a field left empty or at zero shows what is saved.
export function CodingAgent() {
  const queryClient = useQueryClient();
  const {
    data: coding,
    error: codingError,
    refetch: readCoding,
    isFetching: readingCoding,
  } = useQuery({ queryKey: ["coding"], queryFn: getCoding });
  const {
    data: repos,
    error: reposError,
    refetch: readRepos,
    isFetching: readingRepos,
  } = useQuery({ queryKey: ["repos"], queryFn: getRepos });
  const save = useMutation({
    mutationFn: setCoding,
    onSuccess: (saved) => queryClient.setQueryData(["coding"], saved),
  });
  const remove = useMutation({
    mutationFn: deleteRepo,
    onSuccess: () => queryClient.invalidateQueries({ queryKey: ["repos"] }),
  });
  return (
    <Page
      title="Reef agent"
      lead="Codes in a sandbox, explores repos and researches the web; another model checks the work."
      tile={<CrabTile />}
    >
      {codingError && !coding ? (
        <NotLoaded
          what="the models and budgets"
          error={codingError}
          busy={readingCoding}
          onRetry={() => readCoding()}
        />
      ) : (
        <>
          <Section label="Models">
            <div className={rows}>
              {modelRows.map(({ key, label, title, about }) => (
                <div key={key} className="flex min-h-15 items-center gap-3 py-2">
                  <span className="flex flex-1 flex-col leading-snug">
                    <span>{title}</span>
                    <span className={sub}>{about}</span>
                  </span>
                  {coding && (
                    <Segmented
                      label={label}
                      value={coding[key]}
                      choices={models}
                      onChange={(model) => save.mutate({ ...coding, [key]: model })}
                    />
                  )}
                </div>
              ))}
            </div>
            {save.error && (
              <p role="alert" className="mt-0.5 text-xs text-del">
                {refused(save.error)
                  ? "Checks the work needs a different model than Does the work."
                  : save.error.message}
              </p>
            )}
          </Section>
          <Section label="Budgets">
            <div className={rows}>
              {budgetRows.map(({ key, title, about }) => (
                <div key={key} className="flex min-h-15 items-center gap-3 py-2">
                  <span className="flex flex-1 flex-col leading-snug">
                    <span>{title}</span>
                    <span className={sub}>{about}</span>
                  </span>
                  {coding && (
                    <span className="flex items-center gap-1.5 text-ink-2">
                      $
                      <TextField
                        key={coding[key]}
                        size="sm"
                        width="w-24"
                        type="number"
                        min="0"
                        step="any"
                        aria-label={`${title} budget in dollars`}
                        defaultValue={coding[key]}
                        onBlur={(e) => {
                          const usd = e.currentTarget.valueAsNumber;
                          if (usd > 0 && usd !== coding[key])
                            save.mutate({ ...coding, [key]: usd });
                          else e.currentTarget.value = String(coding[key]);
                        }}
                        onKeyDown={(e) => {
                          if (e.key === "Enter") e.currentTarget.blur();
                        }}
                      />
                    </span>
                  )}
                </div>
              ))}
            </div>
          </Section>
        </>
      )}
      <Section label="Repos" count={repos?.length || undefined}>
        {reposError && !repos && (
          <NotLoaded
            what="the repos"
            error={reposError}
            busy={readingRepos}
            onRetry={() => readRepos()}
          />
        )}
        {repos && repos.length > 0 ? (
          <ul className={rows}>
            {repos.map((r) => (
              <li key={r.id} className="flex min-h-11 items-center gap-2.5 py-1">
                <Icon name="folder" className="text-ink-2" />
                <span className="max-w-1/2 flex-none truncate">{r.name}</span>
                <span className="min-w-0 flex-1 truncate font-mono text-xs text-ink-2">
                  {r.path}
                </span>
                <MoreMenu
                  label={`More for ${r.name}`}
                  items={[
                    {
                      label: "Remove",
                      icon: "trash",
                      danger: true,
                      disabled: remove.isPending,
                      onSelect: () => remove.mutate(r.id),
                    },
                  ]}
                />
              </li>
            ))}
          </ul>
        ) : (
          repos && (
            <Empty
              icon="folder"
              title="No repos yet"
              detail="Ask a bot that can code to work in a folder on this Mac, and it shows up here."
            />
          )
        )}
        {remove.error && (
          <p role="alert" className="mt-0.5 text-xs text-del">
            {remove.error.message}
          </p>
        )}
      </Section>
    </Page>
  );
}
