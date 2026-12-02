import type { AuditEntry, NormalizedRequest } from "./types";

// Display helpers shared by server and client components.

export type Tone = "allow" | "run" | "held" | "deny" | "taint" | "fail" | "neutral" | "accent";

// What an audit entry means to a person reading the feed.
export function outcomeLabel(e: Pick<AuditEntry, "outcome" | "decision">): { label: string; tone: Tone } {
  switch (e.outcome) {
    case "forwarded":
      return e.decision === "allow" ? { label: "Allowed", tone: "allow" } : { label: "Ran after approval", tone: "run" };
    case "denied":
      return { label: "Denied", tone: "deny" };
    case "approval-required":
      return { label: "Held for approval", tone: "held" };
    case "approval-pending":
      return { label: "Still waiting", tone: "held" };
    case "approved":
      return { label: "Human approved", tone: "run" };
    case "rejected-by-approver":
      return { label: "Human denied", tone: "deny" };
    case "upstream-error":
      return { label: "Failed upstream", tone: "fail" };
    case "output-filtered":
      return { label: "Output redacted", tone: "neutral" };
    case "session-tainted":
      return { label: "Session tainted", tone: "taint" };
    case "tool-quarantined":
      return { label: "Tool quarantined", tone: "deny" };
    case "tool-approved":
      return { label: "Tool trusted", tone: "run" };
    case "decision-not-applied":
      return { label: "Decision not applied", tone: "neutral" };
    default:
      return { label: e.outcome, tone: "neutral" };
  }
}

// Plain-language meaning of each rule in policies/base.yaml and of the gateway's own refusals.
const RULES: Record<string, string> = {
  "deny-dangerous-content": "The manifest asks for something the agent may never create: privileged or host access, RBAC, admission control, CRDs, added capabilities or privilege escalation.",
  "deny-service-account-switch": "The pod names a service account, so it would run with that account's permissions instead of the agent's.",
  "deny-secret-access": "Secrets are off limits to agents, for reading and for writing.",
  "deny-gateway-namespace": "The gateway's own namespace (its policy, keys and audit log) is off limits.",
  "deny-delete-outside-sandbox": "Deletes are allowed only in the sandbox namespace.",
  "approve-tainted-writes": "This session has read untrusted text (logs or events), which could carry injected instructions, so every change it makes needs a human.",
  "approve-exec": "Running a command inside a pod can't be dry-run, so a human approves the exact command.",
  "approve-prod-writes": "Every change in prod-demo needs a human.",
  "approve-scale-to-zero": "Scaling to zero takes the workload down, so a human confirms it.",
  "allow-reads": "Reads are allowed.",
  "allow-sandbox-and-staging-writes": "Changes in sandbox and staging are allowed after a clean dry run.",
  default: "No rule allowed it, and anything not allowed is refused.",
  "rate-limit": "The agent went over its rate limit (a runaway loop?).",
  "not-in-role": "The agent's role doesn't include this tool.",
  "not-offered-upstream": "The MCP server doesn't offer this tool.",
  "tool-quarantined": "The tool's definition changed since it was reviewed, so calls to it are refused until an approver trusts the new one.",
  "tool-removed": "The MCP server no longer offers this tool.",
  "dry-run": "Kubernetes refused the change in a dry run as the agent (RBAC, Pod Security or admission policy).",
  normalize: "The gateway couldn't work out what the call would do, so it refused it.",
  "approval-already-used": "That approval was already used: each approval runs the call once.",
  "approval-expired": "The approval expired before the call was retried.",
  "approval-denied": "An approver denied this call.",
  "approval-stale": "The target object changed after the approval was given.",
  "untrusted-output": "This tool returns text anyone could have written; reading it taints the session.",
  "audit-unavailable": "The audit entry couldn't be written, so the call wasn't run.",
};

export function ruleMeaning(rule: string): string | undefined {
  return RULES[rule] ?? RULES[rule.split("+")[0]];
}

export function target(r: NormalizedRequest): string {
  const where = [r.namespace, r.name].filter(Boolean).join("/");
  const what = r.subresource ? `${r.kind}/${r.subresource}` : r.kind;
  return [r.verb, what, where].filter(Boolean).join(" ");
}

export function targets(reqs?: NormalizedRequest[] | null): string {
  return (reqs ?? []).map(target).join(", ");
}

export function flags(reqs?: NormalizedRequest[] | null): string[] {
  return [...new Set((reqs ?? []).flatMap((r) => r.flags ?? []))];
}

export function clock(iso: string): string {
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? iso : d.toLocaleTimeString("en-GB", { hour12: false });
}

export function dateTime(iso?: string): string {
  if (!iso || iso.startsWith("0001-")) return "";
  const d = new Date(iso);
  return Number.isNaN(d.getTime())
    ? iso
    : d.toLocaleString("en-GB", { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit", second: "2-digit", hour12: false });
}

export function ago(iso: string, now = Date.now()): string {
  const s = Math.max(0, Math.round((now - new Date(iso).getTime()) / 1000));
  if (s < 60) return `${s}s ago`;
  if (s < 3600) return `${Math.floor(s / 60)}m ago`;
  if (s < 86400) return `${Math.floor(s / 3600)}h ago`;
  return `${Math.floor(s / 86400)}d ago`;
}

export function short(s?: string, n = 8): string {
  return s ? s.slice(0, n) : "";
}

export function pct(part: number, whole: number): string {
  if (!whole) return "0%";
  const v = (part / whole) * 100;
  return `${v < 10 && v > 0 ? v.toFixed(1) : Math.round(v)}%`;
}

// A Grafana Explore link that opens one trace in Tempo (datasource uid "tempo").
export function traceUrl(grafanaUrl: string, traceId?: string): string | null {
  if (!grafanaUrl || !traceId) return null;
  const panes = {
    a: {
      datasource: "tempo",
      queries: [{ refId: "A", datasource: { type: "tempo", uid: "tempo" }, queryType: "traceql", query: traceId }],
      range: { from: "now-6h", to: "now" },
    },
  };
  return `${grafanaUrl}/explore?schemaVersion=1&orgId=1&panes=${encodeURIComponent(JSON.stringify(panes))}`;
}
