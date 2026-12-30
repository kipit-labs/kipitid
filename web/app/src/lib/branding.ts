import { createContext } from "react";
import type { AppTheme } from "@kipit-labs/kipitidy/app-theme";

import i18n from "@/i18n";

import type { Branding } from "./api";

/** kipitid's own name, for an instance never named. */
export const defaultName = "kipitid";

/** The instance's theme alone. */
export const themeOf = ({ name: _name, logo: _logo, ...theme }: Branding): AppTheme => theme;

/** The instance's logo, kipitid's when it has none; its URL changes with it (the server keeps it cached for good). */
export const logoURL = ({ logo }: Branding) => (logo ? `/api/branding/logo?v=${encodeURIComponent(logo)}` : "/logo.svg");

/** Names the instance in the UI strings ({{brand}}) and the tab title. */
export function applyName(name = defaultName) {
  i18n.options.interpolation!.defaultVariables!.brand = name || defaultName;
  if (typeof document !== "undefined") document.title = name || defaultName;
}

/** Shows a theme on the whole UI before it's saved (Admin › Branding); null goes back to the saved one. */
export const BrandingPreview = createContext<(t: AppTheme | null) => void>(() => {});
