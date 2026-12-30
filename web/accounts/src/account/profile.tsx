import { LogIn } from "lucide-react";
import { useState, type ReactNode } from "react";
import { Button } from "@kipit-labs/kipitidy/button";
import { DialogFooter, DialogHeader, DialogTitle } from "@kipit-labs/kipitidy/dialog";
import { FloatingInput } from "@kipit-labs/kipitidy/floating-input";
import { PersonAvatar } from "@kipit-labs/kipitidy/person-avatar";
import { Segmented, SegmentedItem } from "@kipit-labs/kipitidy/segmented";
import { SettingRow } from "@kipit-labs/kipitidy/settings-group";

import { useAccounts } from "../context.js";
import { useErrorToast } from "../errors.js";
import { useAtKipitid, useMe, useUpdateMe } from "../state.js";
import { languages } from "../i18n/index.js";
import { useT } from "../t.js";
import { useGrouped } from "./grouped.js";
import { EditRow, Rows } from "./rows.js";

/** Who is signed in: their picture and name, over a muted line. */
export function Identity({ line, large }: { line?: ReactNode; large?: boolean }) {
  const me = useMe();
  const { picture } = useAccounts();
  return (
    <div className="flex min-w-0 items-center gap-4">
      <PersonAvatar person={me} src={picture?.(me)} className={large ? "size-18" : "size-12"} />
      <div className="min-w-0 wrap-anywhere">
        <p className={large ? "font-heading text-2xl font-semibold tracking-tight" : "font-heading text-base font-semibold"}>{me.name}</p>
        {line && <p className="text-sm text-muted-foreground">{line}</p>}
      </div>
    </div>
  );
}

/** The person's name and language (PATCH /api/me), or to read alone when kipitid keeps them, with the way there; the
 * app's own fields under them (children), saved with useUpdateMe. On a page of the app's own, who they are first. */
export function ProfileSection({ children }: { children?: ReactNode }) {
  const me = useMe();
  const atKipitid = useAtKipitid();
  const grouped = useGrouped();
  return (
    <Rows>
      {!grouped && <Identity line={me.email} />}
      {atKipitid ? <KipitidProfile /> : <ProfileFields />}
      {children}
    </Rows>
  );
}

function KipitidProfile() {
  const { t } = useT();
  const me = useMe();
  const { home } = useAccounts();
  const name = home?.name ?? "kipitid";
  return (
    <>
      <SettingRow label={t("auth.name")} value={me.name} />
      {me.language && <SettingRow label={t("account.language")} value={languages[me.language as keyof typeof languages] ?? me.language} />}
      <HomeAccount text={t("account.profileAtKipitid", { name })} />
    </>
  );
}

/** What the home provider keeps, and the way to the account there. */
export function HomeAccount({ text }: { text: string }) {
  const { t } = useT();
  const { home } = useAccounts();
  return (
    <div className="space-y-3">
      <p className="text-sm text-muted-foreground">{text}</p>
      {home?.account && (
        <Button variant="outline" className="w-full" asChild>
          <a href={home.account}>
            <LogIn data-icon="inline-start" />
            <span className="truncate">{t("account.atProviderOpen", { name: home.name })}</span>
          </a>
        </Button>
      )}
    </div>
  );
}

function ProfileFields() {
  const { t, i18n } = useT();
  const me = useMe();
  const toastError = useErrorToast();
  const update = useUpdateMe(toastError(t("account.saveFailed")));
  const current = Object.hasOwn(languages, i18n.language) ? i18n.language : "en";
  return (
    <>
      <EditRow label={t("auth.name")} value={me.name} action={t("account.nameChange")}>
        {(close) => <ChangeName onDone={close} />}
      </EditRow>
      <SettingRow label={t("account.language")}>
        <Segmented value={me.language || current} onValueChange={(v) => v && update.mutate({ language: v })}>
          {Object.entries(languages).map(([lng, label]) => (
            <SegmentedItem key={lng} value={lng}>
              {label}
            </SegmentedItem>
          ))}
        </Segmented>
      </SettingRow>
    </>
  );
}

function ChangeName({ onDone }: { onDone: () => void }) {
  const { t } = useT();
  const me = useMe();
  const toastError = useErrorToast();
  const [name, setName] = useState(me.name);
  const update = useUpdateMe(toastError(t("account.saveFailed")));
  return (
    <form
      className="contents"
      onSubmit={(e) => {
        e.preventDefault();
        update.mutate({ name }, { onSuccess: onDone });
      }}
    >
      <DialogHeader>
        <DialogTitle>{t("account.nameChange")}</DialogTitle>
      </DialogHeader>
      <FloatingInput label={t("auth.name")} autoComplete="name" required autoFocus value={name} onChange={(e) => setName(e.target.value)} />
      <DialogFooter>
        <Button type="submit" loading={update.isPending}>
          {t("common.save")}
        </Button>
      </DialogFooter>
    </form>
  );
}

/** A setting's row, as the profile's: for the app's own settings too. */
export function Setting({ label, hint, children }: { label: string; hint?: string; children: ReactNode }) {
  return (
    <SettingRow label={label} hint={hint}>
      {children}
    </SettingRow>
  );
}
