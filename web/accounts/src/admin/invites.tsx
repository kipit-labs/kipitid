import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { toast } from "sonner";
import { Button } from "@kipit-labs/kipitidy/button";
import { CheckboxField } from "@kipit-labs/kipitidy/checkbox-field";
import { ConfirmDialog } from "@kipit-labs/kipitidy/confirm-dialog";
import { Input } from "@kipit-labs/kipitidy/input";
import { PageHeader } from "@kipit-labs/kipitidy/page-header";
import { Section } from "@kipit-labs/kipitidy/section";

import type { Link } from "../api.js";
import { useErrorMessage, useErrorToast } from "../errors.js";
import { useFormat } from "../format-hooks.js";
import { ListState } from "../list-state.js";
import { accountsKeys, useApi, useAuthState } from "../state.js";
import { useT } from "../t.js";
import type { Invite } from "../types.gen.js";
import { LinkResult } from "./user-dialogs.js";

/** Invites someone by email: a link valid 7 days, copied to them or emailed. */
export function Invites() {
  const { t } = useT();
  const api = useApi();
  const qc = useQueryClient();
  const format = useFormat();
  const errorMessage = useErrorMessage();
  const toastError = useErrorToast();
  const { emailEnabled = false, localOff = false } = useAuthState().data ?? {};
  const [email, setEmail] = useState("");
  const [send, setSend] = useState(emailEnabled);
  const [made, setMade] = useState<(Link & { email: string }) | null>(null);
  const invites = useQuery({ queryKey: accountsKeys.invites, queryFn: api.invites, enabled: !localOff });
  // Who invited: the list of people has their names.
  const people = useQuery({ queryKey: accountsKeys.users, queryFn: () => api.users(), enabled: !localOff });
  const inviter = (id: string) => people.data?.find((u) => u.id === id)?.name;
  const create = useMutation({
    meta: { error: false },
    mutationFn: () => api.createInvite(email, send),
    onSuccess: (inv) => {
      setMade(inv);
      setEmail("");
      void qc.invalidateQueries({ queryKey: accountsKeys.invites });
    },
  });
  const revoke = useMutation({
    meta: { error: false },
    onError: toastError(t("admin.saveFailed")),
    mutationFn: (i: Invite) => api.deleteInvite(i.id),
    onSuccess: (_, i) => {
      toast.success(t("admin.inviteRevoked"));
      // Its link no longer works.
      setMade((m) => (m?.email === i.email ? null : m));
      void qc.invalidateQueries({ queryKey: accountsKeys.invites });
    },
  });
  // The server serves no invites then: the home provider is the only way in.
  if (localOff) return <PageHeader title={t("admin.invites")} description={t("admin.invitesOff")} />;
  return (
    <div className="space-y-6">
      <PageHeader
        title={t("admin.invites")}
        description={t("admin.inviteDescription")}
        actions={
          <form
            className="flex w-full flex-wrap items-center gap-2 sm:w-auto"
            onSubmit={(e) => {
              e.preventDefault();
              create.mutate();
            }}
          >
            <Input
              type="email"
              required
              autoComplete="off"
              aria-label={t("auth.email")}
              placeholder={t("admin.invitePlaceholder")}
              className="min-w-0 flex-1 sm:w-64"
              value={email}
              onChange={(e) => setEmail(e.target.value)}
            />
            <Button type="submit" loading={create.isPending}>
              {t("admin.invite")}
            </Button>
            {emailEnabled && <CheckboxField label={t("admin.sendInvite")} checked={send} onCheckedChange={setSend} />}
          </form>
        }
      />
      {create.isError && (
        <p role="alert" className="text-sm text-destructive">
          {errorMessage(create.error)}
        </p>
      )}
      {made && (
        <Section title={t("admin.inviteMade", { email: made.email })}>
          <LinkResult link={made} email={made.email} />
        </Section>
      )}
      <Section title={t("admin.pendingInvites")}>
        <ListState query={invites} rows={2} />
        {invites.data &&
          (invites.data.length ? (
            <ul aria-label={t("admin.pendingInvites")} className="divide-y">
              {invites.data.map((i) => (
                <li key={i.id} className="flex items-center gap-3 py-2.5 first:pt-0 last:pb-0">
                  <div className="min-w-0 flex-1 md:grid md:grid-cols-[minmax(0,2fr)_minmax(0,2fr)_minmax(0,1.5fr)] md:items-center md:gap-4">
                    <p className="truncate text-sm font-medium">{i.email}</p>
                    <p className="truncate text-xs text-muted-foreground md:text-sm" title={format.dateTime(i.createdAt)}>
                      {inviter(i.createdBy)
                        ? t("admin.invitedBy", { name: inviter(i.createdBy), when: format.relative(i.createdAt) })
                        : t("admin.invitedWhen", { when: format.relative(i.createdAt) })}
                    </p>
                    <p className="text-xs text-muted-foreground md:text-sm">{t("admin.expires", { date: format.dateTime(i.expiresAt) })}</p>
                  </div>
                  <ConfirmDialog
                    trigger={
                      <Button size="sm" variant="destructive" aria-label={t("admin.revokeInviteOf", { email: i.email })}>
                        {t("admin.revokeInvite")}
                      </Button>
                    }
                    title={t("admin.revokeInviteTitle", { email: i.email })}
                    description={t("admin.revokeInviteDescription")}
                    confirmLabel={t("admin.revokeInvite")}
                    cancelLabel={t("common.cancel")}
                    onConfirm={() => revoke.mutate(i)}
                  />
                </li>
              ))}
            </ul>
          ) : (
            <p className="text-sm text-muted-foreground">{t("admin.noInvites")}</p>
          ))}
      </Section>
    </div>
  );
}
