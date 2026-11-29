import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { Loading } from "@kipit-labs/kipitidy/loading";
import { Section } from "@kipit-labs/kipitidy/section";

import { api, type Method } from "@/lib/api";
import { mfaQuery, stepUpQuery } from "@/lib/auth";
import { SecondFactors } from "@/features/account/Account";
import { ProofForm } from "@/features/auth/SecondStep";

/** An admin without a second factor: the admin pages wait for one. */
export function EnrollMFA() {
  const { t } = useTranslation();
  return (
    <div className="space-y-4">
      <Section title={t("mfa.adminTitle")} description={t("mfa.adminDescription")} />
      <SecondFactors />
    </div>
  );
}

/** Asks the admin for their second factor again: admin actions need one passed within the last minutes. */
export function StepUp() {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const mfa = useQuery(mfaQuery);
  const stepUp = useMutation({
    meta: { error: false },
    mutationFn: api.stepUp,
    onSuccess: () => {
      qc.setQueryData(stepUpQuery.queryKey, false);
      void qc.invalidateQueries({ queryKey: ["admin"] });
    },
  });
  const methods: Method[] = [];
  if (mfa.data?.totp) methods.push("totp");
  if (mfa.data?.passkeys.length) methods.push("passkey");
  return (
    <Section title={t("mfa.stepUpTitle")} description={t("mfa.stepUpDescription")}>
      {mfa.isPending ? (
        <Loading className="py-4" />
      ) : (
        <ProofForm
          methods={methods}
          options={api.stepUpOptions}
          onProof={(p) => stepUp.mutate(p)}
          pending={stepUp.isPending}
          error={stepUp.error}
          submit={t("mfa.confirm")}
        />
      )}
    </Section>
  );
}
