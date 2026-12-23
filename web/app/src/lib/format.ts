import { currentLanguage } from "@/i18n";

/** A date and time in the UI language, e.g. "Nov 29, 2026, 12:00 PM". */
export function formatDateTime(iso: string): string {
  return new Intl.DateTimeFormat(currentLanguage(), { dateStyle: "medium", timeStyle: "short" }).format(new Date(iso));
}
