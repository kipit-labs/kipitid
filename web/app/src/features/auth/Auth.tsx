import { useMutation, useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { useNavigate } from "react-router";
import { CardContent } from "@kipit-labs/kipitidy/card";
import { FloatingInput } from "@kipit-labs/kipitidy/floating-input";
import { Loading } from "@kipit-labs/kipitidy/loading";

import { ListState } from "@/features/layout/ListState";
import { api, ApiError } from "@/lib/api";
import { authQuery, useLinkToken, useSignIn } from "@/lib/auth";
import { errorMessage } from "@/lib/errors";
import { passkeysSupported } from "@/lib/webauthn";

import { ProviderButtons } from "./ProviderButtons";
import { PasskeySignIn } from "./SecondStep";
import { Form, OrDivider, PasswordInput, Shell, Switch, UsernameInput } from "./Shell";

/** Creates the first admin, who goes on to the admin pages: they ask for a second factor first. */
export function Setup() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const [f, setF] = useState({ setupToken: "", email: "", name: "", username: "", password: "" });
  const set = (k: keyof typeof f) => (v: string) => setF({ ...f, [k]: v });
  const setup = useSignIn(api.setup);
  return (
    <Shell title={t("auth.setupTitle")} subtitle={t("auth.setupSubtitle")}>
      <Form onSubmit={() => setup.mutate(f, { onSuccess: () => navigate("/admin", { replace: true }) })} pending={setup.isPending} error={setup.error} submit={t("auth.setupSubmit")}>
        <FloatingInput
          label={t("auth.setupToken")}
          required
          autoFocus
          autoComplete="off"
          value={f.setupToken}
          onChange={(e) => set("setupToken")(e.target.value)}
        />
        <FloatingInput label={t("auth.name")} autoComplete="name" value={f.name} onChange={(e) => set("name")(e.target.value)} />
        <UsernameInput value={f.username} onChange={set("username")} />
        <FloatingInput label={t("auth.email")} type="email" required autoComplete="email" value={f.email} onChange={(e) => set("email")(e.target.value)} />
        <PasswordInput isNew value={f.password} onChange={set("password")} />
      </Form>
    </Shell>
  );
}

export function Login() {
  const { t } = useTranslation();
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const login = useSignIn(api.login);
  const { registrationOpen: open, passkeys, providers } = useQuery(authQuery).data ?? {};
  return (
    <Shell
      title={t("auth.loginTitle")}
      subtitle={t("auth.loginSubtitle")}
      footer={open && <Switch question={t("auth.noAccount")} to="/register" link={t("auth.registerLink")} />}
    >
      <Form onSubmit={() => login.mutate({ email, password })} pending={login.isPending} error={login.error} submit={t("auth.loginSubmit")}>
        <FloatingInput label={t("auth.email")} type="email" required autoFocus autoComplete="username" value={email} onChange={(e) => setEmail(e.target.value)} />
        <PasswordInput value={password} onChange={setPassword} />
        <p className="text-right text-sm">
          <Switch to="/forgot-password" link={t("auth.forgotLink")} />
        </p>
      </Form>
      {((passkeys && passkeysSupported()) || !!providers?.length) && <OrDivider />}
      {passkeys && <PasskeySignIn />}
      {/* Back here once signed in there, to the app's request if one is waiting (which says whether the provider must ask again). */}
      <ProviderButtons start={(id) => api.startExternal(id, { page: window.location.pathname + window.location.search })} />
    </Shell>
  );
}

/** Sign-up for anyone, when the hoster turned registration on. A server sending email mails a link first: the
 * account is made when it is opened (VerifyEmail). */
export function Register() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const [f, setF] = useState({ email: "", name: "", username: "", password: "" });
  const set = (k: keyof typeof f) => (v: string) => setF({ ...f, [k]: v });
  const emailEnabled = useQuery(authQuery).data?.emailEnabled;
  const register = useSignIn(api.register);
  const signUp = useMutation({ meta: { error: false }, mutationFn: api.signUp });
  const sent = emailEnabled ? signUp : register;
  const login = <Switch question={t("auth.haveAccount")} to="/" link={t("auth.loginLink")} />;
  if (signUp.isSuccess)
    return (
      <Shell title={t("auth.forgotSentTitle")} footer={login}>
        <CardContent>
          <p role="status" className="text-sm">
            {t("auth.signUpSent", { email: f.email })}
          </p>
        </CardContent>
      </Shell>
    );
  return (
    <Shell title={t("auth.registerTitle")} subtitle={t("auth.registerSubtitle")} footer={login}>
      <Form
        onSubmit={() => (emailEnabled ? signUp.mutate(f) : register.mutate(f, { onSuccess: () => navigate("/", { replace: true }) }))}
        pending={sent.isPending}
        error={sent.error}
        submit={t("auth.registerSubmit")}
      >
        <FloatingInput label={t("auth.name")} autoFocus autoComplete="name" value={f.name} onChange={(e) => set("name")(e.target.value)} />
        <UsernameInput value={f.username} onChange={set("username")} />
        <FloatingInput label={t("auth.email")} type="email" required autoComplete="email" value={f.email} onChange={(e) => set("email")(e.target.value)} />
        <PasswordInput isNew value={f.password} onChange={set("password")} />
      </Form>
    </Shell>
  );
}

/** Opens a sign-up's emailed link: a click (not the page load, which a mail scanner may do) makes the account, its
 * email verified, and signs in. */
export function VerifyEmail() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const [token, forget] = useLinkToken();
  const verify = useSignIn(api.verifySignUp);
  return (
    <Shell title={t("auth.verifyTitle")} subtitle={t("auth.verifySubtitle")} footer={<Switch to="/" link={t("auth.backToLogin")} />}>
      <Form onSubmit={() => verify.mutate(token, { onSuccess: () => (forget(), navigate("/", { replace: true })) })} pending={verify.isPending} error={verify.error} submit={t("auth.verifySubmit")} />
    </Shell>
  );
}

/** Joins by invite: the page says first whom the invite is for, or that its link no longer works. */
export function AcceptInvite() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const [token, forget] = useLinkToken();
  const [name, setName] = useState("");
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const accept = useSignIn(api.acceptInvite);
  // Asked once, not again on focus; a wrong token counts against the network like a wrong password.
  const preview = useQuery({
    queryKey: ["invite", token],
    queryFn: () => api.previewInvite(token),
    enabled: token !== "",
    retry: false,
    staleTime: Infinity,
    refetchOnWindowFocus: false,
  });
  const providers = useQuery(authQuery).data?.providers ?? [];
  const back = <Switch to="/" link={t("auth.backToLogin")} />;
  const refused = preview.error instanceof ApiError && (preview.error.code === "invalid_invite" || preview.error.code === "email_taken");
  if (!token || refused)
    return (
      <Shell title={t("auth.inviteBadTitle")} footer={back}>
        <CardContent>
          <p role="alert" className="text-sm">
            {token ? errorMessage(preview.error) : t("auth.inviteNoToken")}
          </p>
          <p className="mt-2 text-sm text-muted-foreground">{t("auth.inviteBadHint")}</p>
        </CardContent>
      </Shell>
    );
  if (!preview.isSuccess)
    return (
      <Shell title={t("auth.inviteTitle")} footer={back}>
        <CardContent>{preview.isPending ? <Loading className="py-6" /> : <ListState query={preview} />}</CardContent>
      </Shell>
    );
  return (
    <Shell title={t("auth.inviteTitle")} subtitle={t("auth.inviteSubtitle")}>
      <Form
        onSubmit={() => accept.mutate({ token, name, username, password }, { onSuccess: () => (forget(), navigate("/", { replace: true })) })}
        pending={accept.isPending}
        error={accept.error}
        submit={t("auth.inviteSubmit")}
      >
        {/* For the password manager too, which saves the new password under it. */}
        <FloatingInput label={t("auth.email")} type="email" readOnly autoComplete="username" value={preview.data.email} />
        <FloatingInput label={t("auth.name")} autoFocus autoComplete="name" value={name} onChange={(e) => setName(e.target.value)} />
        <UsernameInput value={username} onChange={setUsername} />
        <PasswordInput isNew value={password} onChange={setPassword} />
      </Form>
      {providers.length > 0 && <OrDivider />}
      <ProviderButtons start={(id) => api.startExternalInvite(id, { token, name, username })} />
    </Shell>
  );
}
