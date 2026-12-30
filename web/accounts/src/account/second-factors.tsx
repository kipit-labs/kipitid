import { Loading } from "@kipit-labs/kipitidy/loading";

import { useAccounts } from "../context.js";
import { useMFA, useStepUp } from "../state.js";
import { useT } from "../t.js";
import { Passkeys } from "./passkeys.js";
import { HomeAccount } from "./profile.js";
import { Rows } from "./rows.js";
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
    <Rows>
      {stepUp && <StepUp description={t("mfa.stepUpFactors")} reason={stepUp} />}
      <Passkeys state={mfa.data} />
      <AuthenticatorApp state={mfa.data} />
    </Rows>
  );
}

/** For an account the home provider signs in: its password and second factors are there, not here. */
export function AtProvider() {
  const { t } = useT();
  const { home } = useAccounts();
  return (
    <Rows title={t("account.atProviderTitle")}>
      <HomeAccount text={t("account.atProvider", { name: home?.name ?? "" })} />
    </Rows>
  );
}
