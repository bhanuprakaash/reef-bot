import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import type { CSSProperties, ReactNode } from "react";
import type { CodingSettings } from "@/api.gen";
import { CrabTile } from "@/components/crab";
import { choice, models } from "@/components/model-choice";
import { Segmented } from "@/components/segmented";
import { outlineButton } from "@/components/settings-ui";
import { deleteRepo, getCoding, getRepos, setCoding } from "@/lib/api-client";
import { repoColour } from "@/modules/settings/utils/repo-colour";

const rows: { key: keyof CodingSettings; label: string; title: string; about: string }[] = [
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

const box = "divide-y divide-line overflow-hidden rounded-2xl border border-tile bg-box";

function Section({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex flex-col gap-2">
      <span className="pl-1 text-xs text-label">{label}</span>
      {children}
    </div>
  );
}

function Mono({ children }: { children: ReactNode }) {
  return <span className="font-mono">{children}</span>;
}

// The coding agent's settings: the models it runs on, and the repos its jobs may work in. A model
// choice is saved at once; the server refuses the same model for both, and the control then stays
// at what is saved.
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
    <div className="mx-auto flex max-w-150 flex-col gap-6.5 px-9 pt-8 pb-10">
      <div className="flex items-center gap-4.5">
        <CrabTile large />
        <div className="flex flex-col gap-1">
          <h2 className="text-xl font-medium">Coding agent</h2>
          <p className="text-sm text-muted">
            Crab, the coding agent, works in a sandbox with your own Claude Code. Another model
            checks its work, then Reef opens a draft PR. Each bot's Profile says whether it may use
            Crab.
          </p>
        </div>
      </div>
      <Section label="Models">
        <div className={box}>
          {rows.map(({ key, label, title, about }) => (
            <div key={key} className="flex min-h-14 items-center gap-2.5 px-4 py-2">
              <span className="flex flex-1 flex-col leading-snug">
                <span className="text-sm">{title}</span>
                <span className="text-xs text-label">{about}</span>
              </span>
              {coding && (
                <Segmented
                  label={label}
                  value={coding[key]}
                  choices={models}
                  onChange={(model) => save.mutate({ ...coding, [key]: model })}
                  className="flex rounded-[9px] bg-bg p-0.5"
                  choiceClass={choice}
                />
              )}
            </div>
          ))}
        </div>
        {save.error && (
          <p role="alert" className="pl-1 text-xs text-del">
            {save.error.message}
          </p>
        )}
      </Section>
      <Section label="Repos">
        {repos && repos.length > 0 ? (
          <div className={box}>
            {repos.map((r) => (
              <div key={r.id} data-repo={r.name} className="flex items-center gap-3 px-4 py-3">
                <span
                  aria-hidden="true"
                  style={{ "--repo": repoColour(r.name) } as CSSProperties}
                  className="flex size-8.5 flex-none items-center justify-center rounded-[10px] border border-(--repo)/33 bg-(--repo)/13 text-(--repo)"
                >
                  <svg
                    aria-hidden="true"
                    width="16"
                    height="16"
                    viewBox="0 0 24 24"
                    fill="none"
                    stroke="currentColor"
                    strokeWidth="2"
                    strokeLinecap="round"
                    strokeLinejoin="round"
                  >
                    <circle cx="6" cy="5" r="2.5" />
                    <circle cx="6" cy="19" r="2.5" />
                    <circle cx="18" cy="7" r="2.5" />
                    <path d="M6 7.5v9" />
                    <path d="M18 9.5c0 4.5-6 4-11.2 7.6" />
                  </svg>
                </span>
                <span className="flex min-w-0 flex-1 flex-col leading-snug">
                  <span className="text-sm">{r.name}</span>
                  <span className="truncate font-mono text-xs text-muted">{r.path}</span>
                </span>
                <button
                  type="button"
                  aria-label={`Remove ${r.name}`}
                  className={outlineButton}
                  disabled={remove.isPending}
                  onClick={() => remove.mutate(r.id)}
                >
                  Remove
                </button>
              </div>
            ))}
          </div>
        ) : (
          <p className="rounded-2xl border border-tile bg-box p-4 text-[13px] text-muted">
            None yet
          </p>
        )}
        {remove.error && (
          <p role="alert" className="pl-1 text-xs text-del">
            {remove.error.message}
          </p>
        )}
        <span className="px-1 text-xs leading-normal text-hint">
          A repo joins the list the first time you give a bot its full path. After that its name is
          enough.
        </span>
      </Section>
      <p className="pl-1 text-xs leading-normal text-label">
        Jobs can't reach GitHub or read <Mono>~/.reef</Mono>. When a job passes its checks and the
        verifier, Reef pushes its branch and opens a draft PR with your own <Mono>gh</Mono> or{" "}
        <Mono>az</Mono> sign-in.
      </p>
    </div>
  );
}
