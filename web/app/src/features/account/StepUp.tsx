import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { Loading } from "@kipit-labs/kipitidy/loading";
import { Section } from "@kipit-labs/kipitidy/section";

import { api, type Method } from "@/lib/api";
import { mfaQuery, stepUpQuery } from "@/lib/auth";
import { ProofForm } from "@/features/auth/SecondStep";

/** Asks for the second factor again: admin actions, and changes to the second factors, need one passed within the
 * last minutes. description says which. */
export function StepUp({ description }: { description: string }) {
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
    <Section title={t("mfa.stepUpTitle")} description={description}>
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
