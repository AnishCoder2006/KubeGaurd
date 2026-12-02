// Liveness/readiness for Kubernetes probes. Doesn't need a session or the gateway.
export const dynamic = "force-dynamic";

export function GET() {
  return new Response("ok", { headers: { "Content-Type": "text/plain" } });
}
