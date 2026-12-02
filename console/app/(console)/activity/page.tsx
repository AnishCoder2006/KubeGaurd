import { redirect } from "next/navigation";
import { LiveActivity } from "@/components/live-activity";
import { Notice, PageHeader } from "@/components/ui";
import { attempt } from "@/lib/attempt";
import { config } from "@/lib/config";
import { gateway } from "@/lib/gateway";
import { getSession } from "@/lib/session";
import type { AuditEntry } from "@/lib/types";

export const metadata = { title: "Live activity" };

export default async function ActivityPage() {
  const session = await getSession();
  if (!session) redirect("/login");
  const [initial, error] = await attempt(gateway.audit(session.key, { limit: "200" }), [] as AuditEntry[]);
  return (
    <>
      <PageHeader
        eyebrow="Streaming from the audit log"
        title="Live activity"
        description="Every decision the gateway makes, the moment it is written: calls allowed, held for a human or refused, human decisions, tainted sessions and redacted output. Select a row for the full story."
      />
      {error && <Notice>Could not load recent activity: {error}</Notice>}
      <LiveActivity initial={initial} grafanaUrl={config.grafanaUrl} />
    </>
  );
}
