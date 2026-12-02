"use server";

/* eslint-disable @typescript-eslint/no-unused-vars -- useActionState passes the previous state first */

import { revalidatePath } from "next/cache";
import { redirect } from "next/navigation";
import { GatewayError, gateway } from "@/lib/gateway";
import { getSession } from "@/lib/session";

// Approve or deny through the gateway's own CSRF-protected endpoint, as the signed-in approver.
// The gateway audits the decision before it takes effect.
export async function decide(id: string, approve: boolean, _prev: { error: string }): Promise<{ error: string }> {
  const session = await getSession();
  if (!session) redirect("/login");
  try {
    await gateway.decide(session.key, id, approve);
  } catch (e) {
    return { error: e instanceof GatewayError ? e.message : "The decision could not be recorded." };
  }
  revalidatePath(`/approvals/${id}`);
  revalidatePath("/approvals");
  return { error: "" };
}
