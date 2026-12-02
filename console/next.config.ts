import type { NextConfig } from "next";

// Security headers that don't depend on the request; the CSP (with a per-request nonce) is set in
// proxy.ts.
const nextConfig: NextConfig = {
  output: "standalone", // small runtime image: server.js + only the files it needs
  poweredByHeader: false,
  reactStrictMode: true,
  async headers() {
    return [
      {
        source: "/:path*",
        headers: [
          { key: "X-Frame-Options", value: "DENY" },
          { key: "X-Content-Type-Options", value: "nosniff" },
          { key: "Referrer-Policy", value: "no-referrer" },
          { key: "Permissions-Policy", value: "camera=(), microphone=(), geolocation=()" },
          { key: "Cache-Control", value: "no-store" },
        ],
      },
    ];
  },
};

export default nextConfig;
