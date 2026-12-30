import { LogIn } from "lucide-react";
import { Button } from "@kipit-labs/kipitidy/button";
import { CardContent } from "@kipit-labs/kipitidy/card";

import { useAccounts, usePaths } from "../context.js";
import { useAuthState } from "../state.js";
import { useT } from "../t.js";
import { Shell, Switch } from "./shell.js";

/** A signed-out page the server turned off: says so, with the home provider's sign-in when there is one. */
export function Unavailable() {
  const { t } = useT();
  const { home } = useAccounts();
  const paths = usePaths();
  const localOff = useAuthState().data?.localOff;
  return (
    <Shell title={t("auth.unavailableTitle")} footer={!localOff && <Switch to={paths.signIn} link={t("auth.backToLogin")} />}>
      <CardContent className="space-y-4">
        <p className="text-sm">{t("auth.unavailable")}</p>
        {home && (
          <Button variant="outline" size="lg" className="h-11 w-full rounded-xl" asChild>
            <a href={`${home.start}?next=${encodeURIComponent(paths.home)}`}>
              <LogIn data-icon="inline-start" />
              <span className="truncate">{t("auth.continueWith", { name: home.name })}</span>
            </a>
          </Button>
        )}
      </CardContent>
    </Shell>
  );
}
