import { formatDate, formatDateTime, formatRelative } from "./format.js";
import { useT } from "./t.js";

/** Dates in the UI's language: how long ago, a date and time, a date. */
export function useFormat() {
  const { t, i18n } = useT();
  const lng = i18n.language || "en";
  return {
    relative: (iso: string) => formatRelative(iso, lng, t("time.justNow")),
    dateTime: (iso: string) => formatDateTime(iso, lng),
    date: (iso: string) => formatDate(iso, lng),
  };
}
