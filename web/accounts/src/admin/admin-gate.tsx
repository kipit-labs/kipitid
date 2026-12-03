import type { ReactNode } from "react";
import { PageHeader } from "@kipit-labs/kipitidy/page-header";

import { SecondFactors } from "../account/second-factors.js";
import { StepUp } from "../account/step-up.js";
import { stepUpCodes, useAuthState, useStepUp, type StepUpReason } from "../state.js";
import { useT } from "../t.js";

/** Holds the admin pages (children) until the server lets this session act as admin (State.adminAccess, what
 * AdminAccess answers): a second factor added here, then passed within the last minutes; for an admin of the home
 * provider's, a sign-in there again. A refused admin request says so too (useStepUp). Check the person is an admin
 * first. */
export function AdminGate({ children }: { children: ReactNode }) {
  const { t } = useT();
  const access = useAuthState().data?.adminAccess;
  const refused = useStepUp();
  if (access === "mfa_setup_required")
    return (
      <div className="max-w-2xl space-y-6">
        <PageHeader title={t("mfa.adminTitle")} description={t("mfa.adminDescription")} />
        <SecondFactors />
      </div>
    );
  const stepUp = refused || (stepUpCodes.includes(access as StepUpReason) ? (access as StepUpReason) : false);
  if (stepUp)
    return (
      <div className="max-w-2xl space-y-6">
        <PageHeader title={t("admin.title")} />
        <StepUp description={t("mfa.stepUpDescription")} reason={stepUp} />
      </div>
    );
  return children;
}
