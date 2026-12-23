import { useMutation } from "@tanstack/react-query";
import { useState } from "react";
import { Button } from "@kipit-labs/kipitidy/button";
import { CopyField } from "@kipit-labs/kipitidy/copy-button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@kipit-labs/kipitidy/dialog";
import { FloatingTextarea } from "@kipit-labs/kipitidy/floating-textarea";

import type { Link } from "../api.js";
import { useAccounts } from "../context.js";
import { useErrorMessage, useErrorToast } from "../errors.js";
import { useApi, useAuthState } from "../state.js";
import { useT } from "../t.js";
import { MaxBanReason, type Account } from "../types.gen.js";

/** Asks before an admin action. */
export function Confirm(p: {
  open: boolean;
  onClose: () => void;
  title: string;
  description: string;
  confirm: string;
  pending: boolean;
  onConfirm: () => void;
  destructive?: boolean;
}) {
  const { t } = useT();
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
          <Button variant={p.destructive ? "destructive" : "default"} loading={p.pending} onClick={p.onConfirm}>
            {p.confirm}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

/** Bans someone with the reason they will see. */
export function BanDialog({ user, onClose, onBanned }: { user: Account; onClose: () => void; onBanned: () => void }) {
  const { t } = useT();
  const api = useApi();
  const errorMessage = useErrorMessage();
  const [reason, setReason] = useState("");
  const home = useAccounts().home?.name ?? t("admin.mfaProvider");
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
            <DialogTitle>{user.atProvider ? t("admin.banTitleHome", { name: user.name }) : t("admin.banTitle", { name: user.name })}</DialogTitle>
            <DialogDescription>{user.atProvider ? t("admin.banDescriptionHome", { home }) : t("admin.banDescription")}</DialogDescription>
          </DialogHeader>
          <FloatingTextarea
            label={t("admin.banReason")}
            required
            maxLength={MaxBanReason}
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
export function PasswordLinkDialog({ user, onClose }: { user: Account; onClose: () => void }) {
  const { t } = useT();
  const api = useApi();
  const toastError = useErrorToast();
  const state = useAuthState().data;
  const passwordsOff = state?.passwordsOff;
  // Someone with no email yet gives one with the link, which the admin hands them.
  const emailEnabled = state?.emailEnabled && !!user.email;
  const link = useMutation({ meta: { error: false }, mutationFn: () => api.passwordLink(user.id), onError: toastError(t("admin.linkFailed")) });
  // On a passkey-only server, the same link adds a passkey.
  const description = emailEnabled
    ? passwordsOff
      ? t("admin.linkEmailDescriptionPasskey")
      : t("admin.linkEmailDescription")
    : passwordsOff
      ? t("admin.linkDescriptionPasskey")
      : t("admin.linkDescription");
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{passwordsOff ? t("admin.linkTitlePasskey", { name: user.name }) : t("admin.linkTitle", { name: user.name })}</DialogTitle>
          <DialogDescription>{description}</DialogDescription>
        </DialogHeader>
        {link.data ? (
          <LinkResult link={link.data} email={user.email} />
        ) : (
          <DialogFooter>
            <Button loading={link.isPending} onClick={() => link.mutate()}>
              {emailEnabled ? t("admin.emailLink") : t("admin.makeLink")}
            </Button>
          </DialogFooter>
        )}
      </DialogContent>
    </Dialog>
  );
}

/** A link just made: shown once, since only its hash is kept; or only said sent, when it went by email alone. */
export function LinkResult({ link, email }: { link: Link; email: string }) {
  const { t } = useT();
  return (
    <div className="space-y-2">
      {link.link && <CopyField value={link.link} label={t("admin.copyLink")} />}
      <p role="status" className="text-sm wrap-anywhere text-muted-foreground">
        {!link.emailSent ? t("admin.linkShownOnce") : link.link ? t("admin.linkEmailed", { email }) : t("admin.linkSent", { email })}
      </p>
    </div>
  );
}
