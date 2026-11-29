import { useMutation } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { useNavigate } from "react-router";
import { Button } from "@kipit-labs/kipitidy/button";
import { CardContent } from "@kipit-labs/kipitidy/card";

import { ApiError } from "@/lib/api";
import { errorMessage } from "@/lib/errors";

import { Shell } from "./Shell";

/** Posts the app's sign-out request back to kipitid, confirmed, and returns where kipitid sends the browser. */
async function confirmSignOut(search: string): Promise<string> {
  const form = new URLSearchParams(search);
  form.set("confirm", "1");
  const res = await fetch("/oidc/end_session", { method: "POST", body: form, credentials: "same-origin" });
  if (!res.ok) throw new ApiError(res.status, await res.text());
  return ((await res.json()) as { redirect: string }).redirect;
}

/** Where kipitid sends an app's sign-out with an expired ID token: only the user says whether to sign out. */
export function SignOut() {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const signOut = useMutation({
    meta: { error: false },
    mutationFn: () => confirmSignOut(window.location.search),
    onSuccess: (to) => window.location.assign(to),
  });
  return (
    <Shell title={t("auth.signOutTitle")} subtitle={t("auth.signOutSubtitle")}>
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
