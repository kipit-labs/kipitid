import { LogIn } from "lucide-react";
import { Button } from "@kipit-labs/kipitidy/button";
import { Loading } from "@kipit-labs/kipitidy/loading";
import { Section } from "@kipit-labs/kipitidy/section";

import { useAccounts } from "../context.js";
import { useMFA, useStepUp } from "../state.js";
import { useT } from "../t.js";
import { Passkeys } from "./passkeys.js";
import { StepUp } from "./step-up.js";
import { AuthenticatorApp } from "./totp.js";

/** The second factors: the authenticator app and the passkeys. Once there is one, changing them asks for it again
 * when it was passed too long ago. */
export function SecondFactors() {
  const { t } = useT();
  const mfa = useMFA();
  const stepUp = useStepUp();
  if (!mfa.data) return <Loading className="py-4" />;
  return (
    <>
      {stepUp && <StepUp description={t("mfa.stepUpFactors")} reason={stepUp} />}
      <Passkeys state={mfa.data} />
      <AuthenticatorApp state={mfa.data} />
    </>
  );
}

/** For an account the home provider signs in: its password and second factors are there, not here. */
export function AtProvider() {
  const { t } = useT();
  const { home } = useAccounts();
  const name = home?.name ?? "";
  return (
    <Section title={t("account.atProviderTitle")} description={t("account.atProvider", { name })}>
      {home?.account && (
        <Button variant="outline" className="w-full" asChild>
          <a href={home.account}>
            <LogIn data-icon="inline-start" />
            <span className="truncate">{t("account.atProviderOpen", { name })}</span>
          </a>
        </Button>
      )}
    </Section>
  );
}
