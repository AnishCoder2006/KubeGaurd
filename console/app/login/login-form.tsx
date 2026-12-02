"use client";

import { useActionState } from "react";
import { ArrowRight } from "lucide-react";
import { Button } from "@/components/ui";
import { login } from "./actions";

export function LoginForm() {
  const [state, action, pending] = useActionState(login, { error: "" });
  return (
    <form action={action} className="mt-8 space-y-5">
      <div>
        <label htmlFor="key" className="block text-[14px] font-medium text-ink">
          Approver key
        </label>
        <input
          id="key"
          name="key"
          type="password"
          required
          autoComplete="current-password"
          aria-describedby={state.error ? "key-error" : undefined}
          className="mt-2 block h-12 w-full rounded-sm border border-line-strong bg-panel-2 px-4 font-mono text-[15px] text-ink outline-none transition-colors duration-150 focus:border-accent"
        />
        {state.error && (
          <p id="key-error" className="mt-2 text-[14px] text-deny-ink">
            {state.error}
          </p>
        )}
      </div>
      <Button type="submit" variant="primary" disabled={pending} className="h-12 w-full text-[15px]">
        {pending ? "Checking your key" : "Sign in"} {!pending && <ArrowRight className="h-4 w-4" aria-hidden />}
      </Button>
    </form>
  );
}
