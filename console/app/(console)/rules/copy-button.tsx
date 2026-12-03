"use client";

import { useState } from "react";
import { Check, Copy } from "lucide-react";

export function CopyButton({ text }: { text: string }) {
  const [done, setDone] = useState(false);
  return (
    <button
      type="button"
      onClick={async () => {
        await navigator.clipboard.writeText(text);
        setDone(true);
        setTimeout(() => setDone(false), 1600);
      }}
      className="press inline-flex h-8 items-center gap-1.5 rounded-sm border border-line-strong bg-panel-2 px-3 text-[13px] font-medium text-ink hover:bg-sunk"
    >
      {done ? <Check className="h-3.5 w-3.5 text-allow-ink" aria-hidden /> : <Copy className="h-3.5 w-3.5" aria-hidden />}
      {done ? "Copied" : "Copy YAML"}
    </button>
  );
}
