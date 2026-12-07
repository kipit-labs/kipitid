import { useMutation } from "@tanstack/react-query";
import type { TFunction } from "i18next";
import { KeyRound } from "lucide-react";
import { useState } from "react";
import { Button } from "@kipit-labs/kipitidy/button";
import { CardContent } from "@kipit-labs/kipitidy/card";
import { FloatingInput } from "@kipit-labs/kipitidy/floating-input";

import type { Method } from "../api.js";
import { useErrorMessage, useErrorToast } from "../errors.js";
import { usePasskeyError } from "../passkeys.js";
import { useApi, useSignIn, useSignOut } from "../state.js";
import { useT } from "../t.js";
import type { Proof } from "../types.gen.js";
import { passkeyProof, passkeysSupported, type RequestOptions } from "../webauthn.js";
import { Shell } from "./shell.js";

export type ProofFormProps = {
  methods: Method[];
  /** Starts the passkey ceremony. */
  options: () => Promise<{ ceremony: string; options: RequestOptions }>;
  onProof: (p: Proof) => void;
  pending: boolean;
  error: unknown;
  submit: string;
};

/** Asks for a second factor: a code from the authenticator app (or a recovery code), or a passkey. */
export function ProofForm({ methods, options, onProof, pending, error, submit }: ProofFormProps) {
  const { t } = useT();
  const [value, setValue] = useState("");
  const errorMessage = useErrorMessage();
  const passkeyError = usePasskeyError();
  const passkey = useMutation({ meta: { error: false }, mutationFn: async () => passkeyProof(await options()), onSuccess: onProof });
  const message = error != null ? errorMessage(error) : passkeyError(passkey.error);
  const code = methods.includes("totp") || methods.includes("recovery");
  return (
    <form
      className="space-y-4"
      onSubmit={(e) => {
        e.preventDefault();
        onProof({ code: value });
        setValue("");
      }}
    >
      {code && (
        <FloatingInput
          // Proton Pass can take the field for a username, in French at least, unless both say otp.
          id="otp"
          name="otp"
          label={t("mfa.code")}
          description={methods.includes("totp") ? t("mfa.codeHint") : t("mfa.recoveryHint")}
          required
          autoFocus
          autoComplete="one-time-code"
          spellCheck={false}
          maxLength={19}
          value={value}
          onChange={(e) => setValue(e.target.value)}
          inputClassName="font-mono tracking-widest"
        />
      )}
      {message && (
        <p role="alert" className="text-sm text-destructive">
          {message}
        </p>
      )}
      {code && (
        <Button type="submit" size="lg" className="h-11 w-full rounded-xl" loading={pending}>
          {submit}
        </Button>
      )}
      {methods.includes("passkey") && passkeysSupported() && (
        <Button type="button" variant="outline" size="lg" className="h-11 w-full rounded-xl" loading={passkey.isPending} onClick={() => passkey.mutate()}>
          <KeyRound data-icon="inline-start" />
          {t("mfa.usePasskey")}
        </Button>
      )}
    </form>
  );
}

function subtitle(methods: Method[], t: TFunction) {
  if (methods.includes("totp")) return t("mfa.subtitle");
  if (methods.includes("passkey") && passkeysSupported()) return methods.includes("recovery") ? t("mfa.subtitlePasskeyRecovery") : t("mfa.subtitlePasskey");
  return methods.includes("recovery") ? t("mfa.subtitleRecovery") : t("mfa.subtitlePasskey");
}

/** The sign-in's second step, after a right password on an account with a second factor: methods are the state's
 * mfa. */
export function SecondStep({ methods }: { methods: Method[] }) {
  const { t } = useT();
  const api = useApi();
  const toastError = useErrorToast();
  const finish = useSignIn(api.finishSignIn);
  // Signing out drops the waiting sign-in too.
  const cancel = useSignOut(toastError());
  return (
    <Shell
      title={t("mfa.title")}
      subtitle={subtitle(methods, t)}
      footer={
        <button type="button" className="font-medium text-primary underline-offset-4 hover:underline" onClick={() => cancel.mutate()}>
          {t("mfa.otherAccount")}
        </button>
      }
    >
      <CardContent>
        <ProofForm
          methods={methods}
          options={api.secondStepOptions}
          onProof={(p) => finish.mutate(p)}
          pending={finish.isPending}
          error={finish.error}
          submit={t("auth.loginSubmit")}
        />
      </CardContent>
    </Shell>
  );
}

/** Signs in with a passkey alone, the browser offering the ones it holds for this site. */
export function PasskeySignIn() {
  const { t } = useT();
  const api = useApi();
  const passkeyError = usePasskeyError();
  const signIn = useSignIn(async () => api.passkeySignIn(await passkeyProof(await api.passkeySignInOptions())));
  if (!passkeysSupported()) return null;
  const message = passkeyError(signIn.error);
  return (
    <CardContent className="space-y-2">
      <Button variant="outline" size="lg" className="h-11 w-full rounded-xl" loading={signIn.isPending} onClick={() => signIn.mutate(undefined)}>
        <KeyRound data-icon="inline-start" />
        {t("mfa.signInPasskey")}
      </Button>
      {message && (
        <p role="alert" className="text-sm text-destructive">
          {message}
        </p>
      )}
    </CardContent>
  );
}
