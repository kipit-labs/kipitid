import { LogIn } from "lucide-react";
import { Button } from "@kipit-labs/kipitidy/button";
import { CardContent } from "@kipit-labs/kipitidy/card";

import { useAccounts } from "../context.js";
import { useErrorMessage } from "../errors.js";
import { useAuthState, useExternalError, useStartExternal } from "../state.js";
import { useT } from "../t.js";

/** A button per outside provider, each sending the browser to sign in there; start begins at the provider of id. The
 * home provider's, when the app has one and withHome, is a link to its sign-in, back to this page. Shows why the last one failed,
 * when it sent the browser back here. */
export function ProviderButtons({ start, withHome = true }: { start: (id: string) => Promise<{ url: string }>; withHome?: boolean }) {
  const { t } = useT();
  const { home: provider } = useAccounts();
  const home = withHome ? provider : undefined;
  const providers = useAuthState().data?.providers ?? [];
  const returned = useExternalError();
  const message = useErrorMessage();
  const go = useStartExternal(start);
  const error = go.error ?? returned;
  if (!providers.length && !home && !error) return null;
  return (
    <CardContent className="space-y-2">
      {home && (
        <Button variant="outline" size="lg" className="h-11 w-full rounded-xl" asChild>
          <a href={`${home.start}?next=${encodeURIComponent(window.location.pathname + window.location.search)}`}>
            <LogIn data-icon="inline-start" />
            <span className="truncate">{t("auth.continueWith", { name: home.name })}</span>
          </a>
        </Button>
      )}
      {providers.map((p) => (
        <Button key={p.id} variant="outline" size="lg" className="h-11 w-full rounded-xl" loading={go.isPending && go.variables === p.id} onClick={() => go.mutate(p.id)}>
          <LogIn data-icon="inline-start" />
          <span className="truncate">{t("auth.continueWith", { name: p.name })}</span>
        </Button>
      ))}
      {error && (
        <p role="alert" className="text-sm text-destructive">
          {message(error)}
        </p>
      )}
    </CardContent>
  );
}
