import type { HTMLAttributes } from "react";

export type TagTone = "neutral" | "err" | "warn" | "ok" | "ai";

export interface TagProps extends HTMLAttributes<HTMLSpanElement> {
  tone?: TagTone;
}

const TONE_CLASSES: Record<TagTone, string> = {
  neutral: "text-app-dim bg-app-sunk border-app-line",
  err: "text-err bg-err-soft border-app-line",
  warn: "text-warn bg-warn-soft border-app-line",
  ok: "text-ok bg-transparent border-app-line",
  ai: "text-ai bg-ai-soft border-app-line",
};

/** Small status chip -- DRC counts, per-net connectivity state, import warnings. */
export function Tag({ tone = "neutral", className = "", ...props }: TagProps) {
  return (
    <span
      className={`inline-flex items-center border px-1.5 py-0.5 font-mono text-[10px] tracking-wide uppercase ${TONE_CLASSES[tone]} ${className}`}
      {...props}
    />
  );
}
