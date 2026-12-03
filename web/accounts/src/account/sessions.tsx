import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { HelpCircle, Laptop, Smartphone } from "lucide-react";
import { useState } from "react";
import { toast } from "sonner";
import { Button } from "@kipit-labs/kipitidy/button";
import { Section } from "@kipit-labs/kipitidy/section";

import { useErrorToast } from "../errors.js";
import { useFormat } from "../format-hooks.js";
import { ListState } from "../list-state.js";
import { groupSessions, type SessionGroup } from "../session-groups.js";
import { accountsKeys, useApi } from "../state.js";
import { useT } from "../t.js";
import type { Device } from "../user-agent.js";

const deviceIcons: Record<Device, typeof Laptop> = { desktop: Laptop, mobile: Smartphone, unknown: HelpCircle };

/** How many devices show before "Show all". */
const FIRST = 5;

/** Where the account is signed in, by device and IP: this browser first, then the most recently used; each other
 * device can be signed out. */
export function Sessions() {
  const { t } = useT();
  const api = useApi();
  const qc = useQueryClient();
  const format = useFormat();
  const toastError = useErrorToast();
  const [all, setAll] = useState(false);
  const sessions = useQuery({ queryKey: accountsKeys.sessions, queryFn: api.sessions });
  const done = (message: string) => () => {
    toast.success(message);
    void qc.invalidateQueries({ queryKey: accountsKeys.sessions });
  };
  const revoke = useMutation({
    meta: { error: false },
    // Every session of the device but this browser's.
    mutationFn: (g: SessionGroup) => Promise.all(g.sessions.filter((s) => !s.current).map((s) => api.revokeSession(s.id))),
    onSuccess: done(t("sessions.revoked")),
    onError: toastError(t("sessions.revokeFailed")),
  });
  const others = useMutation({
    meta: { error: false },
    mutationFn: api.revokeOtherSessions,
    onSuccess: done(t("sessions.othersRevoked")),
    onError: toastError(t("sessions.revokeFailed")),
  });
  const groups = groupSessions(sessions.data ?? [], t);
  const shown = all ? groups : groups.slice(0, FIRST);
  return (
    <Section
      title={t("sessions.title")}
      description={t("sessions.description")}
      actions={
        (sessions.data?.length ?? 0) > 1 && (
          <Button size="sm" variant="outline" loading={others.isPending} onClick={() => others.mutate()}>
            {t("sessions.signOutOthers")}
          </Button>
        )
      }
    >
      <ListState query={sessions} rows={2} />
      {sessions.data && (
        <ul aria-label={t("sessions.title")} className="divide-y">
          {shown.map((g) => {
            const Icon = deviceIcons[g.device];
            const count = g.sessions.length;
            const line = g.current ? [t("sessions.thisDevice")] : [t("sessions.active", { when: format.relative(g.lastUsedAt) }), g.ip];
            if (count > 1) line.push(t("sessions.count", { count }));
            return (
              <li key={`${g.label}${g.ip}`} className="flex items-center gap-3 py-2.5 first:pt-0 last:pb-0">
                <Icon className="size-4 shrink-0 text-muted-foreground" aria-hidden />
                <div className="min-w-0 flex-1">
                  <p className="truncate text-sm font-medium">{g.label}</p>
                  <p className="truncate text-xs text-muted-foreground">{line.filter(Boolean).join(" · ")}</p>
                </div>
                {g.sessions.some((s) => !s.current) && (
                  <Button
                    variant="ghost"
                    size="sm"
                    aria-label={t("sessions.signOutOne", { device: g.label })}
                    disabled={revoke.isPending}
                    onClick={() => revoke.mutate(g)}
                  >
                    {t("sessions.signOut")}
                  </Button>
                )}
              </li>
            );
          })}
        </ul>
      )}
      {groups.length > FIRST && (
        <Button variant="ghost" size="sm" className="w-full" onClick={() => setAll(!all)}>
          {all ? t("sessions.showFewer") : t("sessions.showAll", { count: groups.length })}
        </Button>
      )}
    </Section>
  );
}
