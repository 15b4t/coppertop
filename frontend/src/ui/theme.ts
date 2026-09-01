import { useEffect, useState } from "react";

export type Theme = "light" | "dark";

const STORAGE_KEY = "coppertop.theme";

function readStoredTheme(): Theme | null {
  try {
    const v = localStorage.getItem(STORAGE_KEY);
    return v === "light" || v === "dark" ? v : null;
  } catch {
    return null;
  }
}

/**
 * Chrome theme (the light/dark panel skin) is independent of the PixiJS
 * canvas, which stays a fixed dark navy in both themes (engine/theme.ts) --
 * this only flips document.documentElement's [data-theme] attribute, which
 * the --app-* CSS variables in index.css key off of. Defaults to light
 * (the mockup's primary look) and persists the user's choice.
 */
export function useTheme(): [Theme, (t: Theme) => void] {
  const [theme, setTheme] = useState<Theme>(() => readStoredTheme() ?? "light");

  useEffect(() => {
    document.documentElement.dataset.theme = theme;
    try {
      localStorage.setItem(STORAGE_KEY, theme);
    } catch {
      // best-effort persistence only
    }
  }, [theme]);

  return [theme, setTheme];
}
