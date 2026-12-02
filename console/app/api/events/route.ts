import { config } from "@/lib/config";
import { getSession } from "@/lib/session";

// Relays the gateway's audit stream (Server-Sent Events) to the browser, adding the approver key
// on the server side. The browser only ever connects to this origin.

export const dynamic = "force-dynamic";

export async function GET(request: Request) {
  const session = await getSession();
  if (!session) return new Response("sign in first", { status: 401 });

  let upstream: Response;
  try {
    upstream = await fetch(`${config.gatewayUrl}/api/v1/events`, {
      headers: { Authorization: `Bearer ${session.key}`, Accept: "text/event-stream" },
      cache: "no-store",
      signal: request.signal, // the browser leaving closes the gateway stream too
    });
  } catch {
    return new Response("gateway unreachable", { status: 502 });
  }
  if (!upstream.ok || !upstream.body) {
    return new Response("gateway refused the stream", { status: upstream.status === 401 ? 401 : 502 });
  }
  return new Response(upstream.body, {
    headers: {
      "Content-Type": "text/event-stream",
      "Cache-Control": "no-store",
      "X-Accel-Buffering": "no",
    },
  });
}
