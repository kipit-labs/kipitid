import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { Button } from "@kipit-labs/kipitidy/button";
import { CheckboxField } from "@kipit-labs/kipitidy/checkbox-field";
import { ConfirmDialog } from "@kipit-labs/kipitidy/confirm-dialog";
import { Input } from "@kipit-labs/kipitidy/input";
import { PageHeader } from "@kipit-labs/kipitidy/page-header";
import { Section } from "@kipit-labs/kipitidy/section";

import { api, type Invite, type Link } from "@/lib/api";
import { authQuery } from "@/lib/auth";
import { errorMessage } from "@/lib/errors";
import { formatDateTime, formatRelative } from "@/lib/format";

import { ListState } from "@/features/layout/ListState";
import { LinkResult } from "./UserDialogs";

const invitesKey = ["admin", "invites"];

/** Invites someone by email: a link valid 7 days, copied to them or emailed. */
export function AdminInvites() {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const emailEnabled = !!useQuery(authQuery).data?.emailEnabled;
  const [email, setEmail] = useState("");
  const [send, setSend] = useState(emailEnabled);
  const [made, setMade] = useState<(Link & { email: string }) | null>(null);
  const invites = useQuery({ queryKey: invitesKey, queryFn: api.invites });
  // Who invited: the list of people has their names.
  const people = useQuery({ queryKey: ["admin", "users"], queryFn: api.users });
  const inviter = (id: string) => people.data?.find((u) => u.id === id)?.name;
  const create = useMutation({
    meta: { error: false },
    mutationFn: () => api.createInvite(email, send),
    onSuccess: (inv) => {
      setMade(inv);
      setEmail("");
      void qc.invalidateQueries({ queryKey: invitesKey });
    },
  });
  const revoke = useMutation({
    meta: { error: t("admin.saveFailed") },
    mutationFn: (i: Invite) => api.deleteInvite(i.id),
    onSuccess: (_, i) => {
      toast.success(t("admin.inviteRevoked"));
      // Its link no longer works.
      setMade((m) => (m?.email === i.email ? null : m));
      void qc.invalidateQueries({ queryKey: invitesKey });
    },
  });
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
                    <p className="truncate text-xs text-muted-foreground md:text-sm" title={formatDateTime(i.createdAt)}>
                      {inviter(i.createdBy)
                        ? t("admin.invitedBy", { name: inviter(i.createdBy), when: formatRelative(i.createdAt) })
                        : t("admin.invitedWhen", { when: formatRelative(i.createdAt) })}
                    </p>
                    <p className="text-xs text-muted-foreground md:text-sm">{t("admin.expires", { date: formatDateTime(i.expiresAt) })}</p>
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
