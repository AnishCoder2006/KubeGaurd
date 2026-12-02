"use client";

// Motion for the console, built on Animate UI (https://animate-ui.com) primitives and Motion.
// Durations stay short and springs damped: motion here explains a change (what arrived, what
// moved, what left), it never decorates. Everything honours prefers-reduced-motion: Animate UI's
// provider and Motion's config both follow the user's setting, and reduced motion turns slides
// into plain fades.

import Link from "next/link";
import { AnimatePresence, MotionConfig, motion } from "motion/react";
import { AnimateUIProvider } from "@animate-ui/react/provider";
import { Fade } from "@animate-ui/react/primitives/effects/fade";
import { Slide } from "@animate-ui/react/primitives/effects/slide";
import { Highlight, HighlightItem } from "@animate-ui/react/primitives/effects/highlight";
import { SlidingNumber } from "@animate-ui/react/primitives/texts/sliding-number";

export const ease = [0.2, 0.8, 0.2, 1] as const; // the console's --ease-ui
export const snappy = { type: "spring", stiffness: 420, damping: 36, mass: 0.8 } as const;

// nonce: Motion adds a <style> element for popLayout exits; the CSP needs the request's nonce on it.
export function MotionRoot({ children, nonce }: { children: React.ReactNode; nonce?: string }) {
  return (
    <AnimateUIProvider reducedMotion="user">
      <MotionConfig reducedMotion="user" nonce={nonce}>
        {children}
      </MotionConfig>
    </AnimateUIProvider>
  );
}

// Content that arrives: rises a few pixels while fading in.
export function Rise({ children, delay = 0, offset = 10, className }: { children: React.ReactNode; delay?: number; offset?: number; className?: string }) {
  return (
    <Fade delay={delay} transition={{ duration: 0.28, ease }} className={`h-full ${className ?? ""}`}>
      <Slide delay={delay} offset={offset} transition={{ type: "spring", stiffness: 260, damping: 30 }} className="h-full">
        {children}
      </Slide>
    </Fade>
  );
}

// A list whose items arrive one after another, and leave (shrinking out) when they disappear
// from the server's answer, e.g. an approval someone just decided.
export function StaggerList({ items, className, step = 45 }: { items: { id: string; node: React.ReactNode }[]; className?: string; step?: number }) {
  return (
    <div className={className}>
      <AnimatePresence mode="popLayout" initial>
        {items.map(({ id, node }, i) => (
          <motion.div
            key={id}
            layout
            initial={{ opacity: 0, y: 12 }}
            animate={{ opacity: 1, y: 0, transition: { ...snappy, delay: Math.min(i, 8) * (step / 1000) } }}
            exit={{ opacity: 0, scale: 0.96, transition: { duration: 0.18, ease } }}
            className="flex flex-col"
          >
            {node}
          </motion.div>
        ))}
      </AnimatePresence>
    </div>
  );
}

// A number whose digits roll to the new value when it changes (live counts). Screen readers get
// the plain number.
export function Num({ value, className }: { value: number; className?: string }) {
  return (
    <span className={className}>
      <span className="sr-only">{value.toLocaleString("en")}</span>
      <SlidingNumber aria-hidden number={value} thousandSeparator="," transition={{ stiffness: 260, damping: 28, mass: 0.6 }} />
    </span>
  );
}

// A segmented control whose dark selection slides to the chosen option. Options are links
// (state in the URL) or buttons (state in the page).
type Option<T extends string> = { value: T; label: React.ReactNode; href?: string };

export function Segmented<T extends string>({ value, options, label, onChange }: {
  value: T;
  options: Option<T>[];
  label: string;
  onChange?: (v: T) => void;
}) {
  const item = `relative flex h-full items-center rounded-[3px] px-3 text-[13px] font-medium transition-colors duration-150`;
  return (
    <div className="flex h-8 rounded-sm border border-line bg-panel p-0.5" role="group" aria-label={label}>
      <Highlight controlledItems value={value} className="inset-0 rounded-[3px] bg-ink" transition={snappy}>
        {options.map((o) => {
          const active = o.value === value;
          const cls = `${item} ${active ? "text-ground" : "text-muted hover:text-ink"}`;
          return (
            <HighlightItem key={o.value} value={o.value} className="h-full">
              {o.href ? (
                <Link href={o.href} aria-current={active ? "page" : undefined} className={cls}>
                  {o.label}
                </Link>
              ) : (
                <button type="button" aria-pressed={active} onClick={() => onChange?.(o.value)} className={cls}>
                  {o.label}
                </button>
              )}
            </HighlightItem>
          );
        })}
      </Highlight>
    </div>
  );
}

// A horizontal bar that grows to its value (and eases to a new one on a live refresh).
export function GrowBar({ value, tone = "fill-ink", label }: { value: number; tone?: string; label?: string }) {
  const v = Math.max(0, Math.min(100, value));
  return (
    <svg viewBox="0 0 100 6" preserveAspectRatio="none" className="block h-1.5 w-full" role={label ? "img" : undefined} aria-label={label} aria-hidden={label ? undefined : true}>
      <rect width="100" height="6" rx="3" className="fill-ink/[0.07]" />
      {v > 0 && (
        <motion.rect
          height="6"
          rx="3"
          className={tone}
          initial={{ width: 0 }}
          animate={{ width: Math.max(v, 1.5) }}
          transition={{ duration: 0.7, ease, delay: 0.1 }}
        />
      )}
    </svg>
  );
}
