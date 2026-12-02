import type { Tone } from "./format";
import type { ApprovalState } from "./types";

export const stateTone: Record<ApprovalState, Tone> = {
  pending: "held",
  approved: "run",
  used: "allow",
  denied: "deny",
  expired: "neutral",
  stale: "fail",
};

export const stateHelp: Record<ApprovalState, string> = {
  pending: "waiting for an approver",
  approved: "approved; the agent hasn't retried yet",
  used: "approved and run (single use)",
  denied: "denied by an approver",
  expired: "nobody decided within 10 minutes",
  stale: "the target changed after the request",
};
