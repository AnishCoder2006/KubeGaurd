import type { Metadata } from "next";
import { cookies, headers } from "next/headers";
import { Geist, Geist_Mono } from "next/font/google";
import { MotionRoot } from "@/components/motion";
import { THEME_COOKIE, parseTheme } from "@/lib/theme";
import "./globals.css";

// Geist + Geist Mono, the pairing taste-skill deals for developer tools. Self-hosted by next/font
// at build time: no request to Google from the browser (the CSP allows fonts from 'self' only).
const sans = Geist({ subsets: ["latin"], variable: "--font-geist", display: "swap" });
const mono = Geist_Mono({ subsets: ["latin"], variable: "--font-geist-mono", display: "swap" });

export const metadata: Metadata = {
  title: { default: "KubeGuard console", template: "%s · KubeGuard" },
  description: "Live decisions, approvals, tool pins and the audit log of the KubeGuard gateway",
};

export default async function RootLayout({ children }: { children: React.ReactNode }) {
  // The theme someone picked (a cookie, so the server renders it: no flash and no inline script).
  // Without one, CSS follows the system setting.
  const theme = parseTheme((await cookies()).get(THEME_COOKIE)?.value);
  const nonce = (await headers()).get("x-nonce") ?? undefined;
  return (
    <html lang="en" className={`${sans.variable} ${mono.variable} ${theme ?? ""}`}>
      <body className="min-h-screen font-sans text-[15px] leading-normal">
        <MotionRoot nonce={nonce}>
          {children}
        </MotionRoot>
      </body>
    </html>
  );
}
