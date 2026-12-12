// The engine: one query() per process, relayed over JSON-RPC lines on stdin/stdout. It keeps no
// state beyond the run in flight. stdout is the wire; logs go to stderr.
import {
  type HookCallbackMatcher,
  type HookEvent,
  type HookJSONOutput,
  type McpSdkServerConfigWithInstance,
  type Options,
  type PermissionResult,
  type Query,
  query,
  type SDKResultMessage,
} from "@anthropic-ai/claude-agent-sdk";
import { McpServer } from "@modelcontextprotocol/sdk/server/mcp.js";
import {
  CallToolRequestSchema,
  type CallToolResult,
  ListToolsRequestSchema,
} from "@modelcontextprotocol/sdk/types.js";
import {
  type CallToolParams,
  type CanUseToolParams,
  type ConnectorsParams,
  type ConnectorsResult,
  type HookMatcher,
  type HookParams,
  type Message,
  MethodCallTool,
  MethodCanUseTool,
  MethodConnectors,
  MethodHook,
  MethodInterrupt,
  MethodRun,
  MethodSDK,
  type RunParams,
  type RunResult,
  type SDKParams,
  type Server,
  type ServerStatus,
  Version,
} from "./protocol.gen";

// reefd's answers to our requests, by id. Ids start at 1.
const waiting = new Map<number, { resolve: (m: Message) => void; reject: (e: Error) => void }>();
let nextId = 1;
let q: Query | undefined;

async function main(): Promise<void> {
  for await (const line of lines(Bun.stdin.stream())) {
    const m = JSON.parse(line) as Message;
    if (m.method === MethodRun && m.id) void run(m.id, m.params as RunParams);
    else if (m.method === MethodConnectors && m.id)
      void connectors(m.id, m.params as ConnectorsParams);
    else if (m.method === MethodInterrupt) void q?.interrupt();
    else if (m.id && !m.method) settle(m);
  }
  // stdin closed: reefd is gone or has given up on this run. Kill our process group (reefd made us
  // its leader), claude with it, at once: aborting gracefully took 2 s, long enough for a restarted
  // reefd to start the same run again beside it.
  try {
    process.kill(-process.pid, "SIGKILL");
  } catch {
    // not a group leader: started by hand, not by reefd
  }
  process.exit(1);
}

// run answers `run` after the last `sdk` notification: with the result whenever one came, even if
// the SDK throws afterwards (it does after an API error and after interrupt), else with an error.
async function run(id: number, p: RunParams): Promise<void> {
  let result: SDKResultMessage | undefined;
  let failure: unknown;
  let error: string | undefined;
  let resetsAt: number | undefined;
  let down: ServerStatus[] = [];
  let atInit: ServerStatus[] = [];
  try {
    q = query({ prompt: p.prompt, options: options(p) });
    for await (const msg of q) {
      send({ jsonrpc: Version, method: MethodSDK, params: { message: msg } satisfies SDKParams });
      if (msg.type === "system" && msg.subtype === "init") atInit = msg.mcp_servers;
      if (msg.type === "result") {
        result = msg;
        // A server still connecting may yet connect: it is not down.
        down = (await endStatus(q, atInit))
          .filter((s) => s.status !== "connected" && s.status !== "pending")
          .map((s) => ({ name: s.name, status: s.status }));
      }
      if (msg.type === "assistant") error = msg.error;
      if (msg.type === "rate_limit_event" && msg.rate_limit_info.status === "rejected") {
        resetsAt = msg.rate_limit_info.resetsAt;
      }
    }
  } catch (e) {
    failure = e;
  }
  const answer: Message = result
    ? { jsonrpc: Version, id, result: toRunResult(result, down, error, resetsAt) }
    : { jsonrpc: Version, id, error: { code: -32000, message: String(failure ?? "no result") } };
  // Exit only once the answer is written: one run per process.
  process.stdout.write(`${JSON.stringify(answer)}\n`, () => process.exit(0));
}

// endStatus is each MCP server's status once the run has its result. The SDK may close claude's
// stdin after the result before the read is written, so a read that fails or takes over 2 s falls
// back to the init message's statuses, which claude reports once its servers have started.
async function endStatus(q: Query, atInit: ServerStatus[]): Promise<ServerStatus[]> {
  try {
    return await Promise.race([
      q.mcpServerStatus(),
      new Promise<never>((_, reject) => setTimeout(() => reject(new Error("timed out")), 2000)),
    ]);
  } catch (e) {
    console.error(`MCP server status at the end of the run: ${e}; using the init message's`);
    return atInit;
  }
}

// connectors answers `connectors`: the MCP servers in the owner's Claude Code settings and how each
// is doing, from a query that never gets a prompt, so no model call is made. A server is pending
// right after start: wait until none is, at most 5 s. Configs can carry sign-in headers: they go to
// reefd only, never to stderr.
async function connectors(id: number, p: ConnectorsParams): Promise<void> {
  const idle = (async function* () {
    await new Promise<never>(() => {});
  })();
  let answer: Message;
  const probe = query({
    prompt: idle,
    options: {
      settingSources: ["user"],
      tools: [],
      cwd: p.cwd,
      env: p.env,
      pathToClaudeCodeExecutable: p.pathToClaudeCodeExecutable,
    },
  });
  try {
    let found = await probe.mcpServerStatus();
    for (let i = 0; i < 50 && found.some((s) => s.status === "pending"); i++) {
      await new Promise((resolve) => setTimeout(resolve, 100));
      found = await probe.mcpServerStatus();
    }
    const result: ConnectorsResult = {
      connectors: found.map((s) => ({ name: s.name, status: s.status, config: s.config })),
    };
    answer = { jsonrpc: Version, id, result };
  } catch (e) {
    answer = { jsonrpc: Version, id, error: { code: -32000, message: String(e) } };
  } finally {
    probe.close();
  }
  process.stdout.write(`${JSON.stringify(answer)}\n`, () => process.exit(0));
}

// options are reefd's options as given, plus what only the engine can make: callbacks that ask
// reefd.
function options(p: RunParams): Options {
  return {
    ...(p.options as Options),
    canUseTool: (toolName, input, { toolUseID }) =>
      ask(MethodCanUseTool, {
        toolName,
        input,
        toolUseID,
      } satisfies CanUseToolParams) as Promise<PermissionResult>,
    hooks: hooks(p.hooks ?? []),
    mcpServers: { ...(p.options as Options).mcpServers, ...servers(p.servers ?? []) },
    mcpServersDelivery: "initialize",
  };
}

// servers serves reefd's tools in-process. The low-level handlers send each inputSchema as given:
// the SDK's tool() takes Zod and would rewrite it.
function servers(ss: Server[]): Options["mcpServers"] {
  const out: Record<string, McpSdkServerConfigWithInstance> = {};
  for (const s of ss) {
    const instance = new McpServer(
      { name: s.name, version: "1.0.0" },
      { capabilities: { tools: {} } },
    );
    instance.server.setRequestHandler(ListToolsRequestSchema, () => ({
      tools: s.tools.map((t) => ({
        name: t.name,
        description: t.description,
        inputSchema: t.inputSchema as { type: "object" },
        _meta: { "anthropic/alwaysLoad": true },
      })),
    }));
    instance.server.setRequestHandler(
      CallToolRequestSchema,
      async (r) =>
        (await ask(MethodCallTool, {
          server: s.name,
          tool: r.params.name,
          input: r.params.arguments ?? {},
        } satisfies CallToolParams)) as CallToolResult,
    );
    out[s.name] = { type: "sdk", name: s.name, instance };
  }
  return out;
}

// hooks wires each matcher to one callback that asks reefd.
function hooks(ms: HookMatcher[]): Options["hooks"] {
  const out: Partial<Record<HookEvent, HookCallbackMatcher[]>> = {};
  for (const m of ms) {
    const event = m.event as HookEvent;
    out[event] ??= [];
    out[event].push({
      matcher: m.matcher,
      hooks: [
        async (input, toolUseID) =>
          (await ask(MethodHook, {
            event: m.event,
            matcher: m.matcher,
            input,
            toolUseID,
          } satisfies HookParams)) as HookJSONOutput,
      ],
    });
  }
  return out;
}

// ask sends a request to reefd and waits for its answer's result.
function ask(method: string, params: unknown): Promise<unknown> {
  const id = nextId++;
  const answer = new Promise<Message>((resolve, reject) => waiting.set(id, { resolve, reject }));
  send({ jsonrpc: Version, id, method, params });
  return answer.then((m) => {
    if (m.error) throw new Error(m.error.message);
    return m.result;
  });
}

function settle(m: Message): void {
  const w = waiting.get(m.id ?? 0);
  waiting.delete(m.id ?? 0);
  w?.resolve(m);
}

// resetsAt is the SDK's: unix seconds.
function toRunResult(
  r: SDKResultMessage,
  down: ServerStatus[],
  error?: string,
  resetsAt?: number,
): RunResult {
  return {
    sessionId: r.session_id,
    subtype: r.subtype,
    isError: r.is_error,
    result: r.subtype === "success" ? r.result : "",
    numTurns: r.num_turns,
    durationMs: r.duration_ms,
    totalCostUsd: r.total_cost_usd,
    usage: r.usage,
    error,
    rateLimitResetsAt: resetsAt === undefined ? undefined : new Date(resetsAt * 1000).toISOString(),
    down,
  };
}

function send(m: Message): void {
  process.stdout.write(`${JSON.stringify(m)}\n`);
}

async function* lines(s: ReadableStream<Uint8Array>): AsyncGenerator<string> {
  const decoder = new TextDecoder();
  let buf = "";
  for await (const chunk of s) {
    buf += decoder.decode(chunk, { stream: true });
    let i = buf.indexOf("\n");
    while (i >= 0) {
      const line = buf.slice(0, i).trim();
      buf = buf.slice(i + 1);
      if (line) yield line;
      i = buf.indexOf("\n");
    }
  }
}

await main();
