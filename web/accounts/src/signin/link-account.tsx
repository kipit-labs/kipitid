import { useMutation, useQuery } from "@tanstack/react-query";
import { KeyRound } from "lucide-react";
import { useState } from "react";
import { Button } from "@kipit-labs/kipitidy/button";
import { CardContent } from "@kipit-labs/kipitidy/card";
import { Loading } from "@kipit-labs/kipitidy/loading";

import { useAccounts, useGo, useLink, usePaths } from "../context.js";
import { codeOf } from "../errors.js";
import { usePasskeyError } from "../passkeys.js";
import { useApi, useAuthState, useSignIn } from "../state.js";
import { useT } from "../t.js";
import { passkeyProof, passkeysSupported } from "../webauthn.js";
import { Form, PasswordInput, Shell } from "./shell.js";

/**
 * The home provider's sign-in has the email of an account made here (link_required): the person proves it is theirs
 * with its password or a passkey before the two are linked, or chooses not to. The provider doesn't verify emails:
 * the email alone proves nothing. The app's page for the client module's LinkPath.
 */
export function LinkAccount() {
  const { t } = useT();
  const api = useApi();
  const go = useGo();
  const paths = usePaths();
  const passkeyError = usePasskeyError();
  const provider = useAccounts().home?.name ?? "";
  const { passwordsOff } = useAuthState().data ?? {};
  const pending = useQuery({ queryKey: ["auth", "link"], queryFn: api.pendingLink, retry: false, staleTime: Infinity });
  const [password, setPassword] = useState("");
  const home = () => go(paths.home, { replace: true });
  const link = useSignIn(api.linkHome);
  const passkey = useSignIn(async () => api.linkHomeWithPasskey(await passkeyProof(await api.linkHomeOptions())));
  const cancel = useMutation({ meta: { error: false }, mutationFn: api.dropLink, onSettled: () => go(paths.signIn, { replace: true }) });
  const signIn = useLink(paths.signIn);

  if (pending.isPending) return <Loading className="min-h-svh items-center" />;
  if (!pending.data)
    return (
      <Shell title={t("auth.linkExpiredTitle")} subtitle={t("errors.link_expired")}>
        <CardContent>
          <Button asChild size="lg" className="h-11 w-full rounded-xl">
            <a {...signIn}>{t("auth.loginSubmit")}</a>
          </Button>
        </CardContent>
      </Shell>
    );

  // The account's own passkey, not the state's: local login off, the state has none but linking with one is open.
  const { email, passkey: hasPasskey } = pending.data;
  const wrong = codeOf(link.error) === "invalid_credentials";
  const busy = link.isPending || passkey.isPending || cancel.isPending;
  const passkeyMessage = passkeyError(passkey.error);
  return (
    <Shell title={t("auth.linkTitle")} subtitle={t("auth.linkSubtitle", { email, provider })}>
      {!passwordsOff && (
        <Form onSubmit={() => link.mutate(password, { onSuccess: home })} pending={link.isPending} error={wrong ? t("auth.linkWrongPassword") : link.error} submit={t("auth.linkSubmit")}>
          {/* Lets password managers fill in this account's password. */}
          <input type="email" autoComplete="username" value={email} readOnly hidden />
          <PasswordInput value={password} onChange={setPassword} />
        </Form>
      )}
      <CardContent className="space-y-3">
        {hasPasskey && passkeysSupported() && (
          <>
            <Button
              variant={passwordsOff ? "default" : "outline"}
              size="lg"
              className="h-11 w-full rounded-xl"
              loading={passkey.isPending}
              disabled={busy}
              onClick={() => passkey.mutate(undefined, { onSuccess: home })}
            >
              <KeyRound data-icon="inline-start" />
              {t("auth.linkPasskey")}
            </Button>
            {passkeyMessage && (
              <p role="alert" className="text-sm text-destructive">
                {passkeyMessage}
              </p>
            )}
          </>
        )}
        <Button variant="ghost" className="w-full" disabled={busy} onClick={() => cancel.mutate()}>
          {t("auth.linkCancel")}
        </Button>
      </CardContent>
    </Shell>
  );
}
