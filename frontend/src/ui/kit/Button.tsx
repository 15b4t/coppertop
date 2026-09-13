import type { ButtonHTMLAttributes } from "react";

export type ButtonVariant = "ghost" | "solid" | "danger" | "dangerSolid" | "warningSolid";
export type ButtonSize = "sm" | "md" | "lg";

export interface ButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: ButtonVariant;
  size?: ButtonSize;
}

const VARIANT_CLASSES: Record<ButtonVariant, string> = {
  ghost: "border border-app-line bg-transparent text-app-text hover:bg-app-hover",
  solid: "border border-app-accent bg-app-accent text-app-panel hover:opacity-90 font-heading font-semibold tracking-wide",
  danger: "border border-app-line bg-transparent text-err hover:bg-err-soft",
  // Filled, not the transparent-text `danger` above -- for a confirm-modal's
  // actual destructive action (QA-5), where the ask was a real red button,
  // not the row-level text-link treatment `danger` already covers.
  dangerSolid: "border border-err bg-err text-app-panel hover:opacity-90 font-heading font-semibold tracking-wide",
  // Same idea for a "proceed, but this is worth a second look" action
  // (QA-6's "Import anyway") -- filled yellow, not destructive-red.
  warningSolid: "border border-warn bg-warn text-app-panel hover:opacity-90 font-heading font-semibold tracking-wide",
};

const SIZE_CLASSES: Record<ButtonSize, string> = {
  sm: "h-[23px] px-2 text-[12px]",
  md: "h-[26px] px-2.5 text-[12.5px]",
  lg: "h-[31px] px-3.5 text-[13.5px]",
};

/**
 * The coppertop visual system's button (tmp/design/ui_overhaul_plan.md):
 * square-cornered always -- never add rounded-*. `solid` is the one
 * filled/accent variant, reserved for the single primary action in a given
 * region (Run DRC, Apply, New project); everything else is `ghost`.
 */
export function Button({ variant = "ghost", size = "md", className = "", disabled, ...props }: ButtonProps) {
  return (
    <button
      type="button"
      disabled={disabled}
      className={`inline-flex cursor-pointer items-center justify-center gap-1.5 whitespace-nowrap disabled:cursor-not-allowed disabled:opacity-45 ${VARIANT_CLASSES[variant]} ${SIZE_CLASSES[size]} ${className}`}
      {...props}
    />
  );
}
