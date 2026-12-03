import { isHttpError, useErrorMessage } from "./errors.js";
import { useApi } from "./state.js";
import { useT } from "./t.js";
import { describeUserAgent } from "./user-agent.js";
import { createPasskey, isCancelled } from "./webauthn.js";

/** What went wrong with a passkey: the server's error, or the browser's (none when the user cancelled). */
export function usePasskeyError() {
  const { t } = useT();
  const message = useErrorMessage();
  return (err: unknown): string | null => {
    if (err == null || isCancelled(err)) return null;
    return isHttpError(err) ? message(err) : t("mfa.passkeyFailed");
  };
}

/** Makes a passkey for the account the request it goes with makes (setup, sign-up, an invite), named after this
 * device; label is how the device lists it. */
export function useNewAccountPasskey() {
  const api = useApi();
  const { t } = useT();
  return async (label: string, name: string) => {
    const c = await api.newAccountOptions({ label, name });
    return { ceremony: c.ceremony, passkeyName: describeUserAgent(navigator.userAgent, t).label, credential: await createPasskey(c.options) };
  };
}
