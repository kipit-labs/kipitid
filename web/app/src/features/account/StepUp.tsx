import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { LogIn } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Button } from "@kipit-labs/kipitidy/button";
import { Loading } from "@kipit-labs/kipitidy/loading";
import { Section } from "@kipit-labs/kipitidy/section";

import { api, type Method } from "@/lib/api";
import { identitiesQuery, mfaQuery, stepUpQuery, useStartExternal } from "@/lib/auth";
import { errorMessage } from "@/lib/errors";
import { ProofForm } from "@/features/auth/SecondStep";

/** Asks for the second factor again: admin actions, and changes to the second factors, need one passed within the
 * last minutes. description says which. An account without a password confirms it's them at one of its providers
 * instead of typing it. */
export function StepUp({ description }: { description: string }) {
  const { t } = useTranslation();
  const qc = useQueryClient();
  const mfa = useQuery(mfaQuery);
  const ids = useQuery(identitiesQuery);
  const stepUp = useMutation({
    meta: { error: false },
    mutationFn: api.stepUp,
    onSuccess: () => {
      qc.setQueryData(stepUpQuery.queryKey, false);
      void qc.invalidateQueries({ queryKey: ["admin"] });
    },
  });
  const confirm = useStartExternal(api.confirm);
  const methods: Method[] = [];
  if (mfa.data?.totp) methods.push("totp");
  if (mfa.data?.passkeys.length) methods.push("passkey");
  const providers = ids.data?.password === false ? ids.data.identities.filter((i) => i.providerId) : [];
  return (
    <Section title={t("mfa.stepUpTitle")} description={methods.length ? description : t("external.confirmDescription")}>
      {mfa.isPending || ids.isPending ? (
        <Loading className="py-4" />
      ) : (
        <>
          {methods.length > 0 && (
            <ProofForm
              methods={methods}
              options={api.stepUpOptions}
              onProof={(p) => stepUp.mutate(p)}
              pending={stepUp.isPending}
              error={stepUp.error}
              submit={t("mfa.confirm")}
            />
          )}
          {providers.map((i) => (
            <Button
              key={i.id}
              variant="outline"
              className="w-full"
              loading={confirm.isPending && confirm.variables === i.providerId}
              onClick={() => confirm.mutate(i.providerId!)}
            >
              <LogIn data-icon="inline-start" />
              {t("external.confirmWith", { name: i.provider })}
            </Button>
          ))}
          {confirm.isError && (
            <p role="alert" className="text-sm text-destructive">
              {errorMessage(confirm.error)}
            </p>
          )}
        </>
      )}
    </Section>
  );
}
