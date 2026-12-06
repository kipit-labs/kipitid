import { useState } from "react";
import { CardContent } from "@kipit-labs/kipitidy/card";
import { FloatingInput } from "@kipit-labs/kipitidy/floating-input";
import { Loading } from "@kipit-labs/kipitidy/loading";

import { useAccounts, usePaths } from "../context.js";
import { useApi, useAuthState, useSignIn } from "../state.js";
import { useT } from "../t.js";
import { passkeysSupported } from "../webauthn.js";
import { useGoHome } from "./go-home.js";
import { ProviderButtons } from "./provider-buttons.js";
import { PasskeySignIn } from "./second-step.js";
import { Form, OrDivider, PasswordInput, Shell, Switch } from "./shell.js";

/** The sign-in page: email and password, a passkey, the providers; the ways the server turned off left out.
 * Straight on to the home provider when it is the only one (useGoHome). */
export function SignIn() {
  const { t } = useT();
  const api = useApi();
  const paths = usePaths();
  const { home } = useAccounts();
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const login = useSignIn(api.login);
  const { registrationOpen, passkeys, providers, passwordsOff, localOff } = useAuthState().data ?? {};
  const open = registrationOpen && !localOff;
  const others = (passkeys && !localOff && passkeysSupported()) || !!providers?.length || !!home;
  const leaving = useGoHome();
  if (leaving) return <Loading className="min-h-svh items-center" />;
  return (
    <Shell
      title={t("auth.loginTitle")}
      subtitle={localOff ? undefined : (passwordsOff ? t("auth.loginSubtitlePasskey") : t("auth.loginSubtitle"))}
      footer={open && <Switch question={t("auth.noAccount")} to={paths.register} link={t("auth.registerLink")} />}
    >
      {localOff ? null : passwordsOff ? (
        <CardContent className="text-right text-sm">
          <Switch to={paths.forgotPassword} link={t("auth.lostPasskeyLink")} />
        </CardContent>
      ) : (
        <Form onSubmit={() => login.mutate({ email, password })} pending={login.isPending} error={login.error} submit={t("auth.loginSubmit")}>
          <FloatingInput label={t("auth.email")} type="email" required autoFocus autoComplete="username" value={email} onChange={(e) => setEmail(e.target.value)} />
          <PasswordInput value={password} onChange={setPassword} />
          <p className="text-right text-sm">
            <Switch to={paths.forgotPassword} link={t("auth.forgotLink")} />
          </p>
        </Form>
      )}
      {!passwordsOff && !localOff && others && <OrDivider />}
      {passkeys && !localOff && <PasskeySignIn />}
      {/* Back here once signed in there, to the app's request if one is waiting (which says whether the provider must ask again). */}
      <ProviderButtons start={(id) => api.startExternal(id, { page: window.location.pathname + window.location.search })} />
    </Shell>
  );
}
