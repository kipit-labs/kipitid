import { useMutation, useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { CardContent } from "@kipit-labs/kipitidy/card";
import { FloatingInput } from "@kipit-labs/kipitidy/floating-input";
import { Loading } from "@kipit-labs/kipitidy/loading";

import { useGo, usePaths } from "../context.js";
import { codeOf, useErrorMessage } from "../errors.js";
import { ListState } from "../list-state.js";
import { useNewAccountPasskey, usePasskeyError } from "../passkeys.js";
import { useApi, useAuthState, useLinkToken, useSignIn } from "../state.js";
import { useT } from "../t.js";
import { ProviderButtons } from "./provider-buttons.js";
import { Form, OrDivider, PasswordInput, Shell, Switch, UsernameInput } from "./shell.js";
import { useOff } from "./off.js";

/** On a passkey-only server, a new account comes with a passkey made just before the request, instead of a password. */
function useNewAccount() {
  const off = !!useAuthState().data?.passwordsOff;
  const passkey = useNewAccountPasskey();
  const passkeyError = usePasskeyError();
  return {
    off,
    /** body, with the passkey made for it when passwords are off (label and name are how the device lists it). */
    credential: async <T extends object>(body: T, label: string, name: string) => (off ? { ...body, password: "", ...(await passkey(label, name)) } : body),
    /** What to say of a failure: a cancelled passkey prompt says nothing. */
    error: (err: unknown) => (off ? passkeyError(err) : err),
  };
}

/** Creates the first admin, who goes on to the admin pages: they ask for a second factor first (a passkey is one). */
export function Setup() {
  const { t } = useT();
  const api = useApi();
  const go = useGo();
  const paths = usePaths();
  const [f, setF] = useState({ setupToken: "", email: "", name: "", username: "", password: "" });
  const set = (k: keyof typeof f) => (v: string) => setF({ ...f, [k]: v });
  const account = useNewAccount();
  const setup = useSignIn(async (b: typeof f) => api.setup(await account.credential(b, b.email, b.name)));
  const off = useOff((s) => !s.setupRequired);
  if (off) return off;
  return (
    <Shell title={t("auth.setupTitle")} subtitle={account.off ? t("auth.setupSubtitlePasskey") : t("auth.setupSubtitle")}>
      <Form
        onSubmit={() => setup.mutate(f, { onSuccess: () => go(paths.admin, { replace: true }) })}
        pending={setup.isPending}
        error={account.error(setup.error)}
        submit={t("auth.setupSubmit")}
      >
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
        {!account.off && <PasswordInput isNew value={f.password} onChange={set("password")} />}
      </Form>
    </Shell>
  );
}

/** Sign-up for anyone, when the app's registration is open. A server sending email mails a link first: the account is
 * made when it is opened (VerifyEmail). */
export function Register() {
  const { t, i18n } = useT();
  const api = useApi();
  const go = useGo();
  const paths = usePaths();
  const [f, setF] = useState({ email: "", name: "", username: "", password: "" });
  const set = (k: keyof typeof f) => (v: string) => setF({ ...f, [k]: v });
  const emailEnabled = useAuthState().data?.emailEnabled;
  const account = useNewAccount();
  const register = useSignIn(async (b: typeof f) => api.register(await account.credential(b, b.email, b.name)));
  // The emailed sign-up makes the passkey when its link is opened.
  const signUp = useMutation({ meta: { error: false }, mutationFn: (b: typeof f) => api.signUp({ ...b, password: account.off ? "" : b.password, language: i18n.language }) });
  const sent = emailEnabled ? signUp : register;
  const login = <Switch question={t("auth.haveAccount")} to={paths.signIn} link={t("auth.loginLink")} />;
  const off = useOff((s) => !s.registrationOpen);
  if (off && !signUp.isSuccess) return off;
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
        onSubmit={() => (emailEnabled ? signUp.mutate(f) : register.mutate(f, { onSuccess: () => go(paths.home, { replace: true }) }))}
        pending={sent.isPending}
        error={account.error(sent.error)}
        submit={t("auth.registerSubmit")}
      >
        <FloatingInput label={t("auth.name")} autoFocus autoComplete="name" value={f.name} onChange={(e) => set("name")(e.target.value)} />
        <UsernameInput value={f.username} onChange={set("username")} />
        <FloatingInput label={t("auth.email")} type="email" required autoComplete="email" value={f.email} onChange={(e) => set("email")(e.target.value)} />
        {!account.off && <PasswordInput isNew value={f.password} onChange={set("password")} />}
      </Form>
    </Shell>
  );
}

/** Opens a sign-up's emailed link: a click (not the page load, which a mail scanner may do) makes the account, its
 * email verified, and signs in. */
export function VerifyEmail() {
  const { t } = useT();
  const api = useApi();
  const go = useGo();
  const paths = usePaths();
  const [token, forget] = useLinkToken();
  const account = useNewAccount();
  const verify = useSignIn(async () => api.verifySignUp(await account.credential({ token }, "", "")));
  // The server takes a sign-up link only while sign-up is open (a link sent before mail went off still works).
  const off = useOff((s) => s.localOff || !s.registrationOpen);
  if (off) return off;
  return (
    <Shell
      title={t("auth.verifyTitle")}
      subtitle={account.off ? t("auth.verifySubtitlePasskey") : t("auth.verifySubtitle")}
      footer={<Switch to={paths.signIn} link={t("auth.backToLogin")} />}
    >
      <Form
        onSubmit={() => verify.mutate(undefined, { onSuccess: () => (forget(), go(paths.home, { replace: true })) })}
        pending={verify.isPending}
        error={account.error(verify.error)}
        submit={t("auth.verifySubmit")}
      />
    </Shell>
  );
}

/** Joins by invite: the page says first whom the invite is for, or that its link no longer works. */
export function AcceptInvite() {
  const { t } = useT();
  const api = useApi();
  const go = useGo();
  const paths = usePaths();
  const message = useErrorMessage();
  const [token, forget] = useLinkToken();
  const [name, setName] = useState("");
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const account = useNewAccount();
  const accept = useSignIn(async ({ label, ...b }: { token: string; name: string; username: string; password: string; label: string }) =>
    api.acceptInvite(await account.credential(b, label, b.name)),
  );
  // Asked once, not again on focus; a wrong token counts against the network like a wrong password.
  const preview = useQuery({
    queryKey: ["invite", token],
    queryFn: () => api.previewInvite(token),
    enabled: token !== "",
    retry: false,
    staleTime: Infinity,
    refetchOnWindowFocus: false,
  });
  const providers = useAuthState().data?.providers ?? [];
  const back = <Switch to={paths.signIn} link={t("auth.backToLogin")} />;
  const off = useOff((s) => s.localOff);
  if (off) return off;
  const refused = ["invalid_invite", "email_taken"].includes(codeOf(preview.error) ?? "");
  if (!token || refused)
    return (
      <Shell title={t("auth.inviteBadTitle")} footer={back}>
        <CardContent>
          <p role="alert" className="text-sm">
            {token ? message(preview.error) : t("auth.inviteNoToken")}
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
    <Shell title={t("auth.inviteTitle")} subtitle={account.off ? t("auth.inviteSubtitlePasskey") : t("auth.inviteSubtitle")}>
      <Form
        onSubmit={() =>
          accept.mutate({ token, name, username, password, label: preview.data.email }, { onSuccess: () => (forget(), go(paths.home, { replace: true })) })
        }
        pending={accept.isPending}
        error={account.error(accept.error)}
        submit={t("auth.inviteSubmit")}
      >
        {/* For the password manager too, which saves the new password under it. */}
        <FloatingInput label={t("auth.email")} type="email" readOnly autoComplete="username" value={preview.data.email} />
        <FloatingInput label={t("auth.name")} autoFocus autoComplete="name" value={name} onChange={(e) => setName(e.target.value)} />
        <UsernameInput value={username} onChange={setUsername} />
        {!account.off && <PasswordInput isNew value={password} onChange={setPassword} />}
      </Form>
      {providers.length > 0 && <OrDivider />}
      <ProviderButtons withHome={false} start={(id) => api.startExternalInvite(id, { token, name, username })} />
    </Shell>
  );
}
