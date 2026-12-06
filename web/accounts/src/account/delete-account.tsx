import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Button } from "@kipit-labs/kipitidy/button";
import { DangerZone } from "@kipit-labs/kipitidy/danger-zone";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from "@kipit-labs/kipitidy/dialog";
import { FloatingInput } from "@kipit-labs/kipitidy/floating-input";

import { useAccounts } from "../context.js";
import { codeOf, useErrorMessage } from "../errors.js";
import { hold } from "../signin/hold.js";
import { useApi, useAtProvider, useHasPassword } from "../state.js";
import { useT } from "../t.js";
import { HomeSignInAgain } from "./step-up.js";

/**
 * Deletes the account, once the password is typed (or, with none, once confirmed at a provider). An account the home
 * provider signs in only leaves the app (the app's Repo.DeleteUser), so it says "leave": the account stays there.
 */
export function DeleteAccount() {
  const { t } = useT();
  const { home } = useAccounts();
  const leave = useAtProvider();
  const name = home?.name ?? "";
  return (
    <DangerZone
      title={leave ? t("account.leaveTitle") : t("account.deleteTitle")}
      description={leave ? t("account.leaveDescription", { name }) : t("account.deleteDescription")}
    >
      <Dialog>
        <DialogTrigger asChild>
          <Button variant="destructive">{leave ? t("account.leaveAccount") : t("account.deleteAccount")}</Button>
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
  const { t } = useT();
  const api = useApi();
  const qc = useQueryClient();
  const message = useErrorMessage();
  const [password, setPassword] = useState("");
  const hasPassword = useHasPassword();
  const { home } = useAccounts();
  const atProvider = useAtProvider();
  const remove = useMutation({
    meta: { error: false },
    // The home provider still has its session: going straight back there would make the account again.
    onMutate: () => hold("localStorage"),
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
        <DialogTitle>{atProvider ? t("account.leaveConfirmTitle") : t("account.deleteConfirmTitle")}</DialogTitle>
        <DialogDescription>
          {atProvider
            ? t("account.leaveConfirmHome", { name: home?.name ?? "" })
            : hasPassword
              ? t("account.deleteConfirmDescription")
              : t("account.deleteConfirmProvider")}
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
          description={remove.isError ? message(remove.error) : undefined}
        />
      ) : (
        remove.isError && (
          <p role="alert" className="text-sm text-destructive">
            {message(remove.error)}
          </p>
        )
      )}
      {codeOf(remove.error) === "reauth_required" && <HomeSignInAgain reason="reauth_required" />}
      <DialogFooter>
        <Button type="submit" variant="destructive" loading={remove.isPending}>
          {atProvider ? t("account.leaveForever") : t("account.deleteForever")}
        </Button>
      </DialogFooter>
    </form>
  );
}
