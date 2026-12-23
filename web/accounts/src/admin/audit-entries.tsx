import type { TFunction } from "i18next";
import { cn } from "cn";
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@kipit-labs/kipitidy/table";

import { useFormat } from "../format-hooks.js";
import { useT } from "../t.js";
import type { AuditEvent, AuditKind } from "../types.gen.js";
import { describeUserAgent } from "../user-agent.js";
import { categoryDot, useAuditKinds } from "./audit-kinds.js";
import { byDay, describeDetail, type AuditFilters } from "./audit.js";

/** Adds one filter: a value shown in a row, clicked. */
export type AddFilter = (f: Partial<AuditFilters>) => void;

type EntriesProps = { events: AuditEvent[]; label: string; add: AddFilter };

/** Names the device behind a user agent, as the account's sessions do. */
function useDevice() {
  const { t } = useT();
  return (ua: string) => describeUserAgent(ua, t).label;
}

/** The log as a table, newest first, when its container has the room: an app's sidebar takes some of the screen. */
export function AuditTable({ events, label, add }: EntriesProps) {
  const { t } = useT();
  const device = useDevice();
  const format = useFormat();
  return (
    <Table aria-label={label} className="hidden table-fixed @[56rem]:table">
      <TableHeader>
        <TableRow className="hover:bg-transparent">
          <TableHead className="w-[10%]">{t("audit.columns.time")}</TableHead>
          <TableHead className="w-[16%]">{t("audit.columns.event")}</TableHead>
          <TableHead className="w-[19%]">{t("audit.columns.account")}</TableHead>
          <TableHead className="w-[19%]">{t("audit.columns.by")}</TableHead>
          <TableHead className="w-[13%]">{t("audit.columns.ip")}</TableHead>
          <TableHead className="w-[10%]">{t("audit.columns.device")}</TableHead>
          <TableHead>{t("audit.columns.detail")}</TableHead>
        </TableRow>
      </TableHeader>
      <TableBody>
        {events.map((e) => (
          <TableRow key={e.id}>
            <TableCell className="whitespace-normal text-muted-foreground">
              <time dateTime={e.at} title={format.dateTime(e.at)}>
                {format.relative(e.at)}
              </time>
            </TableCell>
            <TableCell className="whitespace-normal">
              <Kind kind={e.kind} add={add} />
            </TableCell>
            <TableCell className="whitespace-normal">{e.email && <Value onClick={() => add({ email: e.email })}>{e.email}</Value>}</TableCell>
            <TableCell className="whitespace-normal">{e.actor && <Value onClick={() => add({ actor: e.actor })}>{e.actor}</Value>}</TableCell>
            <TableCell className="font-mono text-xs whitespace-normal">{e.ip && <Value onClick={() => add({ ip: e.ip })}>{e.ip}</Value>}</TableCell>
            <TableCell className="whitespace-normal text-muted-foreground">{e.userAgent && device(e.userAgent)}</TableCell>
            <TableCell className="whitespace-normal text-muted-foreground [overflow-wrap:anywhere]" title={e.detail}>
              {describeDetail(e, t)}
            </TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );
}

/** The log as a list per day, newest first, where the table has no room: the same events. */
export function AuditDays({ events, label, add }: EntriesProps) {
  const { t, i18n } = useT();
  const describe = useDevice();
  const format = useFormat();
  const lng = i18n.language || "en";
  const time = new Intl.DateTimeFormat(lng, { timeStyle: "short" });
  return (
    <section aria-label={label} className="space-y-4 @[56rem]:hidden">
      {byDay(events).map(({ day, events }) => (
        <div key={day.getTime()}>
          <h3 className="sticky top-0 z-10 -mx-1 bg-card px-1 py-1 text-xs font-medium tracking-wide text-muted-foreground uppercase">
            {dayLabel(day, lng, t)}
          </h3>
          <ul aria-label={dayLabel(day, lng, t)} className="divide-y">
            {events.map((e) => {
              const detail = describeDetail(e, t);
              const device = e.userAgent && describe(e.userAgent);
              return (
                <li key={e.id} className="space-y-0.5 py-2.5">
                  <div className="flex items-baseline justify-between gap-3">
                    <Kind kind={e.kind} add={add} />
                    <time dateTime={e.at} title={format.dateTime(e.at)} className="shrink-0 text-xs text-muted-foreground tabular-nums">
                      {time.format(new Date(e.at))}
                    </time>
                  </div>
                  {(e.email || detail) && (
                    <p className="pl-4 text-sm [overflow-wrap:anywhere]">
                      {e.email && <Value onClick={() => add({ email: e.email })}>{e.email}</Value>}
                      {e.email && detail && <span className="text-muted-foreground"> · </span>}
                      {detail && <span className="text-muted-foreground">{detail}</span>}
                    </p>
                  )}
                  <p className="pl-4 text-xs text-muted-foreground [overflow-wrap:anywhere]">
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

function dayLabel(day: Date, lng: string, t: TFunction): string {
  const today = new Date();
  today.setHours(0, 0, 0, 0);
  const days = Math.round((today.getTime() - day.getTime()) / 86_400_000);
  if (days === 0) return t("time.today");
  if (days === 1) return t("time.yesterday");
  return new Intl.DateTimeFormat(lng, { weekday: "long", day: "numeric", month: "long", year: day.getFullYear() === today.getFullYear() ? undefined : "numeric" }).format(day);
}

/** The event, coloured by its category (red text when alarming); clicked, it filters on its kind. */
function Kind({ kind, add }: { kind: AuditKind; add: AddFilter }) {
  const { label, category, alarming } = useAuditKinds().info(kind);
  return (
    <button
      type="button"
      onClick={() => add({ kind: [kind] })}
      className={cn("inline-flex items-start gap-2 text-left text-sm font-medium hover:underline", alarming && "text-destructive")}
    >
      <span aria-hidden className={cn("mt-1.5 size-2 shrink-0 rounded-full", categoryDot[category])} />
      {label}
    </button>
  );
}

/** A value of a row that filters the log on itself; whole, on as many lines as it takes. */
function Value({ onClick, children }: { onClick: () => void; children: string }) {
  const { t } = useT();
  return (
    <button type="button" onClick={onClick} title={t("audit.filterOn", { value: children })} className="max-w-full text-left align-bottom [overflow-wrap:anywhere] hover:underline">
      {children}
    </button>
  );
}
