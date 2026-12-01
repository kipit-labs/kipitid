import { createContext } from "react";

import i18n from "@/i18n";

import type { Branding, Density, Font, Radius, Theme } from "./api";

/** kipitid's own name, for an instance never named. */
export const defaultName = "kipitid";

const colour = /^#[0-9a-f]{6}$/;

export const radii: Record<Radius, string> = { none: "0rem", small: "0.375rem", medium: "0.625rem", large: "0.875rem", full: "1.25rem" };

export const fonts: Record<Font, string> = {
  geist: "'Geist Variable', sans-serif",
  system: "ui-sans-serif, system-ui, -apple-system, 'Segoe UI', Roboto, sans-serif",
  serif: "ui-serif, Georgia, Cambria, 'Times New Roman', serif",
  mono: "'Geist Mono Variable', ui-monospace, monospace",
};

/** Tailwind's spacing unit: every padding, gap and size scales with it. */
const spacing: Record<Density, string> = { comfortable: "0.25rem", compact: "0.22rem" };

/** How much of the tint goes into each surface, over kipitidy's own value, in each theme. */
const tinted: [string, number, string, number, string][] = [
  ["--background", 3, "white", 7, "oklch(0.145 0 0)"],
  ["--card", 1, "white", 8, "oklch(0.205 0 0)"],
  ["--popover", 1, "white", 8, "oklch(0.205 0 0)"],
  ["--sidebar", 6, "white", 8, "oklch(0.205 0 0)"],
  ["--muted", 8, "oklch(0.97 0 0)", 10, "oklch(0.269 0 0)"],
  ["--secondary", 8, "oklch(0.97 0 0)", 10, "oklch(0.269 0 0)"],
  ["--accent", 8, "oklch(0.97 0 0)", 10, "oklch(0.269 0 0)"],
  ["--sidebar-accent", 10, "oklch(0.97 0 0)", 10, "oklch(0.269 0 0)"],
  ["--border", 12, "oklch(0.922 0 0)", 12, "oklch(0.275 0 0)"],
  ["--input", 12, "oklch(0.922 0 0)", 12, "oklch(0.31 0 0)"],
  ["--sidebar-border", 12, "oklch(0.922 0 0)", 12, "oklch(0.275 0 0)"],
];

const known = <T extends string>(table: Record<T, string>, v?: string) => (v && Object.hasOwn(table, v) ? table[v as T] : undefined);

/** The CSS giving the instance's theme to kipitidy's tokens (the button text stays the theme's): only checked
 * #rrggbb values and known choices go in, whatever the server sent. Empty when nothing is set. */
export function brandStyle({ accent, accentDark, tint, radius, font, density }: Branding): string {
  const ok = (v?: string) => !!v && colour.test(v);
  const rule = (selector: string, vars: [string, string | undefined][]) => {
    const set = vars.filter(([, v]) => v).map(([k, v]) => `${k}:${v}`);
    return set.length ? `${selector}{${set.join(";")}}` : "";
  };
  const accentRule = (selector: string, value?: string) => (ok(value) ? rule(selector, [["--primary", value], ["--ring", value]]) : "");
  const mix = (pct: number, base: string) => `color-mix(in oklab, ${tint} ${pct}%, ${base})`;
  const tints = ok(tint)
    ? rule(":root:not(.dark)", tinted.map(([k, l, base]) => [k, mix(l, base)])) + rule(".dark", tinted.map(([k, , , d, base]) => [k, mix(d, base)]))
    : "";
  return (
    // Only in the light theme: the dark one keeps kipitid's rose unless it has its own accent.
    accentRule(":root:not(.dark)", accent) +
    accentRule(".dark", accentDark) +
    tints +
    rule(":root", [
      ["--radius", known(radii, radius)],
      ["--app-font", known(fonts, font)],
      ["--spacing", known(spacing, density)],
    ])
  );
}

/** The instance's logo, kipitid's when it has none; its URL changes with it (the server keeps it cached for good). */
export const logoURL = ({ logo }: Branding) => (logo ? `/api/branding/logo?v=${encodeURIComponent(logo)}` : "/logo.svg");

/** Names the instance in the UI strings ({{brand}}) and the tab title. */
export function applyName(name = defaultName) {
  i18n.options.interpolation!.defaultVariables!.brand = name || defaultName;
  if (typeof document !== "undefined") document.title = name || defaultName;
}

/** Shows a theme on the whole UI before it's saved (Admin › Branding); null goes back to the saved one. */
export const BrandingPreview = createContext<(t: Theme | null) => void>(() => {});
