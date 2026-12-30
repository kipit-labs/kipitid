import { LogIn } from "lucide-react";
import { useState, type ReactNode } from "react";
import { Button } from "@kipit-labs/kipitidy/button";
import { FloatingInput } from "@kipit-labs/kipitidy/floating-input";
import { PersonAvatar } from "@kipit-labs/kipitidy/person-avatar";
import { Section } from "@kipit-labs/kipitidy/section";
import { Segmented, SegmentedItem } from "@kipit-labs/kipitidy/segmented";

import { useAccounts } from "../context.js";
import { useErrorToast } from "../errors.js";
import { useAtKipitid, useMe, useUpdateMe } from "../state.js";
import { languages } from "../i18n/index.js";
import { useT } from "../t.js";

/** The person's name and language, saved as they change (PATCH /api/me), or to read alone when kipitid keeps them, with
 * the way there; the app's own fields under them (children), saved with useUpdateMe. */
export function ProfileSection({ children }: { children?: ReactNode }) {
  const { t } = useT();
  const me = useMe();
  const atKipitid = useAtKipitid();
  const { picture } = useAccounts();
  return (
    <Section
      title={
        <span className="flex items-center gap-3">
          <PersonAvatar person={me} src={picture?.(me)} className="size-10" />
          {t("account.profile")}
        </span>
      }
      description={<span className="wrap-anywhere">{me.email}</span>}
    >
      {atKipitid ? <KipitidProfile /> : <ProfileFields />}
      {children}
    </Section>
  );
}

function KipitidProfile() {
  const { t } = useT();
  const me = useMe();
  const { home } = useAccounts();
  const name = home?.name ?? "kipitid";
  return (
    <>
      <Setting label={t("auth.name")}>
        <span className="min-w-0 truncate text-sm">{me.name}</span>
      </Setting>
      {me.language && (
        <Setting label={t("account.language")}>
          <span className="text-sm">{languages[me.language as keyof typeof languages] ?? me.language}</span>
        </Setting>
      )}
      <p className="text-sm text-muted-foreground">{t("account.profileAtKipitid", { name })}</p>
      {home?.account && (
        <Button variant="outline" className="w-full" asChild>
          <a href={home.account}>
            <LogIn data-icon="inline-start" />
            <span className="truncate">{t("account.atProviderOpen", { name })}</span>
          </a>
        </Button>
      )}
    </>
  );
}

function ProfileFields() {
  const { t, i18n } = useT();
  const me = useMe();
  const toastError = useErrorToast();
  const [name, setName] = useState(me.name);
  const update = useUpdateMe(toastError(t("account.saveFailed")));
  const saveName = () => name.trim() !== me.name && update.mutate({ name });
  const current = Object.hasOwn(languages, i18n.language) ? i18n.language : "en";
  return (
    <>
      <FloatingInput
        label={t("auth.name")}
        autoComplete="name"
        value={name}
        onChange={(e) => setName(e.target.value)}
        onBlur={saveName}
        onKeyDown={(e) => e.key === "Enter" && saveName()}
      />
      <Setting label={t("account.language")}>
        <Segmented value={me.language || current} onValueChange={(v) => v && update.mutate({ language: v })}>
          {Object.entries(languages).map(([lng, label]) => (
            <SegmentedItem key={lng} value={lng}>
              {label}
            </SegmentedItem>
          ))}
        </Segmented>
      </Setting>
    </>
  );
}

/** A labelled control on one line, as the profile's: for the app's own settings too. */
export function Setting({ label, hint, children }: { label: string; hint?: string; children: ReactNode }) {
  return (
    <div role="group" aria-label={label} className="flex items-center justify-between gap-4">
      <div>
        <p className="text-sm font-medium">{label}</p>
        {hint && <p className="text-xs text-muted-foreground">{hint}</p>}
      </div>
      {children}
    </div>
  );
}
