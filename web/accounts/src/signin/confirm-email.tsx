import { useMutation } from "@tanstack/react-query";
import { toast } from "sonner";

import { useGo, usePaths } from "../context.js";
import { useApi, useAuthState, useLinkToken, useSetMe } from "../state.js";
import { useT } from "../t.js";
import { useOff } from "./off.js";
import { SecondStep } from "./second-step.js";
import { Form, Shell, Switch } from "./shell.js";
import { SignIn } from "./sign-in.js";

/** Opens the link mailed to an account's new address: a click (not the page load) makes the change. Signed out, the
 * person signs in first, on this page: only the account that asked can use the link. */
export function ConfirmEmail() {
  const { t } = useT();
  const api = useApi();
  const go = useGo();
  const paths = usePaths();
  const setMe = useSetMe();
  // Before the sign-in, which this page outlives.
  const [token, forget] = useLinkToken();
  const { user, mfa } = useAuthState().data ?? {};
  const confirm = useMutation({
    meta: { error: false },
    mutationFn: () => api.confirmEmail(token),
    onSuccess: (me) => {
      forget();
      setMe(me);
      toast.success(t("account.emailChanged"));
      go(paths.home, { replace: true });
    },
  });
  const off = useOff((s) => s.localOff || s.atProvider);
  if (off) return off;
  if (!user) return mfa?.length ? <SecondStep methods={mfa} /> : <SignIn />;
  return (
    <Shell
      title={t("auth.confirmEmailTitle")}
      subtitle={t("auth.confirmEmailSubtitle", { email: user.email })}
      footer={<Switch to={paths.home} link={t("common.cancel")} />}
    >
      <Form onSubmit={() => confirm.mutate()} pending={confirm.isPending} error={confirm.error} submit={t("auth.confirmEmailSubmit")} />
    </Shell>
  );
}
