import { useMutation } from "@tanstack/react-query";
import { useState } from "react";
import { toast } from "sonner";
import { FloatingInput } from "@kipit-labs/kipitidy/floating-input";

import { useErrorMessage } from "../errors.js";
import { useApi, useMe, useSetMe } from "../state.js";
import { useT } from "../t.js";
import { ConfirmPassword } from "./confirm-password.js";
import { EditRow, Rows } from "./rows.js";

/** The address the person signs in with. A server sending email mails a link to the new one first, opened on the
 * ConfirmEmail page; the other changes it at once. */
export function EmailSection() {
  const { t } = useT();
  const me = useMe();
  const [sentTo, setSentTo] = useState("");
  return (
    <Rows>
      <EditRow
        label={t("auth.email")}
        value={me.email}
        hint={<span role="status">{sentTo && t("account.emailSent", { email: sentTo })}</span>}
        action={t("account.emailChange")}
      >
        {(close) => (
          <ChangeEmail
            onDone={(to) => {
              setSentTo(to);
              close();
            }}
          />
        )}
      </EditRow>
    </Rows>
  );
}

/** onDone gets the address a link went to, "" when the change is made. */
function ChangeEmail({ onDone }: { onDone: (sentTo: string) => void }) {
  const { t } = useT();
  const api = useApi();
  const setMe = useSetMe();
  const errorMessage = useErrorMessage();
  const [email, setEmail] = useState("");
  const change = useMutation({
    meta: { error: false },
    mutationFn: (password: string) => api.changeEmail({ email, password }),
    onSuccess: (res) => {
      if ("verify" in res) return onDone(email.trim());
      setMe(res);
      toast.success(t("account.emailChanged"));
      onDone("");
    },
  });
  return (
    <ConfirmPassword
      title={t("account.emailChange")}
      description={t("account.emailChangeDescription")}
      submit={t("account.emailChange")}
      pending={change.isPending}
      error={change.isError ? errorMessage(change.error) : null}
      onSubmit={(password) => change.mutate(password)}
    >
      <FloatingInput
        label={t("account.emailNew")}
        type="email"
        required
        autoFocus
        autoComplete="email"
        value={email}
        onChange={(e) => setEmail(e.target.value)}
      />
    </ConfirmPassword>
  );
}
