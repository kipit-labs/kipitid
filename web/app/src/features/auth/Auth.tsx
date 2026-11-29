import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { useNavigate } from "react-router";
import { FloatingInput } from "@kipit-labs/kipitidy/floating-input";

import { api } from "@/lib/api";
import { authQuery, signInAgain, useLinkToken, useSignIn } from "@/lib/auth";

import { ProviderButtons } from "./ProviderButtons";
import { PasskeySignIn } from "./SecondStep";
import { Form, PasswordInput, Shell, Switch } from "./Shell";

/** Creates the first admin, who goes on to the admin pages: they ask for a second factor first. */
export function Setup() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const [f, setF] = useState({ setupToken: "", email: "", name: "", password: "" });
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
  const { registrationOpen: open, passkeys } = useQuery(authQuery).data ?? {};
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
      {passkeys && <PasskeySignIn />}
      {/* Back here once signed in there, to the app's request if one is waiting; fresh when the app asks for a new sign-in. */}
      <ProviderButtons start={(id) => api.startExternal(id, { page: window.location.pathname + window.location.search, fresh: signInAgain() })} />
    </Shell>
  );
}

/** Sign-up for anyone, when the hoster turned registration on. */
export function Register() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const [f, setF] = useState({ email: "", name: "", password: "" });
  const set = (k: keyof typeof f) => (v: string) => setF({ ...f, [k]: v });
  const register = useSignIn(api.register);
  return (
    <Shell title={t("auth.registerTitle")} subtitle={t("auth.registerSubtitle")} footer={<Switch question={t("auth.haveAccount")} to="/" link={t("auth.loginLink")} />}>
      <Form
        onSubmit={() => register.mutate(f, { onSuccess: () => navigate("/", { replace: true }) })}
        pending={register.isPending}
        error={register.error}
        submit={t("auth.registerSubmit")}
      >
        <FloatingInput label={t("auth.name")} autoFocus autoComplete="name" value={f.name} onChange={(e) => set("name")(e.target.value)} />
        <FloatingInput label={t("auth.email")} type="email" required autoComplete="email" value={f.email} onChange={(e) => set("email")(e.target.value)} />
        <PasswordInput isNew value={f.password} onChange={set("password")} />
      </Form>
    </Shell>
  );
}

export function AcceptInvite() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const token = useLinkToken();
  const [name, setName] = useState("");
  const [password, setPassword] = useState("");
  const accept = useSignIn(api.acceptInvite);
  return (
    <Shell title={t("auth.inviteTitle")} subtitle={t("auth.inviteSubtitle")}>
      <Form
        onSubmit={() => accept.mutate({ token, name, password }, { onSuccess: () => navigate("/", { replace: true }) })}
        pending={accept.isPending}
        error={accept.error}
        submit={t("auth.inviteSubmit")}
      >
        <FloatingInput label={t("auth.name")} autoFocus autoComplete="name" value={name} onChange={(e) => setName(e.target.value)} />
        <PasswordInput isNew value={password} onChange={setPassword} />
      </Form>
      <ProviderButtons start={(id) => api.startExternalInvite(id, { token, name })} />
    </Shell>
  );
}
