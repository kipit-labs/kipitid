import { useMutation, useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { useNavigate, useSearchParams } from "react-router";
import { CardContent } from "@kipit-labs/kipitidy/card";
import { FloatingInput } from "@kipit-labs/kipitidy/floating-input";

import { api } from "@/lib/api";
import { authQuery, useSignIn } from "@/lib/auth";

import { Form, PasswordInput, Shell, Switch } from "./Shell";

/** Asks for a reset link by email; without email, says to ask an admin. */
export function ForgotPassword() {
  const { t } = useTranslation();
  const emailEnabled = useQuery(authQuery).data?.emailEnabled;
  const [email, setEmail] = useState("");
  const forgot = useMutation({ meta: { error: false }, mutationFn: api.forgotPassword });
  const back = <Switch to="/" link={t("auth.backToLogin")} />;
  if (!emailEnabled)
    return (
      <Shell title={t("auth.forgotTitle")} footer={back}>
        <CardContent>
          <p className="text-sm">{t("auth.forgotNoEmail")}</p>
        </CardContent>
      </Shell>
    );
  if (forgot.isSuccess)
    return (
      <Shell title={t("auth.forgotSentTitle")} footer={back}>
        <CardContent>
          <p role="status" className="text-sm">
            {t("auth.forgotSent", { email })}
          </p>
        </CardContent>
      </Shell>
    );
  return (
    <Shell title={t("auth.forgotTitle")} subtitle={t("auth.forgotSubtitle")} footer={back}>
      <Form onSubmit={() => forgot.mutate(email)} pending={forgot.isPending} error={forgot.error} submit={t("auth.forgotSubmit")}>
        <FloatingInput label={t("auth.email")} type="email" required autoFocus autoComplete="username" value={email} onChange={(e) => setEmail(e.target.value)} />
      </Form>
    </Shell>
  );
}

/** Chooses a new password from a reset link, emailed or handed over by an admin, and signs in. */
export function ResetPassword() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const [params] = useSearchParams();
  const [password, setPassword] = useState("");
  const reset = useSignIn(api.resetPassword);
  return (
    <Shell title={t("auth.resetTitle")} subtitle={t("auth.resetSubtitle")} footer={<Switch to="/" link={t("auth.backToLogin")} />}>
      <Form
        onSubmit={() => reset.mutate({ token: params.get("token") ?? "", password }, { onSuccess: () => navigate("/", { replace: true }) })}
        pending={reset.isPending}
        error={reset.error}
        submit={t("auth.resetSubmit")}
      >
        <PasswordInput isNew label={t("auth.newPassword")} value={password} onChange={setPassword} />
      </Form>
    </Shell>
  );
}
