import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import type { CodingSettings } from "@/api.gen";
import { CrabTile } from "@/components/crab";
import { Icon } from "@/components/icons";
import { models } from "@/components/model-choice";
import { MoreMenu } from "@/components/more-menu";
import { Segmented } from "@/components/segmented";
import { deleteRepo, getCoding, getRepos, refused, setCoding } from "@/lib/api-client";
import { Page, rows, Section, sub } from "@/modules/settings/components/page";

const modelRows: { key: keyof CodingSettings; label: string; title: string; about: string }[] = [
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

// The Reef agent's settings: the models it runs on, and the repos its jobs may work in. A
// model choice is saved at once; the server refuses the same model for both, and the control then
// stays at what is saved.
export function CodingAgent() {
  const queryClient = useQueryClient();
  const { data: coding } = useQuery({ queryKey: ["coding"], queryFn: getCoding });
  const { data: repos } = useQuery({ queryKey: ["repos"], queryFn: getRepos });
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
          <p role="alert" className="mt-0.5 text-[12.5px] text-del">
            {refused(save.error)
              ? "Checks the work needs a different model than Does the work."
              : save.error.message}
          </p>
        )}
      </Section>
      <Section label="Repos" count={repos?.length}>
        {repos && repos.length > 0 ? (
          <ul className={rows}>
            {repos.map((r) => (
              <li key={r.id} className="flex min-h-11 items-center gap-2.5 py-1">
                <Icon name="folder" className="text-label" />
                <span className="flex-none">{r.name}</span>
                <span className="min-w-0 flex-1 truncate font-mono text-xs text-label">
                  {r.path}
                </span>
                <MoreMenu
                  label={`More for ${r.name}`}
                  items={[
                    {
                      label: "Remove",
                      disabled: remove.isPending,
                      onSelect: () => remove.mutate(r.id),
                    },
                  ]}
                />
              </li>
            ))}
          </ul>
        ) : (
          <p className="mt-2 border-t border-line py-3.5 text-[13.5px] text-label">None yet</p>
        )}
        {remove.error && (
          <p role="alert" className="mt-0.5 text-[12.5px] text-del">
            {remove.error.message}
          </p>
        )}
      </Section>
    </Page>
  );
}
