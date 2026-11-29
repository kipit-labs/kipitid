import { useTranslation } from "react-i18next";
import { Section } from "@kipit-labs/kipitidy/section";

import { SecondFactors } from "@/features/account/Account";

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
