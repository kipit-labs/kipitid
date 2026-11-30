import { useQuery } from "@tanstack/react-query";
import { useEffect } from "react";

import { authQuery } from "@/lib/auth";
import { applyName, brandStyle } from "@/lib/branding";

/** Gives every page the instance's branding: its name (strings, tab title) and accents. */
export function Brand() {
  const branding = useQuery(authQuery).data?.branding ?? {};
  const name = branding.name;
  // Before the children render with it: the effect would come a frame late.
  applyName(name);
  useEffect(() => applyName(name), [name]);
  const css = brandStyle(branding);
  return css ? <style>{css}</style> : null;
}
