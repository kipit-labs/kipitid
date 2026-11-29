import { useTranslation } from "react-i18next";

/** The fields of a failed request that the package reads, whichever class threw it (its ApiError or the app's). */
type HttpError = Error & { status: number; code?: string; params?: Record<string, unknown> };

/** Whether err is a failed request: an error with an HTTP status, not a network failure. */
function isHttpError(err: unknown): err is HttpError {
  return err instanceof Error && typeof (err as { status?: unknown }).status === "number";
}

/**
 * What to tell the user about a failed request: the social catalog's translation of its code, else the app's
 * (errors.<code> in its default namespace), else the API's message, else fallback.
 */
export function useErrorMessage() {
  const { t, i18n } = useTranslation("social");
  return (err: unknown, fallback: string = t("errors.generic")): string => {
    if (!isHttpError(err)) return fallback;
    const key = `errors.${err.code}`;
    if (err.code && i18n.exists(key, { ns: "social" })) return t(key, err.params);
    if (err.code && i18n.exists(key)) return i18n.t(key, err.params);
    return err.message || fallback;
  };
}
