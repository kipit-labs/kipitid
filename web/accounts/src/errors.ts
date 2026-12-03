import { toast } from "sonner";

import { accountsNamespace } from "./i18n/index.js";
import { useT } from "./t.js";

/** The fields of a failed request that the package reads, whichever class threw it (its ApiError or the app's). */
export type HttpError = Error & { status: number; code?: string; params?: Record<string, unknown> };

/** Whether err is a failed request: an error with an HTTP status, not a network failure. */
export function isHttpError(err: unknown): err is HttpError {
  return err instanceof Error && typeof (err as { status?: unknown }).status === "number";
}

/** The code of a failed request, if it has one. */
export const codeOf = (err: unknown) => (isHttpError(err) ? err.code : undefined);

/**
 * What to tell the user about a failed request: the app's translation of its code (errors.<code> in its default
 * namespace), else the accounts catalog's, else the API's message. A network failure says so.
 */
export function useErrorMessage() {
  const { t, i18n } = useT();
  const own = (key: string, params?: Record<string, unknown>) =>
    i18n.exists(key) ? i18n.t(key, params) : i18n.exists(key, { ns: accountsNamespace }) ? t(key, params) : undefined; // i18n-dynamic: errors.<code>, each code checked below
  return (err: unknown): string => {
    if (!isHttpError(err)) return own("errors.network") ?? "";
    return (err.code && own(`errors.${err.code}`, err.params)) || err.message || own("errors.generic") || "";
  };
}

/** A failed change's toast: title (else "Something went wrong") and why. */
export function useErrorToast() {
  const { t, i18n } = useT();
  const message = useErrorMessage();
  return (title?: string) => (err: unknown) =>
    void toast.error(title ?? (i18n.exists("errors.generic") ? i18n.t("errors.generic") : t("errors.generic")), { description: message(err) });
}
