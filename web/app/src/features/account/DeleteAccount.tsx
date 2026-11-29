import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Button } from "@kipit-labs/kipitidy/button";
import { DangerZone } from "@kipit-labs/kipitidy/danger-zone";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from "@kipit-labs/kipitidy/dialog";
import { FloatingInput } from "@kipit-labs/kipitidy/floating-input";

import { api } from "@/lib/api";
import { useHasPassword } from "@/lib/auth";
import { errorMessage } from "@/lib/errors";

/** Deletes the account, once the password is typed (or, with none, once confirmed at a provider). */
export function DeleteAccount() {
  const { t } = useTranslation();
  return (
    <DangerZone title={t("account.deleteTitle")} description={t("account.deleteDescription")}>
      <Dialog>
        <DialogTrigger asChild>
          <Button variant="destructive">{t("account.deleteAccount")}</Button>
        </DialogTrigger>
        <DialogContent>
          {/* Unmounts when closed: the password doesn't stay. */}
          <DeleteForm />
        </DialogContent>
      </Dialog>
    </DangerZone>
  );
}

function DeleteForm() {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const [password, setPassword] = useState("");
  const hasPassword = useHasPassword();
  const remove = useMutation({
    meta: { error: false },
    mutationFn: () => api.deleteMe(password),
    // Back to sign-in, as on sign-out.
    onSuccess: () => qc.resetQueries(),
  });
  return (
    <form
      className="contents"
      onSubmit={(e) => {
        e.preventDefault();
        remove.mutate();
      }}
    >
      <DialogHeader>
        <DialogTitle>{t("account.deleteConfirmTitle")}</DialogTitle>
        <DialogDescription>
          {t(hasPassword ? "account.deleteConfirmDescription" : "account.deleteConfirmProvider")}
        </DialogDescription>
      </DialogHeader>
      {hasPassword ? (
        <FloatingInput
          label={t("auth.password")}
          type="password"
          autoComplete="current-password"
          required
          autoFocus
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          aria-invalid={remove.isError || undefined}
          description={remove.isError ? errorMessage(remove.error) : undefined}
        />
      ) : (
        remove.isError && (
          <p role="alert" className="text-sm text-destructive">
            {errorMessage(remove.error)}
          </p>
        )
      )}
      <DialogFooter>
        <Button type="submit" variant="destructive" loading={remove.isPending}>
          {t("account.deleteForever")}
        </Button>
      </DialogFooter>
    </form>
  );
}
