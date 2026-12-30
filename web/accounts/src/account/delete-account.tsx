import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Button } from "@kipit-labs/kipitidy/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from "@kipit-labs/kipitidy/dialog";
import { FloatingInput } from "@kipit-labs/kipitidy/floating-input";

import { useAccounts } from "../context.js";
import { codeOf, useErrorMessage } from "../errors.js";
import { hold } from "../signin/hold.js";
import { useApi, useAtKipitid, useAtProvider, useHasPassword } from "../state.js";
import { useT } from "../t.js";
import { HomeSignInAgain } from "./step-up.js";

/**
 * Deletes the account, once the password is typed (or, with none, once confirmed at a provider). An account the home
 * provider signs in only leaves the app (the app's Repo.DeleteUser), so it says "leave": the account stays there, and
 * with kipitid the profile and the friends too (leaveKeepsKipitid, after the app's own words).
 */
export function DeleteAccount() {
  const { t } = useT();
  const { home } = useAccounts();
  const leave = useAtProvider();
  const keeps = useAtKipitid() ? ` ${t("account.leaveKeepsKipitid")}` : "";
  const name = home?.name ?? "";
  return (
    <section aria-label={leave ? t("account.leaveTitle") : t("account.deleteTitle")} className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2 px-5">
      <p className="min-w-0 flex-1 basis-60 text-sm text-muted-foreground">{leave ? t("account.leaveDescription", { name }) + keeps : t("account.deleteDescription")}</p>
      <Dialog>
        <DialogTrigger asChild>
          <Button variant="destructive">{leave ? t("account.leaveAccount") : t("account.deleteAccount")}</Button>
        </DialogTrigger>
        <DialogContent>
          {/* Unmounts when closed: the password doesn't stay. */}
          <DeleteForm />
        </DialogContent>
      </Dialog>
    </section>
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
  const keeps = useAtKipitid() ? ` ${t("account.leaveKeepsKipitid")}` : "";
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
            ? t("account.leaveConfirmHome", { name: home?.name ?? "" }) + keeps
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
