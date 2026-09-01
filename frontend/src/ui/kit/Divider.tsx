export interface DividerProps {
  orientation?: "vertical" | "horizontal";
  className?: string;
}

/** The 1px hairline used to separate toolbar/panel groups. */
export function Divider({ orientation = "vertical", className = "" }: DividerProps) {
  return (
    <div
      className={`shrink-0 bg-app-line ${orientation === "vertical" ? "h-4 w-px" : "h-px w-full"} ${className}`}
    />
  );
}
