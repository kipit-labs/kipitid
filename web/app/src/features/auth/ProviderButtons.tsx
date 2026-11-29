import { useQuery } from "@tanstack/react-query";
import { LogIn } from "lucide-react";
import { useTranslation } from "react-i18next";
import { Button } from "@kipit-labs/kipitidy/button";
import { CardContent } from "@kipit-labs/kipitidy/card";

import type { ExternalStart } from "@/lib/api";
import { authQuery, useExternalError, useStartExternal } from "@/lib/auth";
import { errorMessage } from "@/lib/errors";

/** A button per external provider, each sending the browser to sign in there; start begins at the provider of id.
 * Shows why the last one failed, when it sent the browser back here. */
export function ProviderButtons({ start }: { start: (id: string) => Promise<ExternalStart> }) {
  const { t } = useTranslation();
  const providers = useQuery(authQuery).data?.providers ?? [];
  const returned = useExternalError();
  const go = useStartExternal(start);
  const error = go.error ?? returned;
  if (!providers.length && !error) return null;
  return (
    <CardContent className="space-y-2">
      {providers.map((p) => (
        <Button key={p.id} variant="outline" size="lg" className="h-11 w-full rounded-xl" loading={go.isPending && go.variables === p.id} onClick={() => go.mutate(p.id)}>
          <LogIn data-icon="inline-start" />
          {t("auth.continueWith", { name: p.name })}
        </Button>
      ))}
      {error && (
        <p role="alert" className="text-sm text-destructive">
          {errorMessage(error)}
        </p>
      )}
    </CardContent>
  );
}
