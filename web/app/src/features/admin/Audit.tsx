import { useTranslation } from "react-i18next";
import { useLocation } from "react-router";
import { AuditLog, type AuditKindInfo } from "@kipit-labs/accounts";

/** The kinds kipitid logs besides the accounts module's (domain.AuditKinds), by what they are about. */
const kinds = {
  failure: ["token_refused", "provision_refused"],
  admin: ["group_created", "group_deleted", "branding_changed", "picture_removed"],
  provider: ["provider_added", "provider_removed", "provider_sign_in_off", "provider_sign_in_on"],
  app: ["app_signed_out", "key_rotated", "consent_granted", "consent_revoked", "app_refused", "client_created", "client_updated", "client_secret_rotated", "client_deleted", "refresh_reused"],
} as const;

export function AdminAudit() {
  const { t } = useTranslation();
  const { search } = useLocation();
  const own = (Object.keys(kinds) as (keyof typeof kinds)[]).flatMap((category) =>
    kinds[category].map((kind): AuditKindInfo => ({ kind, category, label: t(`audit.kinds.${kind}`), alarming: category === "failure" })),
  );
  return <AuditLog search={search} kinds={own} />;
}
