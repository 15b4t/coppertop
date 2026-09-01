import type { HTMLAttributes } from "react";

/**
 * The Home/Import screens' featured-card frame: a hairline border plus a
 * small crosshair mark at each corner (`.blueprint`/`.corner` in
 * index.css). Not used anywhere in the editor chrome -- see
 * tmp/design/ui_overhaul_plan.md §1.
 */
export function Blueprint({ className = "", children, ...props }: HTMLAttributes<HTMLDivElement>) {
  return (
    <div className={`blueprint ${className}`} {...props}>
      <i className="corner tl" />
      <i className="corner tr" />
      <i className="corner bl" />
      <i className="corner br" />
      {children}
    </div>
  );
}
