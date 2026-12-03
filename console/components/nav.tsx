"use client";

import Link from "next/link";
import { usePathname } from "next/navigation";
import { useState } from "react";
import { Activity, ArrowUpRight, ClipboardCheck, FileClock, Fingerprint, LayoutGrid, ScrollText } from "lucide-react";
import { Highlight, HighlightItem } from "@animate-ui/react/primitives/effects/highlight";
import { Num, snappy } from "./motion";

const items = [
  { href: "/overview", label: "Overview", icon: LayoutGrid },
  { href: "/activity", label: "Live activity", icon: Activity },
  { href: "/approvals", label: "Approvals", icon: ClipboardCheck, count: "pending", tone: "bg-held text-ink" },
  { href: "/tools", label: "Tool pins", icon: Fingerprint, count: "quarantined", tone: "bg-deny text-white" },
  { href: "/rules", label: "Rules", icon: ScrollText },
  { href: "/audit", label: "Audit log", icon: FileClock },
] as const;

// The sidebar. The highlight (Animate UI Highlight) follows the pointer and rests on the open page;
// waiting counts roll when they change and pop in when they appear.
export function Nav({ grafanaUrl, pending, quarantined }: { grafanaUrl: string; pending: number; quarantined: number }) {
  const path = usePathname();
  const counts = { pending, quarantined };
  const current = items.find(({ href }) => (path === href || path.startsWith(href + "/")))?.href ?? null;
  const [hovered, setHovered] = useState<string | null>(null);
  return (
    <nav aria-label="Console" className="space-y-0.5">
      {/* The highlight follows the pointer across the items and slides back to the open page. */}
      <Highlight controlledItems value={hovered ?? current} className="inset-0 rounded-sm bg-inv-2" transition={snappy}>
        {items.map((it) => {
          const { href, label, icon: Icon } = it;
          const active = href === current;
          const count = "count" in it ? counts[it.count] : 0;
          return (
            <HighlightItem key={href} value={href} onMouseEnter={() => setHovered(href)} onMouseLeave={() => setHovered(null)}>
              <Link
                href={href}
                aria-current={active ? "page" : undefined}
                className={`group relative flex h-9 items-center gap-3 rounded-sm px-3 text-[14px] transition-colors duration-150 ${
                  active ? "text-inv-ink" : "text-inv-muted hover:text-inv-ink"
                }`}
              >
                <Icon className={`h-4 w-4 ${active ? "text-inv-ink" : "text-inv-muted group-hover:text-inv-ink"}`} aria-hidden strokeWidth={1.75} />
                <span className="flex-1">{label}</span>
                {count > 0 && "tone" in it && (
                  <span
                    key={it.count}
                    className={`pop tabular min-w-5 rounded-sm px-1.5 text-center text-[12px] font-semibold leading-5 ${it.tone}`}
                    aria-label={`${count} waiting`}
                  >
                    <Num value={count} />
                  </span>
                )}
              </Link>
            </HighlightItem>
          );
        })}
      </Highlight>
      {grafanaUrl && (
        <a
          href={`${grafanaUrl}/d/kubeguard`}
          target="_blank"
          rel="noreferrer"
          className="group flex h-9 items-center gap-3 rounded-sm px-3 text-[14px] text-inv-muted transition-colors duration-150 hover:bg-inv-2/60 hover:text-inv-ink"
        >
          <ArrowUpRight className="h-4 w-4" aria-hidden strokeWidth={1.75} />
          <span className="flex-1">Grafana</span>
          <span className="text-[12px] text-inv-muted">metrics</span>
        </a>
      )}
    </nav>
  );
}
