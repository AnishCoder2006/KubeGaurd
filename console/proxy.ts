import { NextResponse, type NextRequest } from "next/server";

// Runs before every page and route (Next.js "proxy", formerly middleware):
// - a strict Content Security Policy with a fresh nonce per request (Next.js adds the nonce to its
//   own scripts); no inline scripts, no <style> without the nonce, no framing;
// - an early redirect to /login when there is no session cookie (the landing page is public). This
//   is only a fast path: every page and API route still verifies the session itself
//   (lib/session.ts), and the gateway checks the approver key on every call.

// The landing page holds no data; /assets holds its static moment scripts (public/assets).
const PUBLIC = ["/login", "/api/healthz", "/assets"];

export function proxy(request: NextRequest) {
  const { pathname } = request.nextUrl;
  const open = pathname === "/" || PUBLIC.some((p) => pathname === p || pathname.startsWith(p + "/"));
  if (!open && !request.cookies.has("kg_session")) {
    if (pathname.startsWith("/api/")) return new NextResponse("sign in first", { status: 401 });
    const url = request.nextUrl.clone();
    url.pathname = "/login";
    url.search = "";
    return NextResponse.redirect(url);
  }

  const nonce = Buffer.from(crypto.randomUUID()).toString("base64");
  const dev = process.env.NODE_ENV === "development";
  const csp = [
    "default-src 'self'",
    `script-src 'self' 'nonce-${nonce}' 'strict-dynamic'${dev ? " 'unsafe-eval'" : ""}`,
    // Stylesheets and <style> elements need the nonce. Style *attributes* are allowed: Motion
    // (Animate UI) writes animation state into them, also in the server HTML. They can't run
    // script; scripts stay nonce-only.
    `style-src 'self' 'nonce-${nonce}'`,
    `style-src-elem 'self' 'nonce-${nonce}'`,
    "style-src-attr 'unsafe-inline'",
    "img-src 'self' data:",
    "font-src 'self'",
    "connect-src 'self'",
    "object-src 'none'",
    "base-uri 'self'",
    "form-action 'self'",
    "frame-ancestors 'none'",
  ].join("; ");

  const headers = new Headers(request.headers);
  headers.set("x-nonce", nonce);
  headers.set("Content-Security-Policy", csp);
  const response = NextResponse.next({ request: { headers } });
  response.headers.set("Content-Security-Policy", csp);
  return response;
}

export const config = {
  matcher: [
    // Everything except static assets and Next.js prefetches.
    {
      source: "/((?!_next/static|_next/image|favicon.ico).*)",
      missing: [
        { type: "header", key: "next-router-prefetch" },
        { type: "header", key: "purpose", value: "prefetch" },
      ],
    },
  ],
};
