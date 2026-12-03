import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { useNavigate } from "react-router";
import { Shell } from "@kipit-labs/accounts";
import { Button } from "@kipit-labs/kipitidy/button";
import { CardContent } from "@kipit-labs/kipitidy/card";

import { api, ApiError } from "@/lib/api";
import { appSignOut, useMe } from "@/lib/auth";
import { errorMessage } from "@/lib/errors";

/** Posts the app's sign-out request back to kipitid, confirmed, and returns where kipitid sends the browser. */
async function confirmSignOut(search: string): Promise<string> {
  const form = new URLSearchParams(search);
  form.set("confirm", "1");
  const res = await fetch("/oidc/end_session", { method: "POST", body: form, credentials: "same-origin" });
  if (!res.ok) throw new ApiError(res.status, await res.text());
  return ((await res.json()) as { redirect: string }).redirect;
}

/** Where kipitid sends an app's sign-out with an expired ID token: only the user says whether to sign out. Opened
 * without an app's request, it signs out of kipitid on this browser. */
export function SignOut() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const qc = useQueryClient();
  const me = useMe();
  const fromApp = appSignOut(window.location.search);
  const signOut = useMutation({
    meta: { error: false },
    mutationFn: () => (fromApp ? confirmSignOut(window.location.search) : api.logout().then(() => "")),
    onSuccess: (to) => {
      if (to) return window.location.assign(to);
      void navigate("/", { replace: true });
      void qc.resetQueries();
    },
  });
  return (
    <Shell title={t("auth.signOutTitle")} subtitle={fromApp ? t("auth.signOutSubtitle") : t("auth.signOutHere", { email: me.email })}>
      <CardContent className="space-y-4">
        {signOut.error != null && (
          <p role="alert" className="text-sm text-destructive">
            {errorMessage(signOut.error)}
          </p>
        )}
        <Button size="lg" className="h-11 w-full rounded-xl" loading={signOut.isPending} onClick={() => signOut.mutate()}>
          {t("auth.signOutSubmit")}
        </Button>
        <Button size="lg" variant="outline" className="h-11 w-full rounded-xl" onClick={() => navigate("/", { replace: true })}>
          {t("auth.staySignedIn")}
        </Button>
      </CardContent>
    </Shell>
  );
}
