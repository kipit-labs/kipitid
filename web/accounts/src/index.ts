export { AccountsProvider } from "./provider.js";
export { defaultPaths, useAccounts, useGo, useLink, usePaths, type AccountsConfig, type AccountsPageParts, type AccountsPaths, type HomeProvider } from "./context.js";
export {
  accountsApi,
  ApiError,
  request,
  type AccountsApi,
  type AuthState,
  type Fetcher,
  type Link,
  type Method,
  type Profile,
  type ProviderButton,
  type SignedIn,
} from "./api.js";
export { codeOf, isHttpError, useErrorMessage, useErrorToast, type HttpError } from "./errors.js";
export {
  accountsKeys,
  externalError,
  forgetLinkToken,
  linkToken,
  noteSignedOut,
  noteStepUp,
  stepUpCodes,
  useApi,
  useAtKipitid,
  useAtProvider,
  useAuthState,
  useExternalError,
  useFinishSignIn,
  useHasPassword,
  useIdentities,
  useLinkToken,
  useMe,
  useMFA,
  useMFAChanged,
  useNewCodes,
  useSetMe,
  useSignIn,
  useSignOut,
  useStartExternal,
  useStepUp,
  useUpdateMe,
  type NewCodes,
  type StepUpReason,
} from "./state.js";
export { useFormat } from "./format-hooks.js";
export { describeUserAgent, type Device } from "./user-agent.js";
export { ListState } from "./list-state.js";
export { passkeysSupported } from "./webauthn.js";
// The signed-out pages.
export { Form, OrDivider, PasswordInput, Shell, Switch, UsernameInput } from "./signin/shell.js";
export { SignIn } from "./signin/sign-in.js";
export { PasskeySignIn, ProofForm, SecondStep, type ProofFormProps } from "./signin/second-step.js";
export { ProviderButtons } from "./signin/provider-buttons.js";
export { AcceptInvite, Register, Setup, VerifyEmail } from "./signin/new-account.js";
export { ConfirmEmail } from "./signin/confirm-email.js";
export { ForgotPassword, ResetPassword } from "./signin/password.js";
export { LinkAccount } from "./signin/link-account.js";
export { Unavailable } from "./signin/unavailable.js";
// The account page and its sections.
export { AccountPage, type AccountPageProps } from "./account/account-page.js";
export { ProfileSection, Setting } from "./account/profile.js";
export { UsernameSection } from "./account/username.js";
export { EmailSection } from "./account/email.js";
export { PasswordSection } from "./account/password.js";
export { AtProvider, SecondFactors } from "./account/second-factors.js";
export { Passkeys } from "./account/passkeys.js";
export { AuthenticatorApp } from "./account/totp.js";
export { NewRecoveryCodes, RecoveryCodes } from "./account/recovery-codes.js";
export { LinkedProviders } from "./account/linked-providers.js";
export { Agents } from "./account/agents.js";
export { ConnectAgent } from "./account/connect-agent.js";
export { Sessions } from "./account/sessions.js";
export { DeleteAccount } from "./account/delete-account.js";
export { HomeSignInAgain, StepUp } from "./account/step-up.js";
// The admin pages.
export { AdminGate } from "./admin/admin-gate.js";
export { Members } from "./admin/members.js";
export { Invites } from "./admin/invites.js";
export { AuditLog, type AuditLogProps } from "./admin/audit-log.js";
export type { AuditCategory, AuditKindInfo } from "./admin/audit-kinds.js";
export { isAdmin } from "./people.js";
export { accountsNamespace, accountsResources, languages } from "./i18n/index.js";
export type { Catalog } from "./i18n/en.js";
// The JSON of the account routes, generated from the Go structs.
export * from "./types.gen.js";
export {
  CodeConflict,
  CodeCrossOrigin,
  CodeInternal,
  CodeInvalid,
  CodeInvalidBody,
  CodeNotFound,
  CodeTooManyAttempts,
  type Body as ErrorBody,
  type Code as HttpCode,
} from "./http.gen.js";
