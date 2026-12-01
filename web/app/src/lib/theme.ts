import type { Theme } from "./api";

/** Every theme field as a string, "" for kipitid's own. */
export type FormTheme = { [K in keyof Theme]-?: string };

export const themeKeys = ["accent", "accentDark", "tint", "radius", "font", "density"] as const;
const colourKeys: readonly string[] = ["accent", "accentDark", "tint"];
export const defaults: Partial<FormTheme> = { radius: "medium", font: "geist", density: "comfortable" };
const hex = /^#[0-9a-f]{6}$/;

export const formTheme = (t: Theme): FormTheme => Object.fromEntries(themeKeys.map((k) => [k, t[k] ?? ""])) as FormTheme;

/** The theme as saved: defaults and unfinished colours dropped. */
export const themeOf = (f: FormTheme): Theme =>
  Object.fromEntries(
    themeKeys.map((k) => {
      const v = f[k];
      return [k, !v || v === defaults[k] || (colourKeys.includes(k) && !hex.test(v)) ? undefined : v];
    }),
  ) as Theme;

export const sameTheme = (a: Theme, b: Theme) => themeKeys.every((k) => (a[k] ?? "") === (b[k] ?? ""));

export const coloursOK = (f: FormTheme) => colourKeys.every((k) => f[k as keyof FormTheme] === "" || hex.test(f[k as keyof FormTheme]));

/** Complete looks to start from. Each accent passes the server's contrast check in its theme. */
export const presets: { id: string; theme: Theme }[] = [
  { id: "kipitid", theme: {} },
  { id: "nord", theme: { accent: "#4c6a92", accentDark: "#88c0d0", tint: "#4c566a" } },
  { id: "solarized", theme: { accent: "#2075b5", accentDark: "#2aa198", tint: "#b58900", radius: "small" } },
  { id: "forest", theme: { accent: "#15803d", accentDark: "#4ade80", tint: "#166534", radius: "large" } },
  { id: "midnight", theme: { accent: "#4f46e5", accentDark: "#818cf8", tint: "#312e81", radius: "large" } },
  { id: "rose", theme: { accent: "#e11d48", accentDark: "#fb7185", tint: "#be123c", radius: "full", font: "system" } },
  { id: "paper", theme: { accent: "#9a3412", accentDark: "#fdba74", tint: "#a16207", radius: "small", font: "serif" } },
  { id: "terminal", theme: { accent: "#15803d", accentDark: "#4ade80", radius: "none", font: "mono", density: "compact" } },
];
