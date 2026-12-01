import { useQuery } from "@tanstack/react-query";
import { useEffect, useState, type ReactNode } from "react";

import type { Theme } from "@/lib/api";
import { authQuery } from "@/lib/auth";
import { applyName, brandStyle, BrandingPreview } from "@/lib/branding";

/** Gives every page the instance's branding: its name (strings, tab title) and theme, or the theme being edited. */
export function Brand({ children }: { children: ReactNode }) {
  const branding = useQuery(authQuery).data?.branding ?? {};
  const [preview, setPreview] = useState<Theme | null>(null);
  const name = branding.name;
  // Before the children render with it: the effect would come a frame late.
  applyName(name);
  useEffect(() => applyName(name), [name]);
  const css = brandStyle(preview ?? branding);
  return (
    <BrandingPreview.Provider value={setPreview}>
      {css && <style>{css}</style>}
      {children}
    </BrandingPreview.Provider>
  );
}
