import { useMutation } from "@tanstack/react-query";
import { KeyRound } from "lucide-react";
import { useState } from "react";
import { Button } from "@kipit-labs/kipitidy/button";
import { CardContent } from "@kipit-labs/kipitidy/card";
import { FloatingInput } from "@kipit-labs/kipitidy/floating-input";

import { useGo, usePaths } from "../context.js";
import { codeOf } from "../errors.js";
import { usePasskeyError } from "../passkeys.js";
import { useApi, useAuthState, useLinkToken, useSignIn } from "../state.js";
import { useT } from "../t.js";
import { MaxPasskeyName } from "../types.gen.js";
import { createPasskey, passkeysSupported } from "../webauthn.js";
import { Form, OrDivider, PasswordInput, Shell, Switch } from "./shell.js";
import { useOff } from "./off.js";

/** Asks for a reset link by email; without email, says to ask an admin. */
export function ForgotPassword() {
  const { t } = useT();
  const api = useApi();
  const paths = usePaths();
  const { emailEnabled, passwordsOff } = useAuthState().data ?? {};
  const [email, setEmail] = useState("");
  const forgot = useMutation({ meta: { error: false }, mutationFn: api.forgotPassword });
  const back = <Switch to={paths.signIn} link={t("auth.backToLogin")} />;
  const off = useOff((s) => s.localOff);
  if (off) return off;
  if (!emailEnabled)
    return (
      <Shell title={passwordsOff ? t("auth.forgotTitlePasskey") : t("auth.forgotTitle")} footer={back}>
        <CardContent>
          <p className="text-sm">{passwordsOff ? t("auth.forgotNoEmailPasskey") : t("auth.forgotNoEmail")}</p>
        </CardContent>
      </Shell>
    );
  if (forgot.isSuccess)
    return (
      <Shell title={t("auth.forgotSentTitle")} footer={back}>
        <CardContent>
          <p role="status" className="text-sm">
            {passwordsOff ? t("auth.forgotSentPasskey", { email }) : t("auth.forgotSent", { email })}
          </p>
        </CardContent>
      </Shell>
    );
  return (
    <Shell
      title={passwordsOff ? t("auth.forgotTitlePasskey") : t("auth.forgotTitle")}
      subtitle={passwordsOff ? t("auth.forgotSubtitlePasskey") : t("auth.forgotSubtitle")}
      footer={back}
    >
      <Form onSubmit={() => forgot.mutate(email)} pending={forgot.isPending} error={forgot.error} submit={t("auth.forgotSubmit")}>
        <FloatingInput label={t("auth.email")} type="email" required autoFocus autoComplete="username" value={email} onChange={(e) => setEmail(e.target.value)} />
      </Form>
    </Shell>
  );
}

/** Chooses a new password from a reset link, emailed or handed over by an admin, and signs in. Or, for whoever lost
 * their passkey, adds one instead: the only way on a passkey-only server. Recovery links open here too. */
export function ResetPassword() {
  const { t } = useT();
  const api = useApi();
  const go = useGo();
  const paths = usePaths();
  const passkeyError = usePasskeyError();
  const [token, forget] = useLinkToken();
  const [password, setPassword] = useState("");
  const [email, setEmail] = useState("");
  // Someone the app knew only through its home provider has no email here: their link says so, else (the page
  // reloaded, which drops it) the server does.
  const [needsEmail, setNeedsEmail] = useState(() => new URLSearchParams(window.location.hash.slice(1)).has("email"));
  const reset = useSignIn(api.resetPassword);
  const { passkeys: on, passwordsOff } = useAuthState().data ?? {};
  const passkeys = on && passkeysSupported();
  const [start, setStart] = useState<{ code: boolean; email?: boolean }>();
  const begin = useMutation({ meta: { error: false }, mutationFn: () => api.recoverOptions(token), onSuccess: setStart });
  const done = () => (forget(), go(paths.home, { replace: true }));
  const off = useOff((s) => s.localOff);
  if (off) return off;
  if (start) return <RecoverWithPasskey token={token} needsCode={start.code} needsEmail={!!start.email} onDone={done} />;
  return (
    <Shell
      title={passwordsOff ? t("auth.recoverTitle") : t("auth.resetTitle")}
      subtitle={passwordsOff ? t("auth.resetSubtitlePasskey") : t("auth.resetSubtitle")}
      footer={<Switch to={paths.signIn} link={t("auth.backToLogin")} />}
    >
      {!passwordsOff && (
        <Form
          onSubmit={() =>
            reset.mutate(
              { token, password, ...(needsEmail && { email }) },
              { onSuccess: done, onError: (err) => codeOf(err) === "email_required" && setNeedsEmail(true) },
            )
          }
          pending={reset.isPending}
          error={reset.error}
          submit={t("auth.resetSubmit")}
        >
          {needsEmail && <EmailInput value={email} onChange={setEmail} />}
          <PasswordInput isNew label={t("auth.newPassword")} value={password} onChange={setPassword} />
        </Form>
      )}
      {passkeys && (
        <>
          {!passwordsOff && <OrDivider />}
          <CardContent className="space-y-2">
            <Button variant={passwordsOff ? "default" : "outline"} size="lg" className="h-11 w-full rounded-xl" loading={begin.isPending} onClick={() => begin.mutate()}>
              <KeyRound data-icon="inline-start" />
              {passwordsOff ? t("auth.recoverStart") : needsEmail ? t("auth.passkeyInstead") : t("auth.recoverInstead")}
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

/** The email of someone whose account has none yet. */
function EmailInput({ value, onChange }: { value: string; onChange: (v: string) => void }) {
  const { t } = useT();
  return <FloatingInput label={t("auth.email")} description={t("auth.emailHint")} type="email" required autoFocus autoComplete="email" value={value} onChange={(e) => onChange(e.target.value)} />;
}

/** Adds a passkey with the reset link, once the account's second factor passes with a code when it has one, and signs
 * in with it (the recovery codes it brought are shown first, by NewRecoveryCodes). */
function RecoverWithPasskey({ token, needsCode, needsEmail, onDone }: { token: string; needsCode: boolean; needsEmail: boolean; onDone: () => void }) {
  const { t } = useT();
  const api = useApi();
  const paths = usePaths();
  const passkeyError = usePasskeyError();
  const [name, setName] = useState("");
  const [code, setCode] = useState("");
  const [email, setEmail] = useState("");
  const recover = useSignIn(async () => {
    const c = await api.recoverOptions(token);
    return api.recover({ token, code, ...(needsEmail && { email }), name, ceremony: c.ceremony, credential: await createPasskey(c.options) });
  });
  const message = passkeyError(recover.error);
  return (
    <Shell
      title={t("auth.recoverTitle")}
      subtitle={needsCode ? t("auth.recoverSubtitleCode") : t("auth.recoverSubtitle")}
      footer={<Switch to={paths.signIn} link={t("auth.backToLogin")} />}
    >
      <Form onSubmit={() => recover.mutate(undefined, { onSuccess: onDone })} pending={recover.isPending} error={null} submit={t("auth.recoverSubmit")}>
        {needsEmail && <EmailInput value={email} onChange={setEmail} />}
        <FloatingInput
          label={t("passkeys.name")}
          description={t("passkeys.nameHint")}
          required
          autoFocus={!needsEmail}
          maxLength={MaxPasskeyName}
          value={name}
          onChange={(e) => setName(e.target.value)}
        />
        {needsCode && (
          <FloatingInput
            id="otp"
            name="otp"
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
    </Shell>
  );
}
