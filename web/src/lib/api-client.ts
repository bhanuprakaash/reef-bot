import type { Error as ApiError, Bot, SendRequest, StopRequest } from "@/api.gen";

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

export async function listBots(): Promise<Bot[]> {
  return (await request("GET", "/api/bots")).json();
}

export async function sendMessage(botId: number, req: SendRequest): Promise<void> {
  await request("POST", `/api/bots/${botId}/messages`, req);
}

export async function stopRun(botId: number, req: StopRequest): Promise<void> {
  await request("POST", `/api/bots/${botId}/stop`, req);
}

export const streamUrl = (botId: number): string => `/api/bots/${botId}/stream`;
