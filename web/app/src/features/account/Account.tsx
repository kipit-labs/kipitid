import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowLeft, LogOut } from "lucide-react";
import { useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { Navigate, useLocation, useSearchParams } from "react-router";
import { VisibilityPicker } from "@kipit-labs/social";
import { Button } from "@kipit-labs/kipitidy/button";
import { Loading } from "@kipit-labs/kipitidy/loading";
import { PageHeader } from "@kipit-labs/kipitidy/page-header";
import { FloatingInput } from "@kipit-labs/kipitidy/floating-input";
import { PersonAvatar } from "@kipit-labs/kipitidy/person-avatar";
import { Section } from "@kipit-labs/kipitidy/section";
import { Segmented, SegmentedItem } from "@kipit-labs/kipitidy/segmented";

import { currentLanguage, isLanguage, setLanguage } from "@/i18n";
import { api, type User } from "@/lib/api";
import { authQuery, mfaQuery, stepUpQuery, useMe, useSetMe } from "@/lib/auth";

import { Apps } from "./Apps";
import { DeleteAccount } from "./DeleteAccount";
import { LinkedAccounts } from "./LinkedAccounts";
import { Passkeys } from "./Passkeys";
import { PasswordCard } from "./PasswordCard";
import { Sessions } from "./Sessions";
import { StepUp } from "./StepUp";
import { TwoFactor } from "./TwoFactor";
import { UsernameCard } from "./UsernameCard";

/** The signed-in person's own account: profile and password, then the ways to sign in, side by side from lg; the
 * sessions and the deletion under them. Adding or turning something on sits in a card's header, a form's submit at
 * its foot. */
export function Account() {
  const { t } = useTranslation();
  const me = useMe();
  const qc = useQueryClient();
  const logout = useMutation({ mutationFn: api.logout, onSuccess: () => qc.resetQueries() });
  const passwordsOff = useQuery(authQuery).data?.passwordsOff;
  return (
    <div className="space-y-6">
      <BackToApp />
      <PageHeader
        title={t("account.title")}
        description={t("account.description")}
        actions={
          <Button variant="outline" loading={logout.isPending} onClick={() => logout.mutate()}>
            <LogOut data-icon="inline-start" />
            {t("account.signOut")}
          </Button>
        }
      />
      <div className="grid gap-4 lg:grid-cols-2 lg:items-start">
        <div className="space-y-4">
          <Profile me={me} />
          <UsernameCard me={me} />
          {!passwordsOff && <PasswordCard />}
        </div>
        <div className="space-y-4">
          <SecondFactors />
          <LinkedAccounts />
          <Apps />
        </div>
      </div>
      <Sessions />
      <DeleteAccount />
    </div>
  );
}

/** Any other path is the account page, its query kept: apps link to /account?from=<client_id>. */
export function ToAccount() {
  return <Navigate to={{ pathname: "/", search: useLocation().search }} replace />;
}

/** A link back to the app the page was opened from (`?from=<client_id>`), to the page kipitid has registered for it:
 * never a URL the link brings. None for an app kipitid doesn't know or that has no such page. */
function BackToApp() {
  const { t } = useTranslation();
  const from = useSearchParams()[0].get("from");
  const back = useQuery({ queryKey: ["back", from], queryFn: () => api.back(from!), enabled: !!from, staleTime: Infinity });
  if (!back.data) return null;
  return (
    <Button variant="ghost" size="sm" className="-mx-2 -mb-2" asChild>
      <a href={back.data.url}>
        <ArrowLeft data-icon="inline-start" />
        {t("account.backTo", { app: back.data.name })}
      </a>
    </Button>
  );
}

/** The second factors: the authenticator app and the passkeys. Once there is one, changing them asks for it again
 * when it was passed too long ago. */
export function SecondFactors() {
  const { t } = useTranslation();
  const mfa = useQuery(mfaQuery);
  const stepUp = useQuery(stepUpQuery).data;
  if (!mfa.data) return <Loading className="py-4" />;
  return (
    <>
      {stepUp && <StepUp description={t("mfa.stepUpFactors")} />}
      <Passkeys state={mfa.data} />
      <TwoFactor state={mfa.data} />
    </>
  );
}

function Profile({ me }: { me: User }) {
  const { t } = useTranslation();
  const setMe = useSetMe();
  const world = useQuery(authQuery).data?.world;
  const [name, setName] = useState(me.name);
  const update = useMutation({
    meta: { error: t("account.saveFailed") },
    mutationFn: api.updateMe,
    onSuccess: (user) => {
      setMe(user);
      if (isLanguage(user.language)) setLanguage(user.language);
    },
  });
  const saveName = () => name.trim() !== me.name && update.mutate({ name });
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
        <Segmented value={me.language || currentLanguage()} onValueChange={(v) => v && update.mutate({ language: v as User["language"] })}>
          <SegmentedItem value="en">English</SegmentedItem>
          <SegmentedItem value="fr">Français</SegmentedItem>
        </Segmented>
      </Setting>
      {world && (
        <>
          <Setting label={t("account.unit")} hint={t("account.unitHint")}>
            <Segmented value={me.unit} onValueChange={(v) => v && update.mutate({ unit: v as User["unit"] })}>
              <SegmentedItem value="kg">kg</SegmentedItem>
              <SegmentedItem value="lb">lb</SegmentedItem>
            </Segmented>
          </Setting>
          <VisibilityPicker legend={t("account.visibility")} of="profile" value={me.visibility} onChange={(visibility) => update.mutate({ visibility })} />
        </>
      )}
    </Section>
  );
}

/** A labelled control on one line. */
function Setting({ label, hint, children }: { label: string; hint?: string; children: ReactNode }) {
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
