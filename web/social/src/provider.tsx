import type { ReactNode } from "react";

import { SocialContext, type SocialConfig } from "./context.js";

/** Gives the social components and hooks the app's routes, links and viewer. */
export function SocialProvider({ children, ...config }: SocialConfig & { children: ReactNode }) {
  return <SocialContext value={config}>{children}</SocialContext>;
}
