import type {
  AnswerCard,
  Error as ApiError,
  ArtifactDetail,
  ArtifactPage,
  Backups,
  Bot,
  Busy,
  Card,
  Claude,
  CodingSettings,
  Connection,
  CreateBot,
  History,
  Home,
  JobDetail,
  JobPage,
  MemoryText,
  NewRoutine,
  Owner,
  OwnerEdit,
  Repo,
  SendRequest,
  SharedFile,
  SharedMemory,
  Skill,
  SkillRequest,
  SlackSignIn,
  StopRequest,
  Timer,
  Undone,
  UpdateBot,
  UpdateRoutine,
  Usage,
  View,
} from "@/api.gen";

// RequestError's message is what the owner may see. reason is the server's own text for a 4xx, shown
// only where the server wrote it for the owner (a skill's rule, a name that is taken).
export class RequestError extends Error {
  status: number;
  reason: string;
  constructor(message: string, status: number, reason = "") {
    super(message);
    this.status = status;
    this.reason = reason;
  }
}

// The owner never sees a method, path or status code. A 401 means this page has no session: Reef
// restarted with a new token, or the page was opened outside the app. A 5xx's text is Reef's own
// internal error, and a 4xx's is Go's ("invalid request: …", "no such card"): neither is shown.
const noSession = "Reef restarted. Reopen it from the app.";
const brokeInside = "Something went wrong in Reef. Try again.";
export const lostConnection = new RequestError("Reef lost its connection. Try again.", 0);

async function request(method: string, path: string, body?: unknown): Promise<Response> {
  let res: Response;
  // A string is a page's HTML; anything else goes as JSON.
  const html = typeof body === "string";
  try {
    res = await fetch(path, {
      method,
      headers:
        body === undefined
          ? undefined
          : { "Content-Type": html ? "text/html" : "application/json" },
      body: html || body === undefined ? body : JSON.stringify(body),
    });
  } catch {
    throw lostConnection;
  }
  if (res.status === 401) throw new RequestError(noSession, 401);
  if (res.status >= 500) throw new RequestError(brokeInside, res.status);
  if (!res.ok) {
    const err: ApiError | null = await res.json().catch(() => null);
    throw new RequestError("Reef couldn't do that. Try again.", res.status, err?.error ?? "");
  }
  return res;
}

// refused says the server turned the request down as the owner's to fix (a 4xx other than 401), so
// a form can say what to change.
export const refused = (err: unknown): boolean =>
  err instanceof RequestError && err.status >= 400 && err.status < 500 && err.status !== 401;

// missing says the server has no such thing, so asking again can't help.
export const missing = (err: unknown): boolean => err instanceof RequestError && err.status === 404;

// rule is the server's sentence when it refused with one written for the owner, such as a name that
// is taken. Go's own refusals start with "invalid request" or "body" and are never shown.
export const rule = (err: unknown): string | undefined =>
  err instanceof RequestError && err.status === 400 && !/^(invalid request|body)\b/.test(err.reason)
    ? err.reason || undefined
    : undefined;

// said is what a failed request tells the owner; an error from anywhere else is not shown as is.
export const said = (err: unknown): string =>
  err instanceof RequestError ? err.message : brokeInside;

export async function getOwner(): Promise<Owner> {
  return (await request("GET", "/api/owner")).json();
}

export async function setOwner(req: OwnerEdit): Promise<void> {
  await request("PUT", "/api/owner", req);
}

export async function setOwnerAvatar(avatar: string): Promise<void> {
  await request("PUT", "/api/owner/avatar", { avatar });
}

export async function setSidebarWidth(width: number): Promise<void> {
  await request("PUT", "/api/owner/sidebar", { width });
}

export async function getHome(): Promise<Home> {
  return (await request("GET", "/api/home")).json();
}

export async function showHome(): Promise<void> {
  await request("POST", "/api/home/show");
}

export async function getClaude(): Promise<Claude> {
  return (await request("GET", "/api/claude")).json();
}

export async function refreshClaude(): Promise<Claude> {
  return (await request("POST", "/api/claude/refresh")).json();
}

export async function getSharedMemory(): Promise<SharedMemory> {
  return (await request("GET", "/api/shared-memory")).json();
}

export async function getSharedFile(name: string): Promise<SharedFile> {
  return (await request("GET", `/api/shared-memory/${encodeURIComponent(name)}`)).json();
}

export async function setSharedFile(req: SharedFile): Promise<void> {
  await request("PUT", `/api/shared-memory/${encodeURIComponent(req.name)}`, req);
}

export async function getUsage(): Promise<Usage> {
  return (await request("GET", "/api/usage")).json();
}

export async function getBusy(): Promise<Busy> {
  return (await request("GET", "/api/busy")).json();
}

export async function getBackups(): Promise<Backups> {
  return (await request("GET", "/api/backups")).json();
}

export async function restoreBackup(name: string): Promise<void> {
  await request("POST", `/api/backups/${encodeURIComponent(name)}/restore`);
}

export async function firstRun(req: Pick<Owner, "name">): Promise<Bot> {
  return (await request("POST", "/api/first-run", req)).json();
}

export async function getConnections(): Promise<Connection[]> {
  return (await request("GET", "/api/connections")).json();
}

// Without a Client ID the sign-in uses the stored one.
export async function signInSlack(clientId?: string): Promise<Connection> {
  const req: SlackSignIn = { clientId };
  return (await request("POST", "/api/connections/slack/sign-in", req)).json();
}

export async function signOutSlack(): Promise<void> {
  await request("DELETE", "/api/connections/slack");
}

export async function signInGitHub(): Promise<Connection> {
  return (await request("POST", "/api/connections/github/sign-in")).json();
}

export async function signOutGitHub(): Promise<void> {
  await request("DELETE", "/api/connections/github");
}

export async function createBot(req: CreateBot): Promise<Bot> {
  return (await request("POST", "/api/bots", req)).json();
}

export async function updateBot(botId: number, req: UpdateBot): Promise<Bot> {
  return (await request("PATCH", `/api/bots/${botId}`, req)).json();
}

export async function deleteBot(botId: number): Promise<void> {
  await request("DELETE", `/api/bots/${botId}`);
}

export async function getCoding(): Promise<CodingSettings> {
  return (await request("GET", "/api/coding")).json();
}

export async function setCoding(req: CodingSettings): Promise<CodingSettings> {
  return (await request("PUT", "/api/coding", req)).json();
}

export async function getRepos(): Promise<Repo[]> {
  return (await request("GET", "/api/repos")).json();
}

export async function deleteRepo(repoId: number): Promise<void> {
  await request("DELETE", `/api/repos/${repoId}`);
}

export async function getJob(botId: number, jobId: string): Promise<JobDetail> {
  return (await request("GET", `/api/bots/${botId}/jobs/${jobId}`)).json();
}

export async function getJobs(botId: number, before: string): Promise<JobPage> {
  return (
    await request("GET", `/api/bots/${botId}/jobs?before=${encodeURIComponent(before)}`)
  ).json();
}

export async function stopJob(botId: number, jobId: string): Promise<void> {
  await request("POST", `/api/bots/${botId}/jobs/${jobId}/stop`);
}

export async function showNotSaved(botId: number, jobId: string, run: number): Promise<void> {
  await request("POST", `/api/bots/${botId}/jobs/${jobId}/not-saved/${run}/show`);
}

export async function sendMessage(botId: number, req: SendRequest): Promise<void> {
  await request("POST", `/api/bots/${botId}/messages`, req);
}

export async function getHistory(botId: number, before: string): Promise<History> {
  return (
    await request("GET", `/api/bots/${botId}/messages?before=${encodeURIComponent(before)}`)
  ).json();
}

export async function stopRun(botId: number, req: StopRequest): Promise<void> {
  await request("POST", `/api/bots/${botId}/stop`, req);
}

export async function answerCard(botId: number, cardId: number, req: AnswerCard): Promise<Card> {
  return (await request("POST", `/api/bots/${botId}/cards/${cardId}`, req)).json();
}

export async function undoCard(botId: number, cardId: number): Promise<Undone> {
  return (await request("POST", `/api/bots/${botId}/cards/${cardId}/undo`)).json();
}

export async function createRoutine(botId: number, req: NewRoutine): Promise<Timer> {
  return (await request("POST", `/api/bots/${botId}/timers`, req)).json();
}

export async function updateRoutine(
  botId: number,
  timerId: number,
  req: UpdateRoutine,
): Promise<Timer> {
  return (await request("PATCH", `/api/bots/${botId}/timers/${timerId}`, req)).json();
}

// deleteTimer deletes a routine or cancels a follow-up.
export async function deleteTimer(botId: number, timerId: number): Promise<void> {
  await request("DELETE", `/api/bots/${botId}/timers/${timerId}`);
}

export async function runRoutine(botId: number, timerId: number): Promise<void> {
  await request("POST", `/api/bots/${botId}/timers/${timerId}/run`);
}

export async function getMemoryFile(botId: number, name: string): Promise<MemoryText> {
  return (
    await request("GET", `/api/bots/${botId}/memory?file=${encodeURIComponent(name)}`)
  ).json();
}

export async function createSkill(botId: number, req: SkillRequest): Promise<Skill> {
  return (await request("POST", `/api/bots/${botId}/skills`, req)).json();
}

export async function updateSkill(botId: number, name: string, req: SkillRequest): Promise<Skill> {
  return (
    await request("PUT", `/api/bots/${botId}/skills/${encodeURIComponent(name)}`, req)
  ).json();
}

export async function deleteSkill(botId: number, name: string): Promise<void> {
  await request("DELETE", `/api/bots/${botId}/skills/${encodeURIComponent(name)}`);
}

export async function getArtifacts(
  botId: number,
  offset: number,
  search: string,
): Promise<ArtifactPage> {
  const query = new URLSearchParams({ offset: String(offset), q: search });
  return (await request("GET", `/api/bots/${botId}/artifacts?${query}`)).json();
}

export async function getArtifact(botId: number, name: string): Promise<ArtifactDetail> {
  return (await request("GET", `/api/bots/${botId}/artifacts/${encodeURIComponent(name)}`)).json();
}

// artifactContentUrl is where an artifact's bytes are, as they are now or as the change version
// made them.
export const artifactContentUrl = (botId: number, name: string, version?: string): string =>
  `/api/bots/${botId}/artifacts/${encodeURIComponent(name)}/content${version ? `?version=${version}` : ""}`;

export async function getArtifactText(
  botId: number,
  name: string,
  version?: string,
): Promise<string> {
  return (await request("GET", artifactContentUrl(botId, name, version))).text();
}

export async function getView(botId: number, name: string, version?: string): Promise<View> {
  const query = version ? `?version=${version}` : "";
  return (
    await request("GET", `/api/bots/${botId}/artifacts/${encodeURIComponent(name)}/view${query}`)
  ).json();
}

export async function exportView(botId: number, name: string, html: string): Promise<void> {
  await request("POST", `/api/bots/${botId}/artifacts/${encodeURIComponent(name)}/export`, html);
}

export async function deleteArtifact(botId: number, name: string): Promise<void> {
  await request("DELETE", `/api/bots/${botId}/artifacts/${encodeURIComponent(name)}`);
}

export async function showArtifact(botId: number, name: string): Promise<void> {
  await request("POST", `/api/bots/${botId}/artifacts/${encodeURIComponent(name)}/show`);
}

export const streamUrl = (botId: number): string => `/api/bots/${botId}/stream`;

export const botsStreamUrl = "/api/bots/stream";
