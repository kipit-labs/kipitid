import type { TFunction } from "i18next";
import { createContext, useContext } from "react";

import type { AuditKind } from "../types.gen.js";

/** What an event is about. */
export type AuditCategory = "signIn" | "failure" | "secondFactor" | "account" | "admin" | "invite" | "provider" | "app";

/** A kind of event as the audit log shows it; alarming when it is worth a look, as a failure or a ban is. */
export type AuditKindInfo = { kind: AuditKind; category: AuditCategory; label: string; alarming?: boolean };

/** The order the categories are listed in. */
export const auditCategories: readonly AuditCategory[] = ["signIn", "failure", "secondFactor", "account", "admin", "invite", "provider", "app"];

/** Each category's colour: a dot before the event. */
export const categoryDot: Record<AuditCategory, string> = {
  signIn: "bg-emerald-500",
  failure: "bg-red-500",
  secondFactor: "bg-violet-500",
  account: "bg-sky-500",
  admin: "bg-amber-500",
  invite: "bg-teal-500",
  provider: "bg-indigo-500",
  app: "bg-slate-400",
};

export function categoryLabel(c: AuditCategory, t: TFunction): string {
  return {
    signIn: t("audit.categories.signIn"),
    failure: t("audit.categories.failure"),
    secondFactor: t("audit.categories.secondFactor"),
    account: t("audit.categories.account"),
    admin: t("audit.categories.admin"),
    invite: t("audit.categories.invite"),
    provider: t("audit.categories.provider"),
    app: t("audit.categories.app"),
  }[c];
}

const moduleKinds = {
  signIn: ["sign_in", "sign_in_pending", "step_up", "session_revoked", "other_sessions_revoked", "sessions_revoked"],
  failure: ["sign_in_failed", "password_check_failed", "locked", "mfa_failed", "passkey_cloned", "external_refused"],
  secondFactor: ["totp_enabled", "totp_disabled", "recovery_code_used", "passkey_added", "passkey_recovered", "second_factors_removed", "passkey_renamed", "passkey_removed"],
  account: ["registered", "password_changed", "password_reset", "external_linked", "external_unlinked", "username_changed", "email_changed", "left_kipitid", "account_deleted"],
  admin: ["setup", "banned", "unbanned", "group_added", "group_removed", "password_link", "recovery_link"],
  invite: ["invite_created", "invite_opened", "invite_deleted", "invite_accepted"],
} as const;

/** The kinds of an app AI agents connect to. */
const agentKinds = ["agent_connected", "agent_disconnected", "agent_token_reused"] as const;

const alarming = new Set<AuditKind>([
  "sign_in_failed",
  "password_check_failed",
  "locked",
  "mfa_failed",
  "passkey_cloned",
  "external_refused",
  "banned",
  "agent_token_reused",
]);

/** The kinds the accounts module logs (accounts.AuditKinds); the agents' only where agents connect. */
export function moduleAuditKinds(t: TFunction, agents: boolean): AuditKindInfo[] {
  const groups = Object.entries({ ...moduleKinds, app: agents ? agentKinds : [] }) as [AuditCategory, readonly AuditKind[]][];
  return groups.flatMap(([category, kinds]) =>
    kinds.map((kind) => ({ kind, category, label: t(`audit.kinds.${kind}`), alarming: alarming.has(kind) })), // i18n-dynamic: audit.test.ts checks each
  );
}

export const AuditKindsContext = createContext<readonly AuditKindInfo[]>([]);

/** The app's kinds of event; info falls back to the kind's own name for one a newer server logs. */
export function useAuditKinds() {
  const kinds = useContext(AuditKindsContext);
  return {
    kinds,
    alarming: kinds.filter((k) => k.alarming).map((k) => k.kind),
    info: (kind: AuditKind): AuditKindInfo => kinds.find((k) => k.kind === kind) ?? { kind, category: "app", label: kind },
  };
}
