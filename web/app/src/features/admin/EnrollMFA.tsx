import { useTranslation } from "react-i18next";
import { PageHeader } from "@kipit-labs/kipitidy/page-header";

import { SecondFactors } from "@/features/account/Account";

/** An admin without a second factor: the admin pages wait for one. */
export function EnrollMFA() {
  const { t } = useTranslation();
  return (
    <div className="max-w-2xl space-y-6">
      <PageHeader title={t("mfa.adminTitle")} description={t("mfa.adminDescription")} />
      <SecondFactors />
    </div>
  );
}
