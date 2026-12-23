import { useMutation } from "@tanstack/react-query";
import { useState } from "react";
import { toast } from "sonner";
import { Button } from "@kipit-labs/kipitidy/button";
import { Dialog, DialogContent, DialogTrigger } from "@kipit-labs/kipitidy/dialog";
import { FloatingInput } from "@kipit-labs/kipitidy/floating-input";
import { Section } from "@kipit-labs/kipitidy/section";

import { useErrorMessage } from "../errors.js";
import { useApi, useSetMe } from "../state.js";
import { useT } from "../t.js";
import { ConfirmPassword } from "./confirm-password.js";

/** Changes the address the person signs in with. A server sending email mails a link to the new one first, opened on
 * the ConfirmEmail page; the other changes it at once. */
export function EmailSection() {
  const { t } = useT();
  const [open, setOpen] = useState(false);
  const [sentTo, setSentTo] = useState("");
  return (
    <Section
      title={t("auth.email")}
      description={t("account.emailDescription")}
      actions={
        <Dialog open={open} onOpenChange={setOpen}>
          <DialogTrigger asChild>
            <Button size="sm" variant="outline">
              {t("account.emailChange")}
            </Button>
          </DialogTrigger>
          <DialogContent className="sm:max-w-md">
            {/* Unmounts when closed: the password doesn't stay. */}
            <ChangeEmail
              onDone={(to) => {
                setSentTo(to);
                setOpen(false);
              }}
            />
          </DialogContent>
        </Dialog>
      }
    >
      <p role="status" className="text-sm wrap-anywhere empty:hidden">
        {sentTo && t("account.emailSent", { email: sentTo })}
      </p>
    </Section>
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
