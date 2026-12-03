import { useTranslation } from "react-i18next";
import { cn } from "cn";
import { accountsNamespace, describeUserAgent } from "@kipit-labs/accounts";

import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@kipit-labs/kipitidy/table";
import type { AuditEvent, AuditKind } from "@/lib/api";
import { formatDateTime, formatRelative } from "@/lib/format";
import { currentLanguage } from "@/i18n";

import { alarming, byDay, categoryDot, categoryOf, describeDetail, type AuditFilters } from "./auditLog";

/** Adds one filter: a value shown in a row, clicked. */
export type AddFilter = (f: Partial<AuditFilters>) => void;

type EntriesProps = { events: AuditEvent[]; label: string; add: AddFilter };

/** Names the device behind a user agent, as the account's sessions do. */
function useDevice() {
  const { t } = useTranslation(accountsNamespace);
  return (ua: string) => describeUserAgent(ua, t).label;
}

/** The log on a desktop: a table, newest first. */
export function AuditTable({ events, label, add }: EntriesProps) {
  const { t } = useTranslation();
  const device = useDevice();
  return (
    <Table aria-label={label}>
      <TableHeader>
        <TableRow className="hover:bg-transparent">
          <TableHead>{t("audit.columns.time")}</TableHead>
          <TableHead>{t("audit.columns.event")}</TableHead>
          <TableHead>{t("audit.columns.account")}</TableHead>
          <TableHead>{t("audit.columns.by")}</TableHead>
          <TableHead>{t("audit.columns.ip")}</TableHead>
          <TableHead>{t("audit.columns.device")}</TableHead>
          <TableHead>{t("audit.columns.detail")}</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {events.map((e) => (
          <TableRow key={e.id}>
            <TableCell className="whitespace-nowrap text-muted-foreground">
              <time dateTime={e.at} title={formatDateTime(e.at)}>
                {formatRelative(e.at)}
              </time>
            </TableCell>
            <TableCell className="min-w-44">
              <Kind kind={e.kind} add={add} />
            </TableCell>
            <TableCell className="max-w-56 truncate">{e.email && <Value onClick={() => add({ email: e.email })}>{e.email}</Value>}</TableCell>
            <TableCell className="max-w-48 truncate">{e.actor && <Value onClick={() => add({ actor: e.actor })}>{e.actor}</Value>}</TableCell>
            <TableCell className="whitespace-nowrap font-mono text-xs">{e.ip && <Value onClick={() => add({ ip: e.ip })}>{e.ip}</Value>}</TableCell>
            <TableCell className="whitespace-nowrap text-muted-foreground">{e.userAgent && device(e.userAgent)}</TableCell>
            <TableCell className="min-w-48 text-muted-foreground [overflow-wrap:anywhere]" title={e.detail}>
              {describeDetail(e, t)}
            </TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}

/** The log on a phone: a list per day, newest first. */
export function AuditDays({ events, label, add }: EntriesProps) {
  const { t } = useTranslation();
  const describe = useDevice();
  const time = new Intl.DateTimeFormat(currentLanguage(), { timeStyle: "short" });
  return (
    <section aria-label={label} className="space-y-4">
      {byDay(events).map(({ day, events }) => (
        <div key={day.getTime()}>
          <h3 className="sticky top-0 z-10 -mx-1 bg-card px-1 py-1 text-xs font-medium tracking-wide text-muted-foreground uppercase">
            {dayLabel(day, t)}
          </h3>
          <ul aria-label={dayLabel(day, t)} className="divide-y">
            {events.map((e) => {
              const detail = describeDetail(e, t);
              const device = e.userAgent && describe(e.userAgent);
              return (
                <li key={e.id} className="space-y-0.5 py-2.5">
                  <div className="flex items-baseline justify-between gap-3">
                    <Kind kind={e.kind} add={add} />
                    <time dateTime={e.at} title={formatDateTime(e.at)} className="shrink-0 text-xs text-muted-foreground tabular-nums">
                      {time.format(new Date(e.at))}
                    </time>
                  </div>
                  {(e.email || detail) && (
                    <p className="truncate pl-4 text-sm">
                      {e.email && <Value onClick={() => add({ email: e.email })}>{e.email}</Value>}
                      {e.email && detail && <span className="text-muted-foreground"> · </span>}
                      {detail && <span className="text-muted-foreground">{detail}</span>}
                    </p>
                  )}
                  <p className="truncate pl-4 text-xs text-muted-foreground">
                    {e.actor && (
                      <>
                        {t("audit.byPrefix")} <Value onClick={() => add({ actor: e.actor })}>{e.actor}</Value>
                        {(e.ip || device) && " · "}
                      </>
                    )}
                    {e.ip && <Value onClick={() => add({ ip: e.ip })}>{e.ip}</Value>}
                    {e.ip && device && " · "}
                    {device}
                  </p>
                </li>
              );
            })}
          </ul>
        </div>
      ))}
    </section>
  );
}

function dayLabel(day: Date, t: (k: string) => string): string {
  const today = new Date();
  today.setHours(0, 0, 0, 0);
  const days = Math.round((today.getTime() - day.getTime()) / 86_400_000);
  if (days === 0) return t("time.today");
  if (days === 1) return t("time.yesterday");
  return new Intl.DateTimeFormat(currentLanguage(), { weekday: "long", day: "numeric", month: "long", year: day.getFullYear() === today.getFullYear() ? undefined : "numeric" }).format(day);
}

/** The event, coloured by its category (red text when alarming); clicked, it filters on its kind. */
function Kind({ kind, add }: { kind: AuditKind; add: AddFilter }) {
  const { t } = useTranslation();
  return (
    <button
      type="button"
      onClick={() => add({ kind: [kind] })}
      className={cn("inline-flex items-start gap-2 text-left text-sm font-medium hover:underline", alarming.includes(kind) && "text-destructive")}
    >
      <span aria-hidden className={cn("mt-1.5 size-2 shrink-0 rounded-full", categoryDot[categoryOf(kind)])} />
      {t(`audit.kinds.${kind}`)}
    </button>
  );
}

/** A value of a row that filters the log on itself. */
function Value({ onClick, children }: { onClick: () => void; children: string }) {
  const { t } = useTranslation();
  return (
    <button type="button" onClick={onClick} title={t("audit.filterOn", { value: children })} className="hover:underline">
      {children}
    </button>
  );
}
