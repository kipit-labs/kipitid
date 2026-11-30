import { useMutation, useQuery } from "@tanstack/react-query";
import { KeyRound } from "lucide-react";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { useNavigate } from "react-router";
import { Button } from "@kipit-labs/kipitidy/button";
import { CardContent } from "@kipit-labs/kipitidy/card";
import { Dialog, DialogContent } from "@kipit-labs/kipitidy/dialog";
import { FloatingInput } from "@kipit-labs/kipitidy/floating-input";

import { RecoveryCodes } from "@/features/account/RecoveryCodes";
import { api, type User } from "@/lib/api";
import { authQuery, useLinkToken, useSignIn } from "@/lib/auth";
import { createPasskey, passkeyError, passkeysSupported } from "@/lib/webauthn";

import { Form, OrDivider, PasswordInput, Shell, Switch } from "./Shell";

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

/** Chooses a new password from a reset link, emailed or handed over by an admin, and signs in. Or, for whoever lost
 * their passkey, adds one instead. */
export function ResetPassword() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const [token, forget] = useLinkToken();
  const [password, setPassword] = useState("");
  const reset = useSignIn(api.resetPassword);
  const passkeys = useQuery(authQuery).data?.passkeys && passkeysSupported();
  const [needsCode, setNeedsCode] = useState<boolean>();
  const begin = useMutation({ meta: { error: false }, mutationFn: () => api.recoverOptions(token), onSuccess: (st) => setNeedsCode(st.code) });
  const done = () => (forget(), navigate("/", { replace: true }));
  if (needsCode !== undefined) return <RecoverWithPasskey token={token} needsCode={needsCode} onDone={done} />;
  return (
    <Shell title={t("auth.resetTitle")} subtitle={t("auth.resetSubtitle")} footer={<Switch to="/" link={t("auth.backToLogin")} />}>
      <Form onSubmit={() => reset.mutate({ token, password }, { onSuccess: done })} pending={reset.isPending} error={reset.error} submit={t("auth.resetSubmit")}>
        <PasswordInput isNew label={t("auth.newPassword")} value={password} onChange={setPassword} />
      </Form>
      {passkeys && (
        <>
          <OrDivider />
          <CardContent className="space-y-2">
            <Button variant="outline" size="lg" className="h-11 w-full rounded-xl" loading={begin.isPending} onClick={() => begin.mutate()}>
              <KeyRound data-icon="inline-start" />
              {t("auth.recoverInstead")}
            </Button>
            {begin.error && (
              <p role="alert" className="text-sm text-destructive">
                {passkeyError(begin.error)}
              </p>
            )}
          </CardContent>
        </>
      )}
    </Shell>
  );
}

/** Adds a passkey with the reset link, once the account's second factor passes with a code when it has one, and signs
 * in with it. Recovery codes it brought are shown before going on. */
function RecoverWithPasskey({ token, needsCode, onDone }: { token: string; needsCode: boolean; onDone: () => void }) {
  const { t } = useTranslation();
  const [name, setName] = useState("");
  const [code, setCode] = useState("");
  const [signedIn, setSignedIn] = useState<{ user: User; recoveryCodes?: string[] }>();
  const signIn = useSignIn((user: User) => Promise.resolve(user));
  const finish = (user: User) => signIn.mutate(user, { onSuccess: onDone });
  const recover = useMutation({
    meta: { error: false },
    mutationFn: async () => {
      const c = await api.recoverOptions(token);
      return api.recover({ token, code, name, ceremony: c.ceremony, credential: await createPasskey(c.options) });
    },
    onSuccess: (r) => (r.recoveryCodes ? setSignedIn(r) : finish(r.user)),
  });
  const message = passkeyError(recover.error);
  return (
    <Shell title={t("auth.recoverTitle")} subtitle={t(needsCode ? "auth.recoverSubtitleCode" : "auth.recoverSubtitle")} footer={<Switch to="/" link={t("auth.backToLogin")} />}>
      <Form onSubmit={() => recover.mutate()} pending={recover.isPending} error={null} submit={t("auth.recoverSubmit")}>
        <FloatingInput label={t("passkeys.name")} description={t("passkeys.nameHint")} required autoFocus maxLength={60} value={name} onChange={(e) => setName(e.target.value)} />
        {needsCode && (
          <FloatingInput
            label={t("mfa.code")}
            description={t("mfa.codeHint")}
            required
            autoComplete="one-time-code"
            autoCapitalize="none"
            value={code}
            onChange={(e) => setCode(e.target.value)}
          />
        )}
        {message && (
          <p role="alert" className="text-sm text-destructive">
            {message}
          </p>
        )}
      </Form>
      <Dialog open={!!signedIn} onOpenChange={(open) => !open && signedIn && finish(signedIn.user)}>
        <DialogContent className="sm:max-w-md">{signedIn?.recoveryCodes && <RecoveryCodes codes={signedIn.recoveryCodes} onDone={() => finish(signedIn.user)} />}</DialogContent>
      </Dialog>
    </Shell>
  );
}
