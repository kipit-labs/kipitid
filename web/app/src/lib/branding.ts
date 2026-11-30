import i18n from "@/i18n";

import type { Branding } from "./api";

/** kipitid's own name, for an instance never named. */
export const defaultName = "kipitid";

const colour = /^#[0-9a-f]{6}$/;

/** The CSS giving the instance's accents to kipitidy's tokens (the button text stays the theme's): only checked
 * #rrggbb values go in, whatever the server sent. Empty when neither is set. */
export function brandStyle({ accent, accentDark }: Branding): string {
  const rule = (selector: string, value?: string) => (value && colour.test(value) ? `${selector}{--primary:${value};--ring:${value}}` : "");
  return rule(":root", accent) + rule(".dark", accentDark);
}

/** The instance's logo, kipitid's when it has none; its URL changes with it (the server keeps it cached for good). */
export const logoURL = ({ logo }: Branding) => (logo ? `/api/branding/logo?v=${encodeURIComponent(logo)}` : "/logo.svg");

/** Names the instance in the UI strings ({{brand}}) and the tab title. */
export function applyName(name = defaultName) {
  i18n.options.interpolation!.defaultVariables!.brand = name || defaultName;
  if (typeof document !== "undefined") document.title = name || defaultName;
}
