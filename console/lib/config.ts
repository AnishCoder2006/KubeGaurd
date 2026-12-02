import "server-only";

// Settings, from the environment (the Helm chart sets them).
export const config = {
  // The gateway's approval server (approval page + console API), reached from the console server.
  gatewayUrl: (process.env.GATEWAY_URL ?? "http://localhost:8090").replace(/\/$/, ""),
  // Grafana, for "open trace" and dashboard links in the browser. Optional.
  grafanaUrl: (process.env.GRAFANA_URL ?? "").replace(/\/$/, ""),
  // Mark the session cookie Secure (set when the console is served over HTTPS).
  cookieSecure: process.env.COOKIE_SECURE === "true",
  sessionHours: Number(process.env.SESSION_HOURS ?? 8),
};
