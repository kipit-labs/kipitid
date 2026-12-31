import { useMutation, useQueryClient, type UseQueryResult } from "@tanstack/react-query";
import { Mail } from "lucide-react";
import { useState } from "react";
import { toast } from "sonner";
import { Button } from "@kipit-labs/kipitidy/button";
import { CheckboxField } from "@kipit-labs/kipitidy/checkbox-field";
import { ConfirmDialog } from "@kipit-labs/kipitidy/confirm-dialog";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@kipit-labs/kipitidy/dialog";
import { FloatingInput } from "@kipit-labs/kipitidy/floating-input";
import { SettingsGroup } from "@kipit-labs/kipitidy/settings-group";

import { useErrorMessage, useErrorToast } from "../errors.js";
import { useFormat } from "../format-hooks.js";
import { ListState } from "../list-state.js";
import { accountsKeys, useApi, useAuthState } from "../state.js";
import { useT } from "../t.js";
import type { Account, Invite } from "../types.gen.js";
import { LinkResult } from "./user-dialogs.js";

/** Invites someone by email, then shows the link: valid 7 days, copied to them or emailed. */
export function InviteDialog({ onClose }: { onClose: () => void }) {
  const { t } = useT();
  const api = useApi();
  const qc = useQueryClient();
  const errorMessage = useErrorMessage();
  const { emailEnabled = false } = useAuthState().data ?? {};
  const [email, setEmail] = useState("");
  const [send, setSend] = useState(emailEnabled);
  const create = useMutation({
    meta: { error: false },
    mutationFn: () => api.createInvite(email, send),
    onSuccess: () => qc.invalidateQueries({ queryKey: accountsKeys.invites }),
  });
  const made = create.data;
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent>
        {made ? (
          <>
            <DialogHeader>
              <DialogTitle className="wrap-anywhere">{t("admin.inviteMade", { email: made.email })}</DialogTitle>
              <DialogDescription>{t("admin.pendingInvitesDescription")}</DialogDescription>
            </DialogHeader>
            <LinkResult link={made} email={made.email} />
            <DialogFooter>
              <Button onClick={onClose}>{t("common.close")}</Button>
            </DialogFooter>
          </>
        ) : (
          <form
            className="contents"
            onSubmit={(e) => {
              e.preventDefault();
              create.mutate();
            }}
          >
            <DialogHeader>
              <DialogTitle>{t("admin.inviteSomeone")}</DialogTitle>
              <DialogDescription>{t("admin.inviteDescription")}</DialogDescription>
            </DialogHeader>
            <FloatingInput
              label={t("auth.email")}
              type="email"
              required
              autoComplete="off"
              value={email}
              onChange={(e) => setEmail(e.target.value)}
              aria-invalid={create.isError || undefined}
              description={create.isError ? errorMessage(create.error) : undefined}
            />
            {emailEnabled && <CheckboxField label={t("admin.sendInvite")} checked={send} onCheckedChange={setSend} />}
            <DialogFooter>
              <Button type="button" variant="outline" onClick={onClose}>
                {t("common.cancel")}
              </Button>
              <Button type="submit" loading={create.isPending}>
                {t("admin.invite")}
              </Button>
            </DialogFooter>
          </form>
        )}
      </DialogContent>
    </Dialog>
  );
}

/** The invites nobody used yet, each revocable; nothing without any. shown: those of the query to list. people: the accounts, for who invited. */
export function PendingInvites({ query: invites, shown, people }: { query: UseQueryResult<Invite[]>; shown: Invite[]; people: Account[] }) {
  const { t } = useT();
  const api = useApi();
  const qc = useQueryClient();
  const format = useFormat();
  const toastError = useErrorToast();
  const inviter = (id: string) => people.find((u) => u.id === id)?.name;
  const revoke = useMutation({
    meta: { error: false },
    onError: toastError(t("admin.saveFailed")),
    mutationFn: (i: Invite) => api.deleteInvite(i.id),
    onSuccess: () => {
      toast.success(t("admin.inviteRevoked"));
      void qc.invalidateQueries({ queryKey: accountsKeys.invites });
    },
  });
  if (!shown.length && !invites.isError) return null;
  return (
    <SettingsGroup title={t("admin.pendingInvites")} description={t("admin.pendingInvitesDescription")}>
      {invites.isError ? (
        <ListState query={invites} />
      ) : (
        <ul aria-label={t("admin.pendingInvites")} className="divide-y">
          {shown.map((i) => (
            <li key={i.id} className="flex items-center gap-3 py-2.5 first:pt-0 last:pb-0">
              <span className="flex size-8 shrink-0 items-center justify-center rounded-md bg-muted" aria-hidden>
                <Mail className="size-4" />
              </span>
              <div className="min-w-0 flex-1">
                <p className="truncate text-sm font-medium">{i.email}</p>
                <p className="flex flex-wrap gap-x-4 text-xs text-muted-foreground">
                  <span className="max-w-full truncate" title={format.dateTime(i.createdAt)}>
                    {inviter(i.createdBy)
                      ? t("admin.invitedBy", { name: inviter(i.createdBy), when: format.relative(i.createdAt) })
                      : t("admin.invitedWhen", { when: format.relative(i.createdAt) })}
                  </span>
                  <span>{t("admin.expires", { date: format.dateTime(i.expiresAt) })}</span>
                </p>
              </div>
              <ConfirmDialog
                trigger={
                  <Button size="sm" variant="outline" aria-label={t("admin.revokeInviteOf", { email: i.email })}>
                    {t("admin.revokeInvite")}
                  </Button>
                }
                title={t("admin.revokeInviteTitle", { email: i.email })}
                description={t("admin.revokeInviteDescription")}
                confirmLabel={t("admin.revokeInvite")}
                cancelLabel={t("common.cancel")}
                destructive
                onConfirm={() => revoke.mutate(i)}
              />
            </li>
          ))}
        </ul>
      )}
    </SettingsGroup>
  );
}
