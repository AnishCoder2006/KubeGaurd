import Link from "next/link";
import type { Tone } from "@/lib/format";
import { outcomeLabel } from "@/lib/format";
import type { AuditEntry } from "@/lib/types";

// One system: one panel, one pill, one primary and one secondary button, one table look.

const pillTone: Record<Tone, string> = {
  allow: "bg-allow/10 text-allow-ink",
  run: "bg-run/10 text-run-ink",
  held: "bg-held/15 text-held-ink",
  deny: "bg-deny/10 text-deny-ink",
  taint: "bg-taint/10 text-taint-ink",
  fail: "bg-fail/15 text-fail-ink",
  neutral: "bg-ink/[0.06] text-muted",
  accent: "bg-accent-soft text-run-ink",
};
export const dotTone: Record<Tone, string> = {
  allow: "bg-allow",
  run: "bg-run",
  held: "bg-held",
  deny: "bg-deny",
  taint: "bg-taint",
  fail: "bg-fail",
  neutral: "bg-faint",
  accent: "bg-accent",
};
export const inkTone: Record<Tone, string> = {
  allow: "text-allow-ink",
  run: "text-run-ink",
  held: "text-held-ink",
  deny: "text-deny-ink",
  taint: "text-taint-ink",
  fail: "text-fail-ink",
  neutral: "text-ink",
  accent: "text-run-ink",
};

export function Pill({ tone = "neutral", children, title, dot = true }: {
  tone?: Tone;
  children: React.ReactNode;
  title?: string;
  dot?: boolean;
}) {
  return (
    <span
      title={title}
      className={`inline-flex items-center gap-1.5 whitespace-nowrap rounded-sm px-2 py-0.5 text-[13px] font-medium ${pillTone[tone]}`}
    >
      {dot && <span aria-hidden className={`h-1.5 w-1.5 rounded-full ${dotTone[tone]}`} />}
      {children}
    </span>
  );
}

export function OutcomePill({ entry }: { entry: Pick<AuditEntry, "outcome" | "decision"> }) {
  const { label, tone } = outcomeLabel(entry);
  return (
    <Pill tone={tone} title={`decision ${entry.decision}, outcome ${entry.outcome}`}>
      {label}
    </Pill>
  );
}

export function Flag({ children }: { children: React.ReactNode }) {
  return (
    <span className="inline-flex items-center rounded-sm border border-line-strong px-1.5 font-mono text-[12px] leading-5 text-ink-2">
      {children}
    </span>
  );
}

export function Panel({ title, description, action, children, className = "", flush = false }: {
  title?: React.ReactNode;
  description?: React.ReactNode;
  action?: React.ReactNode;
  children: React.ReactNode;
  className?: string;
  flush?: boolean; // no inner padding (tables)
}) {
  return (
    <section className={`rounded-lg border border-line bg-panel ${className}`}>
      {(title || action) && (
        <header className="flex items-start justify-between gap-4 border-b border-line px-5 py-4">
          <div>
            {title && <h2 className="text-[15px] font-semibold text-ink">{title}</h2>}
            {description && <p className="mt-0.5 text-[13px] text-muted">{description}</p>}
          </div>
          {action}
        </header>
      )}
      <div className={flush ? "" : "p-5"}>{children}</div>
    </section>
  );
}

export function PageHeader({ eyebrow, title, description, action }: {
  eyebrow?: string;
  title: React.ReactNode;
  description?: React.ReactNode;
  action?: React.ReactNode;
}) {
  return (
    <div className="mb-8 flex flex-wrap items-end justify-between gap-6">
      <div className="min-w-0">
        {eyebrow && <p className="mb-2 text-[13px] font-medium text-muted">{eyebrow}</p>}
        <h1 className="text-[30px] font-medium leading-tight tracking-[-0.035em] text-ink">{title}</h1>
        {description && <p className="mt-2 max-w-[62ch] text-[15px] leading-relaxed text-muted">{description}</p>}
      </div>
      {action && <div className="flex flex-wrap items-center gap-3">{action}</div>}
    </div>
  );
}

export function Button({ variant = "secondary", className = "", ...props }: React.ButtonHTMLAttributes<HTMLButtonElement> & {
  variant?: "primary" | "secondary" | "danger";
}) {
  const look = {
    primary: "bg-ink text-ground shadow-[inset_0_1px_0_rgb(255_255_255/0.12)] hover:bg-ink-2",
    secondary: "border border-line-strong bg-panel-2 text-ink hover:bg-sunk",
    danger: "border border-deny/40 bg-panel-2 text-deny-ink hover:bg-deny/10",
  }[variant];
  return (
    <button
      {...props}
      className={`press inline-flex h-10 items-center justify-center gap-2 rounded-sm px-4 text-[14px] font-medium disabled:cursor-not-allowed disabled:opacity-55 ${look} ${className}`}
    />
  );
}

export function LinkButton({ href, children, variant = "secondary" }: {
  href: string;
  children: React.ReactNode;
  variant?: "primary" | "secondary";
}) {
  const look =
    variant === "primary" ? "bg-ink text-ground shadow-[inset_0_1px_0_rgb(255_255_255/0.12)] hover:bg-ink-2" : "border border-line-strong bg-panel-2 text-ink hover:bg-sunk";
  return (
    <Link href={href} className={`press inline-flex h-10 items-center gap-2 rounded-sm px-4 text-[14px] font-medium ${look}`}>
      {children}
    </Link>
  );
}

export function Empty({ title, children }: { title: string; children?: React.ReactNode }) {
  return (
    <div className="px-6 py-12 text-center">
      <p className="text-[15px] font-medium text-ink">{title}</p>
      {children && <p className="mx-auto mt-1 max-w-[52ch] text-[14px] text-muted">{children}</p>}
    </div>
  );
}

export function Notice({ tone = "deny", children, action }: { tone?: Tone; children: React.ReactNode; action?: React.ReactNode }) {
  return (
    <div role="alert" className={`mb-6 flex items-center justify-between gap-4 rounded-md border px-4 py-3 text-[14px] ${pillTone[tone]} border-current/20`}>
      <div className="flex items-center gap-3">
        <span aria-hidden className={`h-2 w-2 shrink-0 rounded-full ${dotTone[tone]}`} />
        <span>{children}</span>
      </div>
      {action}
    </div>
  );
}

// A table header cell and the shared table look.
export function Th({ children, className = "" }: { children?: React.ReactNode; className?: string }) {
  return <th className={`h-10 px-4 text-left text-[13px] font-medium text-muted first:pl-5 last:pr-5 ${className}`}>{children}</th>;
}

// A unified diff with line markers, added and removed lines tinted.
export function Diff({ text }: { text: string }) {
  if (!text.trim()) return <Empty title="Nothing to compare" />;
  const lines = text.replace(/\n$/, "").split("\n");
  return (
    <div className="max-h-[36rem] overflow-auto rounded-md border border-line bg-panel-2 font-mono text-[12.5px] leading-[1.7]">
      <table className="w-full border-collapse">
        <tbody>
          {lines.map((line, i) => {
            const add = line.startsWith("+") && !line.startsWith("+++");
            const del = line.startsWith("-") && !line.startsWith("---");
            const hunk = line.startsWith("@@");
            const head = line.startsWith("+++") || line.startsWith("---");
            return (
              <tr key={i} className={add ? "bg-allow/10" : del ? "bg-deny/10" : hunk ? "bg-accent-soft" : ""}>
                <td className="w-10 select-none border-r border-line px-2 text-right text-faint">{i + 1}</td>
                <td
                  className={`whitespace-pre-wrap break-all px-3 ${
                    add ? "text-allow-ink" : del ? "text-deny-ink" : hunk ? "text-run-ink" : head ? "text-muted" : "text-ink-2"
                  }`}
                >
                  {line || " "}
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}

export function KeyValue({ items }: { items: [string, React.ReactNode][] }) {
  return (
    <dl className="divide-y divide-line">
      {items.map(([k, v]) => (
        <div key={k} className="grid grid-cols-[7.5rem_1fr] gap-4 py-2.5 text-[14px]">
          <dt className="text-muted">{k}</dt>
          <dd className="min-w-0 break-words text-ink">{v}</dd>
        </div>
      ))}
    </dl>
  );
}

// A thin proportion bar that grows to its value (components/motion.tsx).
export { GrowBar as Bar } from "./motion";
