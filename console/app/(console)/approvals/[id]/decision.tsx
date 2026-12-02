"use client";

import { useActionState } from "react";
import { Check, X } from "lucide-react";
import { Button } from "@/components/ui";
import { decide } from "../actions";

export function Decision({ id }: { id: string }) {
  const [approveState, approve, approving] = useActionState(decide.bind(null, id, true), { error: "" });
  const [denyState, deny, denying] = useActionState(decide.bind(null, id, false), { error: "" });
  const error = approveState.error || denyState.error;
  return (
    <div className="space-y-3">
      <div className="grid grid-cols-2 gap-3">
        <form action={approve}>
          <Button variant="primary" className="w-full" disabled={approving || denying}>
            <Check className="h-4 w-4" aria-hidden /> {approving ? "Approving" : "Approve"}
          </Button>
        </form>
        <form action={deny}>
          <Button variant="danger" className="w-full" disabled={approving || denying}>
            <X className="h-4 w-4" aria-hidden /> {denying ? "Denying" : "Deny"}
          </Button>
        </form>
      </div>
      {error && (
        <p role="alert" className="text-[14px] text-deny-ink">
          {error}
        </p>
      )}
    </div>
  );
}
