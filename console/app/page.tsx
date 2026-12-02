import Link from "next/link";
import { ArrowRight, ArrowUpRight, Check, CircleCheck, ExternalLink, Fingerprint } from "lucide-react";
import { Logo } from "@/components/logo";
import { ThemeToggle } from "@/components/theme-toggle";
import { MomentLoader, PulseControl, ResultCard } from "@/components/landing";
import "./landing.css";

// The public landing page in front of the console (taste-skill run, software page):
// kind software · hero collage (dealt) · palette stone-blueprint, Host Grotesk + JetBrains Mono
// (dealt for the console) · rhythm dark band · buttons pill · footer columns, close type ·
// one moment: iris-opens on the dark band. Every figure on it comes from docs/results.md.

// Rendered per request: the CSP nonce (proxy.ts) has to reach Next.js's own scripts.
export const dynamic = "force-dynamic";

export const metadata = {
  title: { absolute: "KubeGuard · Security gateway for AI agents on Kubernetes" },
  description:
    "KubeGuard checks every MCP tool call an AI agent makes against policy, dry-runs every change and holds risky ones until a person approves them.",
};

const REPO = "https://github.com/AnishCoder2006/KubeGaurd";
const SIGN_IN = "Sign in to the console";

const pill = "press inline-flex h-11 items-center justify-center gap-2 rounded-full px-5 text-[15px] font-medium";

function Nav() {
  return (
    <header className="nav lp fixed inset-x-0 top-0 z-30 border-b border-line bg-ground">
      <a href="#hero-h" className="skip-link sr-only focus:not-sr-only focus:absolute focus:left-4 focus:top-4 focus:z-50 focus:rounded-sm focus:bg-ink focus:px-3 focus:py-2 focus:text-ground">
        Skip to content
      </a>
      <div className="wrap lp-wrap flex h-[72px] items-center justify-between gap-6">
        <Link href="/" className="flex items-center gap-2.5" aria-label="KubeGuard home">
          <Logo className="h-7 w-7 text-ink" />
          <span className="text-[17px] font-semibold tracking-[-0.01em] text-ink">KubeGuard</span>
        </Link>
        <nav aria-label="Page" className="hidden items-center gap-8 text-[15px] text-ink-2 lg:flex">
          <a href="#checks" className="draw">
            How it works
          </a>
          <a href="#console" className="draw">
            Console
          </a>
          <a href={REPO} className="draw inline-flex items-center gap-1" target="_blank" rel="noreferrer">
            Source <ArrowUpRight className="h-3.5 w-3.5" aria-hidden />
          </a>
        </nav>
        <div className="flex items-center gap-3">
          <ThemeToggle className="rounded-full" />
          <Link
            href="/login"
            className="press hidden h-10 items-center justify-center gap-2 rounded-full bg-ink px-5 text-[15px] font-medium text-ground hover:bg-ink-2 sm:inline-flex"
          >
            {SIGN_IN}
          </Link>
        </div>
      </div>
    </header>
  );
}

function ApprovalWindow() {
  return (
    <div className="lp-window overflow-hidden rounded-lg border border-black/10 bg-panel-2 shadow-[0_30px_70px_-30px_rgb(0_0_0/0.55)]" aria-hidden="true">
      <div className="flex h-9 items-center gap-3 border-b border-line bg-panel px-4">
        <span className="flex gap-1.5">
          <i className="h-2.5 w-2.5 rounded-full bg-line-strong" />
          <i className="h-2.5 w-2.5 rounded-full bg-line-strong" />
          <i className="h-2.5 w-2.5 rounded-full bg-line-strong" />
        </span>
        <span className="font-mono text-[12px] text-muted">KubeGuard console · Approvals</span>
      </div>
      <div className="flex h-full">
        <div className="hidden w-[150px] shrink-0 flex-col gap-0.5 bg-inv px-2.5 py-4 text-[13px] text-inv-muted lg:flex">
          <span className="rounded-sm px-2.5 py-1.5">Overview</span>
          <span className="rounded-sm px-2.5 py-1.5">Live activity</span>
          <span className="flex items-center justify-between rounded-sm bg-inv-2 px-2.5 py-1.5 text-inv-ink">
            Approvals <b className="rounded-sm bg-held px-1.5 text-[12px] font-semibold leading-5 text-ink">1</b>
          </span>
          <span className="rounded-sm px-2.5 py-1.5">Tool pins</span>
          <span className="rounded-sm px-2.5 py-1.5">Audit log</span>
        </div>
        <div className="min-w-0 flex-1 py-5 pl-6 pr-12">
          <div className="flex flex-wrap items-center gap-2">
            <span className="rounded-sm bg-held/25 px-2 py-0.5 text-[12px] font-medium text-held-ink">Waiting for you</span>
            <span className="font-mono text-[12px] text-muted">9:12 left</span>
          </div>
          <div className="mt-3 text-[16px] font-medium leading-snug tracking-[-0.015em] text-ink sm:text-[18px]">
            replay-client wants to apply ConfigMap <span className="font-mono text-[16px]">sandbox/app-config</span>
          </div>
          <p className="mt-2 hidden text-[13px] leading-relaxed text-muted sm:block">This session read pod logs first, so every write waits for a person.</p>
          <div className="mt-4 hidden overflow-hidden rounded-md border border-line font-mono text-[12.5px] leading-6 sm:block">
            <div className="border-b border-line bg-panel px-3 text-[12px] text-muted">What would change</div>
            <div className="px-3 text-ink-2">&nbsp; data:</div>
            <div className="bg-deny/10 px-3 text-deny-ink">- &nbsp; LOG_LEVEL: info</div>
            <div className="bg-allow/10 px-3 text-allow-ink">+ &nbsp; LOG_LEVEL: debug</div>
            <div className="bg-allow/10 px-3 text-allow-ink">+ &nbsp; SEARCH_BETA: &quot;true&quot;</div>
          </div>
          <div className="mt-4 flex gap-2.5">
            <span className="inline-flex h-9 items-center gap-1.5 rounded-sm bg-ink px-4 text-[13px] font-medium text-ground">
              <Check className="h-3.5 w-3.5" /> Approve
            </span>
            <span className="inline-flex h-9 items-center rounded-sm border border-line-strong px-4 text-[13px] font-medium text-ink">Deny</span>
            <span className="ml-auto hidden self-center font-mono text-[12px] text-muted sm:block">approve-tainted-writes</span>
          </div>
        </div>
      </div>
    </div>
  );
}

function Hero() {
  return (
    <section className="lp-screen relative flex flex-col pb-6 pt-[88px] lg:pb-16 lg:pt-[120px]" data-enter aria-labelledby="hero-h">
      <div className="wrap lp-wrap flex flex-1 flex-col">
      <div className="hero-text flex flex-1 flex-col gap-6 sm:gap-8 lg:grid lg:grid-cols-12 lg:gap-6">
        <div className="flex flex-col lg:col-span-5">
          <h1
            id="hero-h"
            className="lp-in lp-in-1 text-[39px] font-medium leading-[1.02] tracking-[-0.035em] text-ink lg:text-[62px]"
          >
            Security gateway for AI agents on Kubernetes
          </h1>
          <p className="lp-in lp-in-2 mt-4 max-w-[30rem] text-[17px] leading-[1.5] text-ink-2 sm:mt-6 sm:text-[18px] lg:text-[20px]">
            Agents call cluster tools through KubeGuard. It checks each call against policy, dry-runs every change and sends the
            risky ones to an approver first.
          </p>
          <div className="lp-in lp-in-3 mt-6 flex flex-col gap-3 sm:mt-8 sm:flex-row">
            <Link href="/login" className={`${pill} bg-ink text-ground hover:bg-ink-2`}>
              {SIGN_IN} <ArrowRight className="h-4 w-4" aria-hidden />
            </Link>
            <a href="#checks" className={`${pill} border border-line-strong text-ink hover:bg-panel`}>
              See the ten steps
            </a>
          </div>
          <p className="lp-in lp-in-4 mt-4 text-[14px] leading-relaxed text-ink-2 sm:mt-6">
            Stopped or sent to a person: 33 of 33 scripted attacks. About 21 ms added to a read.
          </p>
        </div>
        <div
          className="lp-in lp-in-5 lp-lit relative min-h-[200px] flex-1 overflow-hidden rounded-lg lg:col-span-6 lg:col-start-7"
          role="img"
          aria-label="The KubeGuard console holding a ConfigMap change for approval, with the diff and the Approve button"
        >
          <ApprovalWindow />
          <ResultCard />
        </div>
      </div>
      </div>
    </section>
  );
}

const steps = [
  ["Rate limit", "per agent"],
  ["Agent key", "who is calling"],
  ["Role", "viewer or operator"],
  ["Tool pin", "definition unchanged"],
  ["Read the call", "verb, kind, place"],
  ["Policy", "CEL rules"],
  ["Dry run", "as the agent's account"],
  ["Approval", "for risky changes"],
  ["Audit log", "written first"],
  ["Redaction", "secrets masked"],
] as const;

const lanes = [
  { dot: "bg-allow", title: "Runs on the cluster", text: "Forwarded once, output masked" },
  { dot: "bg-held", title: "Waits for a person", text: "Approve or deny within 10 minutes" },
  { dot: "bg-deny", title: "Refused", text: "The agent gets the rule that stopped it" },
] as const;

function Checks() {
  return (
    <section
      id="checks"
      className="lp-screen bg-inv pb-16 pt-24 text-inv-ink lg:pt-[120px]"
      data-moment="iris-opens"
      data-moment-opts='{"from":"base"}'
      aria-labelledby="checks-h"
    >
      <div className="wrap lp-wrap">
        <h2 id="checks-h" className="max-w-[46rem] text-[30px] font-medium leading-[1.1] tracking-[-0.03em] lg:text-[48px]">
          Ten steps on every tool call. <span className="text-inv-muted">All of them before the cluster sees it.</span>
        </h2>

        <PulseControl>
          <div data-ui className="mt-12 grid gap-6 lg:mt-20 xl:grid-cols-[minmax(0,190px)_48px_minmax(0,1fr)_48px_minmax(0,300px)] xl:gap-0">
            <div className="flex items-center">
              <div className="w-full rounded-lg border border-white/15 p-5">
                <div className="text-[13px] text-inv-muted">An agent</div>
                <div className="mt-1 font-mono text-[15px]">tools/call</div>
                <div className="mt-2 text-[13px] text-inv-muted">over MCP, with its key</div>
              </div>
            </div>
            <div className="hidden items-center xl:flex">
              <div className="lp-line-x w-full" />
            </div>

            <div className="rounded-lg border border-white/15 bg-inv-2 p-6 lg:p-8">
              <div className="flex items-center gap-2.5">
                <Logo className="h-5 w-5 text-inv-ink" />
                <span className="text-[16px] font-medium">KubeGuard gateway</span>
              </div>
              <ol className="mt-8 grid grid-cols-1 gap-x-8 gap-y-3 sm:grid-cols-2 lg:gap-y-7">
                {steps.map(([name, what], i) => (
                  <li key={name} className="flex items-baseline gap-3">
                    <span className="tabular w-5 shrink-0 font-mono text-[13px] text-inv-muted">{String(i + 1).padStart(2, "0")}</span>
                    <span className="text-[16px]">
                      {name} <span className="text-inv-muted">· {what}</span>
                    </span>
                  </li>
                ))}
              </ol>
            </div>

            <div className="hidden flex-col justify-around xl:flex">
              <div className="lp-line-x w-full" />
              <div className="lp-line-x w-full [--lp-pulse:#e3b341]" data-delay="1" />
              <div className="lp-line-x w-full [--lp-pulse:#ff7d9c]" data-delay="2" />
            </div>
            <ul className="grid gap-3 sm:grid-cols-3 xl:flex xl:flex-col xl:justify-around">
              {lanes.map((l) => (
                <li key={l.title} className="rounded-lg border border-white/15 p-5">
                  <div className="flex items-center gap-2.5 text-[15px] font-medium">
                    <span aria-hidden className={`h-2.5 w-2.5 rounded-full ${l.dot}`} />
                    {l.title}
                  </div>
                  <div className="mt-1.5 text-[14px] text-inv-muted">{l.text}</div>
                </li>
              ))}
            </ul>
          </div>
        </PulseControl>
      </div>
    </section>
  );
}

function Fragment({ children }: { children: React.ReactNode }) {
  return (
    <div className="mt-6 flex-1 overflow-hidden rounded-md border border-line bg-panel-2 p-4" data-ui aria-hidden="true">
      {children}
    </div>
  );
}

function ConsoleSection() {
  return (
    <section id="console" className="lp-screen bg-panel pb-16 pt-24 lg:pt-[120px]" aria-labelledby="console-h">
      <div className="wrap lp-wrap">
        <h2 id="console-h" className="max-w-[46rem] text-[30px] font-medium leading-[1.1] tracking-[-0.03em] text-ink lg:text-[48px]">
          KubeGuard console for approvers
        </h2>
        <p className="mt-4 max-w-[36rem] text-[17px] leading-relaxed text-ink-2">
          Sign in with an approver key. Agent keys are refused, so an agent can&apos;t approve its own call.
        </p>
        <div className="mt-10 grid min-w-0 gap-6 lg:mt-12 lg:min-h-[440px] lg:grid-cols-3">
          <Link href="/login" className="lp-card-link flex min-w-0 flex-col rounded-lg border border-line bg-ground p-6">
            <h3 className="text-[20px] font-medium tracking-[-0.015em] text-ink">Live activity feed</h3>
            <p className="mt-2 text-[15px] leading-relaxed text-muted">A live feed from the audit log, with the trace of every call.</p>
            <Fragment>
              {[
                ["14:02:11", "Allowed", "bg-allow/15 text-allow-ink", "pods_list"],
                ["14:02:09", "Held", "bg-held/25 text-held-ink", "resources_create"],
                ["14:02:04", "Allowed", "bg-allow/15 text-allow-ink", "pods_log"],
                ["14:01:58", "Denied", "bg-deny/12 text-deny-ink", "secrets_get"],
                ["14:01:51", "Allowed", "bg-allow/15 text-allow-ink", "events_list"],
                ["14:01:47", "Denied", "bg-deny/12 text-deny-ink", "pods_run"],
              ].map(([t, label, tone, tool]) => (
                <div key={t} className="flex items-center gap-3 border-b border-line py-2 text-[13px] last:border-0">
                  <span className="font-mono text-muted">{t}</span>
                  <span className={`w-16 rounded-sm px-1.5 py-0.5 text-center text-[12px] font-medium ${tone}`}>{label}</span>
                  <span className="truncate font-mono text-ink">{tool}</span>
                </div>
              ))}
            </Fragment>
          </Link>
          <Link href="/login" className="lp-card-link flex min-w-0 flex-col rounded-lg border border-line bg-ground p-6">
            <h3 className="text-[20px] font-medium tracking-[-0.015em] text-ink">Tool pins and quarantine</h3>
            <p className="mt-2 text-[15px] leading-relaxed text-muted">A tool whose definition differs from the reviewed one is quarantined.</p>
            <Fragment>
              {["pods_list", "pods_log", "resources_get"].map((t) => (
                <div key={t} className="flex items-center gap-2 border-b border-line py-2 text-[13px]">
                  <Fingerprint className="h-4 w-4 text-muted" />
                  <span className="font-mono text-ink">{t}</span>
                  <span className="ml-auto rounded-sm bg-allow/15 px-1.5 py-0.5 text-[12px] font-medium text-allow-ink">Matches</span>
                </div>
              ))}
              <div className="flex items-center gap-2 pt-3 text-[13px]">
                <Fingerprint className="h-4 w-4 text-deny-ink" />
                <span className="font-mono text-ink">pods_exec</span>
                <span className="ml-auto rounded-sm bg-deny/12 px-1.5 py-0.5 text-[12px] font-medium text-deny-ink">Quarantined</span>
              </div>
              <div className="mt-3 font-mono text-[12px] leading-5">
                <div className="text-muted">reviewed 9c41e0…</div>
                <div className="text-deny-ink">now&nbsp;&nbsp;&nbsp;&nbsp; 27b8f3…</div>
              </div>
              <div className="mt-3 inline-flex h-8 items-center rounded-sm border border-line-strong px-3 text-[12px] font-medium text-ink">Trust the new definition</div>
            </Fragment>
          </Link>
          <Link href="/login" className="lp-card-link flex min-w-0 flex-col rounded-lg border border-line bg-ground p-6">
            <h3 className="text-[20px] font-medium tracking-[-0.015em] text-ink">Audit log chain check</h3>
            <p className="mt-2 text-[15px] leading-relaxed text-muted">One click re-checks every hash in the chain.</p>
            <Fragment>
              <div className="flex items-center gap-2.5 text-[14px] font-medium text-ink">
                <CircleCheck className="h-5 w-5 text-allow" strokeWidth={1.75} />
                Chain intact
              </div>
              <div className="mt-1 text-[13px] text-muted">928 entries verified</div>
              <ol className="mt-4 space-y-2 font-mono text-[12px]">
                {[
                  ["926", "a41f0d…", "e1a07c…"],
                  ["927", "e1a07c…", "5d22b9…"],
                  ["928", "5d22b9…", "c08e7a…"],
                ].map(([n, prev, hash]) => (
                  <li key={n} className="flex items-center gap-2">
                    <span className="w-8 text-faint">{n}</span>
                    <span className="truncate rounded-sm border border-line px-2 py-1 text-muted">{prev}</span>
                    <ArrowRight className="h-3 w-3 shrink-0 text-faint" />
                    <span className="truncate rounded-sm border border-line-strong px-2 py-1 text-ink">{hash}</span>
                  </li>
                ))}
              </ol>
            </Fragment>
          </Link>
        </div>
      </div>
    </section>
  );
}

function Closing() {
  const col = "text-[15px] text-ink-2";
  return (
    <footer className="closing lp lp-screen flex flex-col bg-ground pb-8 pt-24 lg:pb-[72px] lg:pt-[120px]" aria-labelledby="close-h">
      <div className="wrap lp-wrap flex flex-1 flex-col">
        <div>
          <h2 id="close-h" className="max-w-[52rem] text-[38px] font-medium leading-[1.04] tracking-[-0.04em] text-ink lg:text-[64px]">
            A held call waits 10 minutes for a person.
          </h2>
          <Link href="/login" className={`${pill} mt-10 bg-ink text-ground hover:bg-ink-2`}>
            {SIGN_IN} <ArrowRight className="h-4 w-4" aria-hidden />
          </Link>
        </div>
        <div className="mt-auto pt-10">
          <div className="grid gap-8 border-t border-line pt-8 sm:grid-cols-12 sm:gap-6">
            <div className="flex items-center gap-2.5 self-start sm:col-span-4">
              <Logo className="h-6 w-6 text-ink" />
              <span className="text-[16px] font-semibold text-ink">KubeGuard</span>
            </div>
            <div className="sm:col-span-3 sm:col-start-7">
              <div className="text-[13px] font-medium text-muted">This page</div>
              <ul className="mt-3 space-y-2">
                <li>
                  <a className={`draw ${col}`} href="#checks">
                    How it works
                  </a>
                </li>
                <li>
                  <a className={`draw ${col}`} href="#console">
                    Console
                  </a>
                </li>
              </ul>
            </div>
            <div className="sm:col-span-3 sm:col-start-10">
              <div className="text-[13px] font-medium text-muted">Project</div>
              <ul className="mt-3 space-y-2">
                {[
                  ["Source code", REPO],
                  ["Test results", `${REPO}/blob/main/docs/results.md`],
                  ["Design decisions", `${REPO}/blob/main/docs/decisions.md`],
                ].map(([label, href]) => (
                  <li key={label}>
                    <a className={`draw inline-flex items-center gap-1 ${col}`} href={href} target="_blank" rel="noreferrer">
                      {label} <ExternalLink className="h-3 w-3" aria-hidden />
                    </a>
                  </li>
                ))}
              </ul>
            </div>
          </div>
          <p className="mt-8 text-[13px] text-muted">KubeGuard, 2026. Kubernetes is a trademark of The Linux Foundation.</p>
        </div>
      </div>
    </footer>
  );
}

export default function Landing() {
  return (
    <>
      <Nav />
      <main className="lp">
        <Hero />
        <Checks />
        <ConsoleSection />
      </main>
      <Closing />
      {/* The dealt moment (taste-skill kit, public/assets/moments): mounts every [data-moment]. */}
      <MomentLoader />
    </>
  );
}
