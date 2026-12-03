import { useState, type ReactNode } from "react";
import { FloatingInput } from "@kipit-labs/kipitidy/floating-input";
import { PersonAvatar } from "@kipit-labs/kipitidy/person-avatar";
import { Section } from "@kipit-labs/kipitidy/section";
import { Segmented, SegmentedItem } from "@kipit-labs/kipitidy/segmented";

import { useErrorToast } from "../errors.js";
import { useMe, useUpdateMe } from "../state.js";
import { languages } from "../i18n/index.js";
import { useT } from "../t.js";

/** The person's name and language, saved as they change (PATCH /api/me); the app's own fields under them
 * (children), saved with useUpdateMe. */
export function ProfileSection({ children }: { children?: ReactNode }) {
  const { t, i18n } = useT();
  const me = useMe();
  const toastError = useErrorToast();
  const [name, setName] = useState(me.name);
  const update = useUpdateMe(toastError(t("account.saveFailed")));
  const saveName = () => name.trim() !== me.name && update.mutate({ name });
  const current = Object.hasOwn(languages, i18n.language) ? i18n.language : "en";
  return (
    <Section
      title={
        <span className="flex items-center gap-3">
          <PersonAvatar person={me} className="size-10" />
          {t("account.profile")}
        </span>
      }
      description={me.email}
    >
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
      {children}
    </Section>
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
