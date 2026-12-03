import type {
  Error as ApiError,
  Bot,
  CreateBot,
  Owner,
  SendRequest,
  StopRequest,
  UpdateBot,
} from "@/api.gen";

async function request(method: string, path: string, body?: unknown): Promise<Response> {
  const res = await fetch(path, {
    method,
    headers: body === undefined ? undefined : { "Content-Type": "application/json" },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  if (!res.ok) {
    const err: ApiError | null = await res.json().catch(() => null);
    throw new Error(err?.error ?? `${method} ${path}: ${res.status}`);
  }
  return res;
}

export async function getOwner(): Promise<Owner> {
  return (await request("GET", "/api/owner")).json();
}

export async function setOwner(req: Owner): Promise<void> {
  await request("PUT", "/api/owner", req);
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

export async function sendMessage(botId: number, req: SendRequest): Promise<void> {
  await request("POST", `/api/bots/${botId}/messages`, req);
}

export async function stopRun(botId: number, req: StopRequest): Promise<void> {
  await request("POST", `/api/bots/${botId}/stop`, req);
}

export const streamUrl = (botId: number): string => `/api/bots/${botId}/stream`;

export const botsStreamUrl = "/api/bots/stream";
