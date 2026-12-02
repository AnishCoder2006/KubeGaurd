"use client";

import { useActionState } from "react";
import { ShieldCheck } from "lucide-react";
import { Button } from "@/components/ui";
import { trustTool } from "./actions";

export function TrustButton({ name, fingerprint }: { name: string; fingerprint: string }) {
  const [state, action, pending] = useActionState(trustTool.bind(null, name, fingerprint), { error: "" });
  return (
    <form action={action} className="space-y-2">
      <Button variant="primary" disabled={pending}>
        <ShieldCheck className="h-4 w-4" aria-hidden /> {pending ? "Saving" : "Trust this definition"}
      </Button>
      {state.error && (
        <p role="alert" className="text-[14px] text-deny-ink">
          {state.error}
        </p>
      )}
    </form>
  );
}
