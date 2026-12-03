import type { ReactNode } from "react";

import { AccountsContext, type AccountsConfig } from "./context.js";

/** Gives the account components and hooks the app's name, pages, router and requests. */
export function AccountsProvider({ children, ...config }: AccountsConfig & { children: ReactNode }) {
  return <AccountsContext value={config}>{children}</AccountsContext>;
}
