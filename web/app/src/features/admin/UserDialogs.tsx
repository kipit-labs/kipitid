import { useMutation, useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Button } from "@kipit-labs/kipitidy/button";
import { CopyField } from "@kipit-labs/kipitidy/copy-button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@kipit-labs/kipitidy/dialog";
import { FloatingTextarea } from "@kipit-labs/kipitidy/floating-textarea";

import { api, type Link, type User } from "@/lib/api";
import { authQuery } from "@/lib/auth";
import { errorMessage } from "@/lib/errors";

/** Asks before an admin action. */
export function Confirm(p: {
  open: boolean;
  onClose: () => void;
  title: string;
  description: string;
  confirm: string;
  pending: boolean;
  onConfirm: () => void;
}) {
  const { t } = useTranslation();
  return (
    <Dialog open={p.open} onOpenChange={(o) => !o && p.onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{p.title}</DialogTitle>
          <DialogDescription>{p.description}</DialogDescription>
        </DialogHeader>
        <DialogFooter>
          <Button variant="outline" onClick={p.onClose}>
            {t("common.cancel")}
          </Button>
          <Button loading={p.pending} onClick={p.onConfirm}>
            {p.confirm}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

/** Bans someone with the reason they will see. */
export function BanDialog({ user, onClose, onBanned }: { user: User; onClose: () => void; onBanned: () => void }) {
  const { t } = useTranslation();
  const [reason, setReason] = useState("");
  const ban = useMutation({ meta: { error: false }, mutationFn: () => api.ban(user.id, reason), onSuccess: onBanned });
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent>
        <form
          className="contents"
          onSubmit={(e) => {
            e.preventDefault();
            ban.mutate();
          }}
        >
          <DialogHeader>
            <DialogTitle>{t("admin.banTitle", { name: user.name })}</DialogTitle>
            <DialogDescription>{t("admin.banDescription")}</DialogDescription>
          </DialogHeader>
          <FloatingTextarea
            label={t("admin.banReason")}
            required
            maxLength={500}
            value={reason}
            onChange={(e) => setReason(e.target.value)}
            aria-invalid={ban.isError || undefined}
            description={ban.isError ? errorMessage(ban.error) : undefined}
          />
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              {t("common.cancel")}
            </Button>
            <Button type="submit" variant="destructive" loading={ban.isPending}>
              {t("admin.ban")}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

/** Makes a link where someone chooses a new password (or adds a passkey, on a passkey-only server): emailed to them when the server sends email, else to copy. */
export function PasswordLinkDialog({ user, onClose }: { user: User; onClose: () => void }) {
  const { t } = useTranslation();
  const { emailEnabled, passwordsOff } = useQuery(authQuery).data ?? {};
  const link = useMutation({ meta: { error: t("admin.linkFailed") }, mutationFn: () => api.passwordLink(user.id) });
  // On a passkey-only server, the same link adds a passkey.
  const off = passwordsOff ? "Passkey" : "";
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t(`admin.linkTitle${off}`, { name: user.name })}</DialogTitle>
          <DialogDescription>{t(`${emailEnabled ? "admin.linkEmailDescription" : "admin.linkDescription"}${off}`)}</DialogDescription>
        </DialogHeader>
        {link.data ? (
          <LinkResult link={link.data} email={user.email} />
        ) : (
          <DialogFooter>
            <Button loading={link.isPending} onClick={() => link.mutate()}>
              {t(emailEnabled ? "admin.emailLink" : "admin.makeLink")}
            </Button>
          </DialogFooter>
        )}
      </DialogContent>
    </Dialog>
  );
}

/** A link just made: shown once, since only its hash is kept; or only said sent, when it went by email alone. */
export function LinkResult({ link, email }: { link: Link; email: string }) {
  const { t } = useTranslation();
  return (
    <div className="space-y-2">
      {link.link && <CopyField value={link.link} label={t("admin.copyLink")} />}
      <p role="status" className="text-sm text-muted-foreground">
        {!link.emailSent ? t("admin.linkShownOnce") : link.link ? t("admin.linkEmailed", { email }) : t("admin.linkSent", { email })}
      </p>
    </div>
  );
}
