import { redirect } from "next/navigation";
import { LogOut } from "lucide-react";
import { Logo } from "@/components/logo";
import { Nav } from "@/components/nav";
import { ThemeToggle } from "@/components/theme-toggle";
import { config } from "@/lib/config";
import { GatewayError, gateway } from "@/lib/gateway";
import { getSession } from "@/lib/session";
import type { GatewayInfo } from "@/lib/types";
import { logout } from "../login/actions";

export const dynamic = "force-dynamic";

export default async function ConsoleLayout({ children }: { children: React.ReactNode }) {
  const session = await getSession();
  if (!session) redirect("/login");

  let info: GatewayInfo | null = null;
  let pending = 0;
  let quarantined = 0;
  try {
    const sum = await gateway.summary(session.key, "1h", 1);
    info = sum.gateway;
    pending = sum.pending_now;
    quarantined = sum.quarantined_now;
  } catch (e) {
    // A key that stopped working (rotated, removed) ends the session.
    if (e instanceof GatewayError && e.status === 401) redirect("/login");
  }

  return (
    <div className="flex min-h-screen">
      <aside className="sticky top-0 flex h-screen w-60 shrink-0 flex-col bg-inv px-3 py-5 text-inv-ink">
        <div className="mb-8 flex items-center gap-2.5 px-3">
          <Logo className="h-7 w-7 text-inv-ink" />
          <div className="leading-tight">
            <div className="text-[15px] font-semibold tracking-[-0.01em]">KubeGuard</div>
            <div className="text-[12px] text-inv-muted">Approver console</div>
          </div>
        </div>
        <Nav grafanaUrl={config.grafanaUrl} pending={pending} quarantined={quarantined} />
        <div className="mt-auto border-t border-white/10 px-3 pt-4">
          <div className="flex items-center gap-3">
            <span className="flex h-8 w-8 items-center justify-center rounded-sm bg-inv-2 text-[13px] font-semibold uppercase">
              {session.approver.slice(0, 1)}
            </span>
            <div className="min-w-0 flex-1 leading-tight">
              <div className="truncate text-[14px] font-medium">{session.approver}</div>
              <div className="text-[12px] text-inv-muted">Approver</div>
            </div>
            <form action={logout}>
              <button
                aria-label="Sign out"
                title="Sign out"
                className="press flex h-8 w-8 items-center justify-center rounded-sm text-inv-muted hover:bg-inv-2 hover:text-inv-ink"
              >
                <LogOut className="h-4 w-4" aria-hidden strokeWidth={1.75} />
              </button>
            </form>
          </div>
        </div>
      </aside>

      <div className="flex min-w-0 flex-1 flex-col">
        <header className="flex h-14 items-center justify-between gap-4 border-b border-line px-8 text-[13px] text-muted">
          {info ? (
            <div className="flex min-w-0 items-center gap-2">
              <span aria-hidden className="h-2 w-2 rounded-full bg-allow" />
              <span className="font-medium text-ink">Gateway online</span>
              <span aria-hidden>·</span>
              <span className="truncate font-mono text-[12px]">
                policy {info.policy_version} · {info.upstream} · build {info.version}
              </span>
            </div>
          ) : (
            <div className="flex items-center gap-2">
              <span aria-hidden className="h-2 w-2 rounded-full bg-deny" />
              <span className="font-medium text-deny-ink">Gateway unreachable</span>
            </div>
          )}
          <div className="flex items-center gap-4">
            <span className="hidden font-mono text-[12px] md:block">{config.gatewayUrl.replace(/^https?:\/\//, "")}</span>
            <ThemeToggle />
          </div>
        </header>
        <main className="min-w-0 flex-1 px-8 pb-16 pt-8">
          <div className="mx-auto max-w-[1280px]">{children}</div>
        </main>
      </div>
    </div>
  );
}
