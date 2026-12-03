import type { TFunction } from "i18next";
import { useTranslation } from "react-i18next";

import { useAccounts } from "./context.js";
import { accountsNamespace } from "./i18n/index.js";

/** The accounts namespace's t, with the app's name as {{app}}; i18n for the language. */
export function useT() {
  const { t: raw, i18n } = useTranslation(accountsNamespace);
  const { appName } = useAccounts();
  const t = ((key: string, options?: Record<string, unknown>) => raw(key, { app: appName, ...options })) as TFunction;
  return { t, i18n };
}
