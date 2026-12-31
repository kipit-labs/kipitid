import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { Button } from "@kipit-labs/kipitidy/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@kipit-labs/kipitidy/dialog";

import { useAccounts } from "../context.js";
import { useErrorToast } from "../errors.js";
import { useFormat } from "../format-hooks.js";
import { ListState } from "../list-state.js";
import { deviceIcons, groupSessions, type SessionGroup } from "../session-groups.js";
import { accountsKeys, useApi } from "../state.js";
import { useT } from "../t.js";
import type { Account } from "../types.gen.js";

/** Where someone is signed in, by device: an admin signs them out of one, or everywhere, without a ban. */
export function UserSessionsDialog({ user, onClose }: { user: Account; onClose: () => void }) {
  const { t } = useT();
  const api = useApi();
  const qc = useQueryClient();
  const format = useFormat();
  const toastError = useErrorToast();
  const key = accountsKeys.userSessions(user.id);
  const sessions = useQuery({ queryKey: key, queryFn: () => api.userSessions(user.id) });
  const done = (message: string) => () => toast.success(message);
  // Even a revoke that failed may have ended some of a group's sessions: the list is read again either way.
  const refresh = () => {
    void qc.invalidateQueries({ queryKey: key });
    void qc.invalidateQueries({ queryKey: accountsKeys.audit });
  };
  const revoke = useMutation({
    meta: { error: false },
    mutationFn: (g: SessionGroup) => Promise.all(g.sessions.map((s) => api.revokeUserSessions(user.id, s.id))),
    onSuccess: done(t("sessions.revoked")),
    onError: toastError(t("sessions.revokeFailed")),
    onSettled: refresh,
  });
  const all = useMutation({
    meta: { error: false },
    mutationFn: () => api.revokeUserSessions(user.id),
    onSuccess: done(user.atProvider ? t("admin.signedOutHome", { name: user.name }) : t("admin.signedOutEverywhere", { name: user.name })),
    onError: toastError(t("sessions.revokeFailed")),
    onSettled: refresh,
  });
  const home = useAccounts().home?.name ?? t("admin.mfaProvider");
  const title = t("admin.sessionsTitle", { name: user.name });
  const groups = groupSessions(sessions.data ?? [], t);
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          <DialogDescription>{user.atProvider ? t("admin.sessionsDescriptionHome", { home }) : t("admin.sessionsDescription")}</DialogDescription>
        </DialogHeader>
        <ListState query={sessions} rows={2} />
        {sessions.data &&
          (groups.length ? (
            <ul aria-label={title} className="max-h-80 divide-y overflow-y-auto">
              {groups.map((g) => {
                const Icon = deviceIcons[g.device];
                const line = [t("sessions.active", { when: format.relative(g.lastUsedAt) }), g.ip];
                if (g.sessions.length > 1) line.push(t("sessions.count", { count: g.sessions.length }));
                return (
                  <li key={`${g.label}${g.ip}`} className="flex items-center gap-3 py-2.5 first:pt-0 last:pb-0">
                    <Icon className="size-4 shrink-0 text-muted-foreground" aria-hidden />
                    <div className="min-w-0 flex-1">
                      <p className="truncate text-sm font-medium">{g.label}</p>
                      <p className="truncate text-xs text-muted-foreground">{line.filter(Boolean).join("\u2003")}</p>
                    </div>
                    <Button variant="destructive" size="sm" aria-label={t("sessions.signOutOne", { device: g.label })} disabled={revoke.isPending} onClick={() => revoke.mutate(g)}>
                      {t("sessions.signOut")}
                    </Button>
                  </li>
                );
              })}
            </ul>
          ) : (
            <p className="py-4 text-center text-sm text-muted-foreground">{t("admin.noSessions")}</p>
          ))}
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            {t("common.close")}
          </Button>
          {groups.length > 0 && (
            <Button variant="destructive" loading={all.isPending} onClick={() => all.mutate()}>
              {user.atProvider ? t("admin.signOutHome") : t("admin.signOutEverywhere")}
            </Button>
          )}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
