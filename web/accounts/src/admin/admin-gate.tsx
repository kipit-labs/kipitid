import type { ReactNode } from "react";
import { PageHeader } from "@kipit-labs/kipitidy/page-header";

import { SecondFactors } from "../account/second-factors.js";
import { StepUp } from "../account/step-up.js";
import { useAccounts } from "../context.js";
import { useMe, useStepUp } from "../state.js";
import { useT } from "../t.js";

/** Holds the admin pages (children) until the admin may use them: a second factor added, then passed within the last
 * minutes; an admin of the home provider's signs in there again when it asks. Check the person is an admin first. */
export function AdminGate({ children }: { children: ReactNode }) {
  const { t } = useT();
  const me = useMe();
  const { atProvider } = useAccounts();
  const stepUp = useStepUp();
  // The home provider's admins pass its second factor, never one of here.
  if (!me.mfa && !atProvider)
    return (
      <div className="max-w-2xl space-y-6">
        <PageHeader title={t("mfa.adminTitle")} description={t("mfa.adminDescription")} />
        <SecondFactors />
      </div>
    );
  if (stepUp)
    return (
      <div className="max-w-2xl space-y-6">
        <PageHeader title={t("admin.title")} />
        <StepUp description={t("mfa.stepUpDescription")} reason={stepUp} />
      </div>
    );
  return children;
}
