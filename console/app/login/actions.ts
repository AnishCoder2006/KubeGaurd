"use server";

import { redirect } from "next/navigation";
import { GatewayError, gateway } from "@/lib/gateway";
import { clearSession, setSession } from "@/lib/session";

// Server Actions check the request's Origin against the host, so a cross-site form can't post here.

export async function login(_prev: { error: string }, form: FormData): Promise<{ error: string }> {
  const key = String(form.get("key") ?? "").trim();
  if (!key) return { error: "Enter your approver key." };
  try {
    const me = await gateway.whoami(key);
    await setSession({ key, approver: me.approver });
  } catch (e) {
    await new Promise((r) => setTimeout(r, 500)); // slow down guessing
    if (e instanceof GatewayError && e.status === 401) {
      return { error: "Not an approver key. Agent keys can't sign in here." };
    }
    return { error: e instanceof GatewayError ? `Gateway: ${e.message}` : "Sign-in failed." };
  }
  redirect("/overview");
}

export async function logout() {
  await clearSession();
  redirect("/login");
}
