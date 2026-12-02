// The theme someone picked with the toggle: "light" or "dark" in a cookie; none means "follow the
// system". Read on the server (app/layout.tsx) and written by components/theme-toggle.tsx.
export const THEME_COOKIE = "kg_theme";
export type Theme = "light" | "dark";

export function parseTheme(v: string | undefined): Theme | null {
  return v === "light" || v === "dark" ? v : null;
}
