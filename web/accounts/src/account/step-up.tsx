import { useMutation, useQueryClient } from "@tanstack/react-query";
import { LogIn } from "lucide-react";
import { Button } from "@kipit-labs/kipitidy/button";
import { Loading } from "@kipit-labs/kipitidy/loading";
import { Section } from "@kipit-labs/kipitidy/section";

import type { AuthState, Method } from "../api.js";
import { useAccounts } from "../context.js";
import { useErrorMessage } from "../errors.js";
import { ProofForm } from "../signin/second-step.js";
import { accountsKeys, useApi, useIdentities, useMFA, useStartExternal, type StepUpReason } from "../state.js";
import { useT } from "../t.js";
import { useGrouped } from "./grouped.js";

/** Asks for the second factor again: admin actions, and changes to the second factors, need one passed within the
 * last minutes. description says which. An account without a password confirms it's them at one of its providers
 * instead of typing it; one of the home provider's signs in there again. */
export function StepUp({ description, reason }: { description: string; reason?: StepUpReason }) {
  const { home } = useAccounts();
  if (home && (reason === "reauth_required" || reason === "provider_mfa_required")) return <HomeSignInAgain reason={reason} />;
  return <ConfirmItsYou description={description} />;
}

function ConfirmItsYou({ description }: { description: string }) {
  const { t } = useT();
  const grouped = useGrouped();
  const api = useApi();
  const qc = useQueryClient();
  const message = useErrorMessage();
  const mfa = useMFA();
  const ids = useIdentities(useAccounts().providers !== false);
  const stepUp = useMutation({
    meta: { error: false },
    mutationFn: api.stepUp,
    onSuccess: () => {
      qc.setQueryData(accountsKeys.stepUp, false);
      // Passed: the state's adminAccess said otherwise until now.
      qc.setQueryData(accountsKeys.state, (old?: AuthState) => old && { ...old, adminAccess: undefined });
      void qc.invalidateQueries({ queryKey: accountsKeys.state });
      void qc.invalidateQueries({ queryKey: accountsKeys.admin });
    },
  });
  const confirm = useStartExternal(api.confirm);
  const methods: Method[] = [];
  if (mfa.data?.totp) methods.push("totp");
  if (mfa.data?.totp && mfa.data.recoveryCodes > 0) methods.push("recovery");
  if (mfa.data?.passkeys.length) methods.push("passkey");
  const providers = ids.data?.password === false ? ids.data.identities.filter((i) => i.providerId) : [];
  return (
    <Section plain={grouped} title={t("mfa.stepUpTitle")} description={methods.length ? description : t("external.confirmDescription")}>
      {mfa.isPending || (ids.isPending && ids.fetchStatus !== "idle") ? (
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
              <span className="truncate">{t("external.confirmWith", { name: i.provider })}</span>
            </Button>
          ))}
          {confirm.isError && (
            <p role="alert" className="text-sm text-destructive">
              {message(confirm.error)}
            </p>
          )}
        </>
      )}
    </Section>
  );
}

/** The home provider's admin past its window (reauth_required), or without its second factor (provider_mfa_required):
 * a sign-in there again, asked to prompt for the credentials, back to this page. */
export function HomeSignInAgain({ reason }: { reason: "reauth_required" | "provider_mfa_required" }) {
  const { t } = useT();
  const { home } = useAccounts();
  const grouped = useGrouped();
  if (!home) return null;
  const next = encodeURIComponent(window.location.pathname + window.location.search);
  return (
    <Section plain={grouped} title={t("mfa.stepUpTitle")} description={reason === "reauth_required" ? t("mfa.homeReauth", { name: home.name }) : t("mfa.homeMFA", { name: home.name })}>
      <Button variant="outline" className="w-full" asChild>
        <a href={`${home.start}?prompt=login&next=${next}`}>
          <LogIn data-icon="inline-start" />
          <span className="truncate">{t("mfa.homeSignIn", { name: home.name })}</span>
        </a>
      </Button>
    </Section>
  );
}
