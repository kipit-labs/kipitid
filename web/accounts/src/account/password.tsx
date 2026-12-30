import { useMutation } from "@tanstack/react-query";
import { useState } from "react";
import { toast } from "sonner";
import { Button } from "@kipit-labs/kipitidy/button";
import { DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@kipit-labs/kipitidy/dialog";

import { useErrorMessage } from "../errors.js";
import { PasswordInput } from "../signin/shell.js";
import { useApi, useHasPassword } from "../state.js";
import { useT } from "../t.js";
import { EditRow, Rows } from "./rows.js";

/** Changes the password with the current one; the other sessions are signed out. */
export function PasswordSection() {
  const { t } = useT();
  return (
    <Rows>
      <EditRow label={t("account.password")} value={useHasPassword() && <span aria-hidden>••••••••</span>} action={t("account.changePassword")}>
        {(close) => <ChangePassword onDone={close} />}
      </EditRow>
    </Rows>
  );
}

function ChangePassword({ onDone }: { onDone: () => void }) {
  const { t } = useT();
  const api = useApi();
  const errorMessage = useErrorMessage();
  const [currentPassword, setCurrent] = useState("");
  const [password, setPassword] = useState("");
  // None yet (an account a provider made): it sets one once confirmed at the provider.
  const hasPassword = useHasPassword();
  const change = useMutation({
    meta: { error: false },
    mutationFn: api.changePassword,
    onSuccess: () => {
      toast.success(t("account.passwordChanged"));
      onDone();
    },
  });
  return (
    <form
      className="contents"
      onSubmit={(e) => {
        e.preventDefault();
        change.mutate({ currentPassword, password });
      }}
    >
      <DialogHeader>
        <DialogTitle>{t("account.changePassword")}</DialogTitle>
        <DialogDescription>{t("account.passwordDescription")}</DialogDescription>
      </DialogHeader>
      {hasPassword && <PasswordInput label={t("account.currentPassword")} value={currentPassword} onChange={setCurrent} />}
      <PasswordInput isNew label={t("auth.newPassword")} value={password} onChange={setPassword} />
      {change.isError && (
        <p role="alert" className="text-sm text-destructive">
          {errorMessage(change.error)}
        </p>
      )}
      <DialogFooter>
        <Button type="submit" loading={change.isPending}>
          {t("account.changePassword")}
        </Button>
      </DialogFooter>
    </form>
  );
}
