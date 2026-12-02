// Shapes of the gateway's console API (gateway/internal/approval, gateway/internal/audit).

export type NormalizedRequest = {
  tool: string;
  verb: string;
  apiVersion?: string;
  kind: string;
  subresource?: string;
  namespace?: string;
  name?: string;
  flags?: string[];
};

export type AuditEntry = {
  time: string;
  agent: string;
  tool: string;
  requests?: NormalizedRequest[];
  decision: string;
  rule: string;
  policy_version: string;
  outcome: string;
  approval_id?: string;
  approver?: string;
  session?: string;
  fingerprint?: string;
  redactions?: number;
  truncated?: boolean;
  trace_id?: string;
  prev: string;
  hash: string;
};

export type GatewayInfo = { version: string; policy_version: string; upstream: string };

export type Summary = {
  window: string;
  calls: number;
  allowed: number;
  denied: number;
  held: number;
  run_after_approval: number;
  upstream_errors: number;
  redacted: number;
  tainted_sessions: number;
  human_approved: number;
  human_denied: number;
  pending_now: number;
  quarantined_now: number;
  tools_pinned: number;
  gateway: GatewayInfo;
  series: Bucket[];
  deny_rules: { rule: string; count: number }[];
};

export type Bucket = { start: string; allowed: number; run_after_approval: number; held: number; denied: number };

export type ApprovalState = "pending" | "approved" | "denied" | "used" | "expired" | "stale";

export type ApprovalRequest = {
  id: string;
  call_id: string;
  agent: string;
  tool: string;
  rule: string;
  policy_version: string;
  resource_version: string;
  requests: NormalizedRequest[] | null;
  detail: string;
  state: ApprovalState;
  approver?: string;
  created_at: string;
  expires_at: string;
  decided_at?: string;
  used_at?: string;
};

export type ApprovalView = ApprovalRequest & { csrf: string; expired: boolean; Flags: string[] | null };

export type ToolView = {
  name: string;
  fingerprint: string;
  trusted: boolean;
  reason?: string;
  pinned_definition?: string;
  current_definition: string;
  approved_by?: string;
  diff: string;
  csrf: string;
};

export type VerifyResult = { ok: boolean; lines: number; error?: string };
