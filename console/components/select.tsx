"use client";

import { useEffect, useId, useRef, useState } from "react";
import { AnimatePresence, motion } from "motion/react";
import { Check, ChevronDown } from "lucide-react";

// A themed listbox in place of the native <select>: a trigger, a popover that opens from it, a
// highlight that slides between options, and the keyboard of a native select (arrows, Home/End,
// Enter/Space, Escape, Tab, typing a letter). A hidden input carries the value, so it works inside
// a plain GET form.

export type Option = { value: string; label: string };

export function Select({ name, label, options, defaultValue = "", className = "" }: {
  name: string;
  label: string;
  options: Option[];
  defaultValue?: string;
  className?: string;
}) {
  const id = useId();
  const [value, setValue] = useState(defaultValue);
  const [open, setOpen] = useState(false);
  const [active, setActive] = useState(0);
  const root = useRef<HTMLDivElement>(null);
  const list = useRef<HTMLUListElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const current = options.find((o) => o.value === value) ?? options[0];

  const show = () => {
    setActive(Math.max(0, options.findIndex((o) => o.value === value)));
    setOpen(true);
  };
  const choose = (i: number) => {
    setValue(options[i].value);
    setOpen(false);
    trigger.current?.focus();
  };

  // focus the list when it opens; close on a click outside
  useEffect(() => {
    if (!open) return;
    list.current?.focus();
    const away = (e: PointerEvent) => {
      if (!root.current?.contains(e.target as Node)) setOpen(false);
    };
    document.addEventListener("pointerdown", away);
    return () => document.removeEventListener("pointerdown", away);
  }, [open]);

  // keep the active option in view
  useEffect(() => {
    if (open) list.current?.querySelector<HTMLElement>(`[data-index="${active}"]`)?.scrollIntoView({ block: "nearest" });
  }, [active, open]);

  const onListKey = (e: React.KeyboardEvent) => {
    const last = options.length - 1;
    const keys: Record<string, () => void> = {
      ArrowDown: () => setActive((a) => Math.min(last, a + 1)),
      ArrowUp: () => setActive((a) => Math.max(0, a - 1)),
      Home: () => setActive(0),
      End: () => setActive(last),
      Enter: () => choose(active),
      " ": () => choose(active),
      Escape: () => {
        setOpen(false);
        trigger.current?.focus();
      },
      Tab: () => setOpen(false),
    };
    if (keys[e.key]) {
      if (e.key !== "Tab") e.preventDefault();
      keys[e.key]();
      return;
    }
    if (e.key.length === 1) {
      // type-ahead: the next option starting with that letter
      const k = e.key.toLowerCase();
      const n = options.length;
      for (let step = 1; step <= n; step++) {
        const i = (active + step) % n;
        if (options[i].label.toLowerCase().startsWith(k)) {
          setActive(i);
          break;
        }
      }
    }
  };

  return (
    <div ref={root} className={`relative ${className}`}>
      <input type="hidden" name={name} value={value} />
      <button
        ref={trigger}
        type="button"
        aria-haspopup="listbox"
        aria-expanded={open}
        aria-controls={`${id}-list`}
        aria-label={`${label}: ${current.label}`}
        onClick={() => (open ? setOpen(false) : show())}
        onKeyDown={(e) => {
          if (["ArrowDown", "ArrowUp", "Enter", " "].includes(e.key)) {
            e.preventDefault();
            show();
          }
        }}
        className={`flex h-10 w-full items-center justify-between gap-3 rounded-sm border bg-panel-2 pl-3 pr-2.5 text-left text-[14px] text-ink transition-colors duration-150 ${
          open ? "border-accent" : "border-line-strong hover:border-ink/40"
        }`}
      >
        <span className="truncate">{current.label}</span>
        <motion.span animate={{ rotate: open ? 180 : 0 }} transition={{ type: "spring", stiffness: 400, damping: 28 }} className="flex text-muted">
          <ChevronDown className="h-4 w-4" aria-hidden />
        </motion.span>
      </button>

      <AnimatePresence>
        {open && (
          <motion.ul
            ref={list}
            id={`${id}-list`}
            role="listbox"
            tabIndex={-1}
            aria-label={label}
            aria-activedescendant={`${id}-${active}`}
            onKeyDown={onListKey}
            initial={{ opacity: 0, y: -6, scale: 0.97 }}
            animate={{ opacity: 1, y: 0, scale: 1 }}
            exit={{ opacity: 0, y: -4, scale: 0.98, transition: { duration: 0.12 } }}
            transition={{ type: "spring", stiffness: 520, damping: 34 }}
            className="absolute left-0 top-[calc(100%+6px)] z-30 max-h-80 min-w-full origin-top overflow-y-auto rounded-md border border-line-strong bg-panel-2 p-1 shadow-[0_18px_40px_-16px_rgb(0_0_0/0.4)] outline-none focus-visible:outline-none"
          >
            {options.map((o, i) => {
              const selected = o.value === value;
              return (
                <li
                  key={o.value || "any"}
                  id={`${id}-${i}`}
                  data-index={i}
                  role="option"
                  aria-selected={selected}
                  onPointerEnter={() => setActive(i)}
                  onClick={() => choose(i)}
                  className={`relative flex h-9 cursor-pointer items-center justify-between gap-6 whitespace-nowrap rounded-sm px-2.5 text-[14px] ${
                    selected ? "font-medium text-ink" : "text-ink-2"
                  }`}
                >
                  {i === active && (
                    <motion.span
                      layoutId={`${id}-active`}
                      className="absolute inset-0 rounded-sm bg-sunk"
                      transition={{ type: "spring", stiffness: 600, damping: 40 }}
                    />
                  )}
                  <span className="relative">{o.label}</span>
                  {selected && <Check className="relative h-4 w-4 text-accent" aria-hidden />}
                </li>
              );
            })}
          </motion.ul>
        )}
      </AnimatePresence>
    </div>
  );
}
