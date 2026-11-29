import { useTranslation } from "react-i18next";

import { ApiError } from "./api.js";

/**
 * What to tell the user about a failed request: the social catalog's translation of its code, else the app's
 * (errors.<code> in its default namespace), else the API's message, else fallback.
 */
export function useErrorMessage() {
  const { t, i18n } = useTranslation("social");
  return (err: unknown, fallback: string = t("errors.generic")): string => {
    if (!(err instanceof ApiError)) return fallback;
    const key = `errors.${err.code}`;
    if (err.code && i18n.exists(key, { ns: "social" })) return t(key, err.params);
    if (err.code && i18n.exists(key)) return i18n.t(key, err.params);
    return err.message || fallback;
  };
}
