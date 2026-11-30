import { useMutation, useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { Button } from "@kipit-labs/kipitidy/button";
import { Loading } from "@kipit-labs/kipitidy/loading";
import { PageHeader } from "@kipit-labs/kipitidy/page-header";

import { api, type Method } from "@/lib/api";
import { mfaQuery, pendingAuthRequest, useMe } from "@/lib/auth";
import { screenQuery } from "@/lib/oidc";
import { SecondFactors } from "@/features/account/Account";

import { ProofForm } from "./SecondStep";
import { Shell } from "./Shell";

/** Where kipitid sends a sign-in to an app that takes only second factors (mfa) from a session without one: it asks
 * for one, or for one to be set up first, then goes back through kipitid to the app. */
export function AppSecondFactor() {
  const { t } = useTranslation();
  const me = useMe();
  const id = pendingAuthRequest() ?? "";
  const resume = () => window.location.assign(`/oidc/login?id=${encodeURIComponent(id)}`);
  // Setting one up passes it too; the page stays until the recovery codes are put away, then the person goes on.
  const [enrolling] = useState(!me.mfa);
  const app = useQuery(screenQuery(id)).data?.app ?? "";
  const mfa = useQuery(mfaQuery);
  const stepUp = useMutation({ meta: { error: false }, mutationFn: api.stepUp, onSuccess: resume });
  if (enrolling)
    return (
      <div className="mx-auto max-w-2xl space-y-6 p-4">
        <PageHeader title={t("mfa.appTitle", { app })} description={t("mfa.appSetUp", { app })} />
        <SecondFactors />
        <Button size="lg" className="h-11 w-full rounded-xl" disabled={!me.mfa} onClick={resume}>
          {t("mfa.appContinue", { app })}
        </Button>
      </div>
    );
  const methods: Method[] = [];
  if (mfa.data?.totp) methods.push("totp");
  if (mfa.data?.passkeys.length) methods.push("passkey");
  return (
    <Shell title={t("mfa.appTitle", { app })} subtitle={t("mfa.appStepUp", { app })}>
      {mfa.isPending ? (
        <Loading className="py-4" />
      ) : (
        <ProofForm methods={methods} options={api.stepUpOptions} onProof={(p) => stepUp.mutate(p)} pending={stepUp.isPending} error={stepUp.error} submit={t("mfa.confirm")} />
      )}
    </Shell>
  );
}
