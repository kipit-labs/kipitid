import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { Button } from "@kipit-labs/kipitidy/button";
import { CheckboxField } from "@kipit-labs/kipitidy/checkbox-field";
import { ConfirmDialog } from "@kipit-labs/kipitidy/confirm-dialog";
import { FloatingInput } from "@kipit-labs/kipitidy/floating-input";
import { Loading } from "@kipit-labs/kipitidy/loading";
import { Section } from "@kipit-labs/kipitidy/section";

import { api, type Invite, type Link } from "@/lib/api";
import { authQuery } from "@/lib/auth";
import { errorMessage } from "@/lib/errors";
import { formatDateTime } from "@/lib/format";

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
    onSuccess: () => {
      toast.success(t("admin.inviteRevoked"));
      void qc.invalidateQueries({ queryKey: invitesKey });
    },
  });
  return (
    <div className="space-y-4">
      <Section title={t("admin.inviteTitle")} description={t("admin.inviteDescription")}>
        <form
          className="space-y-4"
          onSubmit={(e) => {
            e.preventDefault();
            create.mutate();
          }}
        >
          <FloatingInput label={t("auth.email")} type="email" required autoComplete="off" value={email} onChange={(e) => setEmail(e.target.value)} />
          {emailEnabled && <CheckboxField label={t("admin.sendInvite")} checked={send} onCheckedChange={setSend} />}
          {create.isError && (
            <p role="alert" className="text-sm text-destructive">
              {errorMessage(create.error)}
            </p>
          )}
          <Button type="submit" loading={create.isPending}>
            {t("admin.invite")}
          </Button>
        </form>
        {made && <LinkResult link={made} email={made.email} />}
      </Section>
      <Section title={t("admin.pendingInvites")}>
        {invites.isPending ? (
          <Loading className="py-4" />
        ) : invites.data?.length ? (
          <ul aria-label={t("admin.pendingInvites")} className="divide-y">
            {invites.data.map((i) => (
              <li key={i.id} className="flex items-center gap-2 py-2 first:pt-0 last:pb-0">
                <div className="min-w-0 flex-1">
                  <p className="truncate text-sm font-medium">{i.email}</p>
                  <p className="text-xs text-muted-foreground">{t("admin.expires", { date: formatDateTime(i.expiresAt) })}</p>
                </div>
                <ConfirmDialog
                  trigger={
                    <Button size="sm" variant="ghost" aria-label={t("admin.revokeInviteOf", { email: i.email })}>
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
        )}
      </Section>
    </div>
  );
}
