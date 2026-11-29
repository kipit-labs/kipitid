import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { HelpCircle, Laptop, Smartphone } from "lucide-react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { Button } from "@kipit-labs/kipitidy/button";
import { Loading } from "@kipit-labs/kipitidy/loading";
import { Section } from "@kipit-labs/kipitidy/section";

import { api, type Session } from "@/lib/api";
import { formatDateTime, formatRelative } from "@/lib/format";

import { describeUserAgent, type Device } from "./userAgent";

const deviceIcons: Record<Device, typeof Laptop> = { desktop: Laptop, mobile: Smartphone, unknown: HelpCircle };

const sessionsKey = ["sessions"];

/** Where the account is signed in: this browser first, then the most recently used; each other one can be signed out. */
export function Sessions() {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const sessions = useQuery({ queryKey: sessionsKey, queryFn: api.sessions });
  const done = (message: string) => () => {
    toast.success(message);
    void qc.invalidateQueries({ queryKey: sessionsKey });
  };
  const revoke = useMutation({ meta: { error: t("sessions.revokeFailed") }, mutationFn: (s: Session) => api.revokeSession(s.id), onSuccess: done(t("sessions.revoked")) });
  const others = useMutation({ meta: { error: t("sessions.revokeFailed") }, mutationFn: api.revokeOtherSessions, onSuccess: done(t("sessions.othersRevoked")) });
  const list = [...(sessions.data ?? [])].sort((a, b) => Number(b.current) - Number(a.current) || b.lastUsedAt.localeCompare(a.lastUsedAt));
  return (
    <Section
      title={t("sessions.title")}
      description={t("sessions.description")}
      actions={
        list.length > 1 && (
          <Button size="sm" variant="outline" loading={others.isPending} onClick={() => others.mutate()}>
            {t("sessions.signOutOthers")}
          </Button>
        )
      }
    >
      {sessions.isPending ? (
        <Loading className="py-4" />
      ) : (
        <ul aria-label={t("sessions.title")} className="divide-y">
          {list.map((s) => {
            const { label, device } = describeUserAgent(s.userAgent);
            const Icon = deviceIcons[device];
            return (
              <li key={s.id} className="flex items-center gap-3 py-2 first:pt-0 last:pb-0">
                <Icon className="size-4 shrink-0 text-muted-foreground" aria-hidden />
                <div className="min-w-0 flex-1">
                  <p className="truncate text-sm font-medium">{label}</p>
                  <p className="truncate text-xs text-muted-foreground" title={t("sessions.signedIn", { date: formatDateTime(s.createdAt) })}>
                    {s.current ? t("sessions.thisDevice") : [t("sessions.active", { when: formatRelative(s.lastUsedAt) }), s.ip].filter(Boolean).join(" · ")}
                  </p>
                </div>
                {!s.current && (
                  <Button variant="ghost" size="sm" aria-label={t("sessions.signOutOne", { device: label })} disabled={revoke.isPending} onClick={() => revoke.mutate(s)}>
                    {t("sessions.signOut")}
                  </Button>
                )}
              </li>
            );
          })}
        </ul>
      )}
    </Section>
  );
}
