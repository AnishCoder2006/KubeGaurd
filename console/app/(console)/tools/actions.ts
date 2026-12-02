"use server";

/* eslint-disable @typescript-eslint/no-unused-vars -- useActionState passes the previous state first */

import { revalidatePath } from "next/cache";
import { redirect } from "next/navigation";
import { GatewayError, gateway } from "@/lib/gateway";
import { getSession } from "@/lib/session";

// Trust one exact new definition of a quarantined tool (audited by the gateway as tool-approved).
export async function trustTool(name: string, fingerprint: string, _prev: { error: string }): Promise<{ error: string }> {
  const session = await getSession();
  if (!session) redirect("/login");
  try {
    await gateway.trustTool(session.key, name, fingerprint);
  } catch (e) {
    return { error: e instanceof GatewayError ? e.message : "Could not trust the tool." };
  }
  revalidatePath("/tools");
  return { error: "" };
}
