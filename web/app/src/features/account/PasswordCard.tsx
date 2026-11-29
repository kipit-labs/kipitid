import { useMutation } from "@tanstack/react-query";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { Button } from "@kipit-labs/kipitidy/button";
import { Section } from "@kipit-labs/kipitidy/section";

import { api } from "@/lib/api";
import { useHasPassword } from "@/lib/auth";
import { errorMessage } from "@/lib/errors";
import { PasswordInput } from "@/features/auth/Shell";

/** Changes the password with the current one; the other sessions are signed out. */
export function PasswordCard() {
  const { t } = useTranslation();
  const [currentPassword, setCurrent] = useState("");
  const [password, setPassword] = useState("");
  // None yet (an account a provider made): it sets one once confirmed at the provider.
  const hasPassword = useHasPassword();
  const change = useMutation({
    meta: { error: false },
    mutationFn: api.changePassword,
    onSuccess: () => {
      setCurrent("");
      setPassword("");
      toast.success(t("account.passwordChanged"));
    },
  });
  return (
    <Section title={t("account.password")} description={t("account.passwordDescription")}>
      <form
        className="space-y-4"
        onSubmit={(e) => {
          e.preventDefault();
          change.mutate({ currentPassword, password });
        }}
      >
        {hasPassword && <PasswordInput label={t("account.currentPassword")} value={currentPassword} onChange={setCurrent} />}
        <PasswordInput isNew label={t("auth.newPassword")} value={password} onChange={setPassword} />
        {change.isError && (
          <p role="alert" className="text-sm text-destructive">
            {errorMessage(change.error)}
          </p>
        )}
        <Button type="submit" loading={change.isPending}>
          {t("account.changePassword")}
        </Button>
      </form>
    </Section>
  );
}
