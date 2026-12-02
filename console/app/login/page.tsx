import Link from "next/link";
import { redirect } from "next/navigation";
import { ArrowLeft, Clock3, Link2, ShieldCheck } from "lucide-react";
import { Logo } from "@/components/logo";
import { ThemeToggle } from "@/components/theme-toggle";
import { getSession } from "@/lib/session";
import { DecisionTicker } from "./ticker";
import { LoginForm } from "./login-form";

export const dynamic = "force-dynamic";
export const metadata = { title: "Sign in" };

const points = [
  {
    icon: ShieldCheck,
    title: "Checked before the cluster",
    text: "Every MCP tool call is read, checked against policy and dry-run first.",
  },
  {
    icon: Clock3,
    title: "Risky changes wait for you",
    text: "Exec, production writes and writes after reading logs stop here for 10 minutes.",
  },
  {
    icon: Link2,
    title: "A log nobody can quietly edit",
    text: "Each decision is hash-chained into the audit log before the gateway acts.",
  },
];

export default async function LoginPage() {
  if (await getSession()) redirect("/overview");
  return (
    <main className="grid min-h-screen lg:grid-cols-[1.08fr_1fr]">
      <section className="relative flex flex-col overflow-hidden bg-inv px-8 py-8 text-inv-ink lg:px-14 lg:py-12">
        {/* a soft teal light in one corner of the dark panel */}
        <div aria-hidden className="pointer-events-none absolute -right-40 -top-40 h-[520px] w-[520px] rounded-full bg-accent/20 blur-[120px]" />
        <div className="stagger relative flex flex-1 flex-col">
          <Link href="/" className="flex items-center gap-3 self-start">
            <Logo className="h-8 w-8 text-inv-ink" />
            <span className="text-[17px] font-semibold tracking-[-0.01em]">KubeGuard</span>
          </Link>
          <h1 className="mt-14 max-w-[30rem] text-[40px] font-medium leading-[1.04] tracking-[-0.04em] lg:text-[48px]">
            The checkpoint between AI agents and your cluster.
          </h1>
          <ul className="mt-10 grid gap-3">
            {points.map(({ icon: Icon, title, text }) => (
              <li key={title} className="flex gap-4 rounded-lg border border-white/10 bg-white/[0.04] p-4 backdrop-blur-sm">
                <span className="flex h-9 w-9 shrink-0 items-center justify-center rounded-md bg-accent/15 text-accent">
                  <Icon className="h-[18px] w-[18px]" aria-hidden strokeWidth={1.75} />
                </span>
                <div>
                  <div className="text-[15px] font-medium text-inv-ink">{title}</div>
                  <p className="mt-0.5 text-[14px] leading-relaxed text-inv-muted">{text}</p>
                </div>
              </li>
            ))}
          </ul>
          <DecisionTicker />
        </div>
      </section>

      <section className="relative flex items-center justify-center bg-ground px-6 py-20">
        <div className="absolute inset-x-6 top-6 flex items-center justify-between lg:inset-x-10">
          <Link href="/" className="press inline-flex h-9 items-center gap-2 rounded-sm px-2 text-[14px] text-muted hover:text-ink">
            <ArrowLeft className="h-4 w-4" aria-hidden /> Home
          </Link>
          <ThemeToggle />
        </div>
        <div className="stagger w-full max-w-[420px]">
          <div className="rounded-lg border border-line bg-panel p-8 shadow-[0_24px_60px_-32px_rgb(0_0_0/0.35)]">
            <h2 className="text-[28px] font-medium tracking-[-0.035em] text-ink">Sign in</h2>
            <p className="mt-2 text-[15px] leading-relaxed text-muted">
              Use your approver key. Agent keys can&apos;t sign in here: an agent never approves its own calls.
            </p>
            <LoginForm />
          </div>
          <div className="mt-4 rounded-lg border border-line bg-panel/60 p-5 text-[13px] leading-relaxed text-muted">
            Approver keys are listed by hash in <code className="font-mono text-ink-2">policies/agents.yaml</code> and made with{" "}
            <code className="font-mono text-ink-2">go run ./cmd/keygen</code>. Your key stays on the console server in an encrypted cookie,
            and the gateway checks it on every request.
          </div>
        </div>
      </section>
    </main>
  );
}
