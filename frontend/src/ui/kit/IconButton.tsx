import type { ButtonHTMLAttributes } from "react";

export interface IconButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  active?: boolean;
}

/** Square icon-only button (undo/redo, tool picks, layer visibility toggles). */
export function IconButton({ active = false, className = "", disabled, ...props }: IconButtonProps) {
  return (
    <button
      type="button"
      disabled={disabled}
      aria-label={props.title}
      className={`inline-flex size-[23px] shrink-0 cursor-pointer items-center justify-center border disabled:cursor-not-allowed disabled:opacity-45 ${
        active
          ? "border-app-accent bg-app-accent-soft text-app-accent"
          : "border-app-line bg-transparent text-app-dim hover:bg-app-hover"
      } ${className}`}
      {...props}
    />
  );
}
