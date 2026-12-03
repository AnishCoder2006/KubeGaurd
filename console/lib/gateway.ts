import "server-only";

import { config } from "./config";
import type {
  ApprovalRequest,
  ApprovalView,
  AuditEntry,
  BacktestResult,
  GatewayInfo,
  PolicyView,
  RuleInfo,
  Suggestions,
  Summary,
  ToolView,
  VerifyResult,
} from "./types";

// Server-side client for the gateway's approval server, acting with the signed-in approver's key.

export class GatewayError extends Error {
  constructor(
    public status: number,
    message: string,
  ) {
    super(message);
  }
}

async function call<T>(key: string, path: string, init: RequestInit = {}): Promise<T> {
  let res: Response;
  try {
    res = await fetch(config.gatewayUrl + path, {
      ...init,
      cache: "no-store",
      headers: { Authorization: `Bearer ${key}`, Accept: "application/json", ...init.headers },
    });
  } catch {
    throw new GatewayError(502, `gateway unreachable at ${config.gatewayUrl}`);
  }
  if (!res.ok) {
    const text = (await res.text()).trim();
    throw new GatewayError(res.status, text || res.statusText);
  }
  return (await res.json()) as T;
}

export const gateway = {
  whoami: (key: string) => call<{ approver: string; gateway: GatewayInfo }>(key, "/api/v1/whoami"),

  summary: (key: string, window = "1h", buckets = 60) =>
    call<Summary>(key, `/api/v1/summary?window=${encodeURIComponent(window)}&buckets=${buckets}`),

  audit: (key: string, params: Record<string, string | undefined> = {}) => {
    const q = new URLSearchParams();
    for (const [k, v] of Object.entries(params)) if (v) q.set(k, v);
    return call<AuditEntry[]>(key, `/api/v1/audit?${q}`);
  },

  verify: (key: string) => call<VerifyResult>(key, "/api/v1/audit/verify"),

  approvals: (key: string, state: "pending" | "all", limit = 100) =>
    call<ApprovalRequest[]>(key, `/api/v1/approvals?state=${state}&limit=${limit}`),

  approval: async (key: string, id: string): Promise<ApprovalView | null> => {
    try {
      return await call<ApprovalView>(key, `/approvals/${encodeURIComponent(id)}`);
    } catch (e) {
      if (e instanceof GatewayError && e.status === 404) return null;
      throw e;
    }
  },

  // Decisions go through the same CSRF-protected endpoints as the approval page: read the token
  // for this approver and request, then POST it back.
  decide: async (key: string, id: string, approve: boolean): Promise<ApprovalRequest> => {
    const view = await gateway.approval(key, id);
    if (!view) throw new GatewayError(404, "no such approval request");
    return call<ApprovalRequest>(key, `/approvals/${encodeURIComponent(id)}/${approve ? "approve" : "deny"}`, {
      method: "POST",
      headers: { "Content-Type": "application/x-www-form-urlencoded" },
      body: new URLSearchParams({ csrf: view.csrf }).toString(),
    });
  },

  policy: (key: string) => call<PolicyView>(key, "/api/v1/policy"),

  suggestions: (key: string) => call<Suggestions>(key, "/api/v1/suggestions"),

  // Replays a draft rule against past calls; the gateway changes nothing.
  backtest: (key: string, draft: RuleInfo) =>
    call<BacktestResult>(key, "/api/v1/backtest", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(draft),
    }),

  tools: async (key: string): Promise<ToolView[]> => (await call<ToolView[] | null>(key, "/tools")) ?? [],

  trustTool: async (key: string, name: string, fingerprint: string) => {
    const tool = (await gateway.tools(key)).find((t) => t.name === name && t.fingerprint === fingerprint);
    if (!tool) throw new GatewayError(409, "that definition is no longer the quarantined one");
    return call<{ tool: string; fingerprint: string; approved_by: string }>(
      key,
      `/tools/${encodeURIComponent(name)}/approve`,
      {
        method: "POST",
        headers: { "Content-Type": "application/x-www-form-urlencoded" },
        body: new URLSearchParams({ fingerprint, csrf: tool.csrf }).toString(),
      },
    );
  },
};
