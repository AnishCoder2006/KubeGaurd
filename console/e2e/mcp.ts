// A minimal MCP client (Streamable HTTP, JSON-RPC) that plays the agent in the end-to-end tests.
// It talks to the gateway's agent endpoint with an agent key, the way a real agent would.

const PROTOCOL = "2025-06-18";

export class McpSession {
  private id = "";
  private nextId = 1;

  constructor(
    private url: string,
    private key: string,
  ) {}

  private async rpc(method: string, params: unknown, notify = false): Promise<unknown> {
    const body: Record<string, unknown> = { jsonrpc: "2.0", method, params };
    const id = notify ? undefined : this.nextId++;
    if (id !== undefined) body.id = id;
    const res = await fetch(this.url, {
      method: "POST",
      headers: {
        Authorization: `Bearer ${this.key}`,
        "Content-Type": "application/json",
        Accept: "application/json, text/event-stream",
        "MCP-Protocol-Version": PROTOCOL,
        ...(this.id ? { "Mcp-Session-Id": this.id } : {}),
      },
      body: JSON.stringify(body),
    });
    if (!res.ok) throw new Error(`${method}: HTTP ${res.status} ${await res.text()}`);
    this.id = res.headers.get("Mcp-Session-Id") ?? this.id;
    if (notify) return null;
    const text = await res.text();
    // The answer is either plain JSON or an SSE stream with "data:" lines.
    const messages = (res.headers.get("Content-Type") ?? "").includes("text/event-stream")
      ? text.split("\n").filter((l) => l.startsWith("data:")).map((l) => JSON.parse(l.slice(5)))
      : [JSON.parse(text)];
    const reply = messages.find((m) => m.id === id);
    if (!reply) throw new Error(`${method}: no reply in ${text.slice(0, 200)}`);
    if (reply.error) throw new Error(`${method}: ${JSON.stringify(reply.error)}`);
    return reply.result;
  }

  async connect(): Promise<this> {
    await this.rpc("initialize", {
      protocolVersion: PROTOCOL,
      capabilities: {},
      clientInfo: { name: "kubeguard-console-e2e", version: "0.1.0" },
    });
    await this.rpc("notifications/initialized", {}, true);
    return this;
  }

  // Calls a tool and returns the text of its result.
  async call(name: string, args: Record<string, unknown>): Promise<{ text: string; isError: boolean }> {
    const result = (await this.rpc("tools/call", { name, arguments: args })) as {
      content?: { type: string; text?: string }[];
      isError?: boolean;
    };
    const text = (result.content ?? []).map((c) => c.text ?? "").join("");
    return { text, isError: !!result.isError };
  }

  async close() {
    if (!this.id) return;
    await fetch(this.url, {
      method: "DELETE",
      headers: { Authorization: `Bearer ${this.key}`, "Mcp-Session-Id": this.id, "MCP-Protocol-Version": PROTOCOL },
    }).catch(() => undefined);
  }
}
