import { LogOut } from "lucide-react";
import type { ReactNode } from "react";
import { Button } from "@kipit-labs/kipitidy/button";

import { useAccounts } from "../context.js";
import { useErrorToast } from "../errors.js";
import { Page } from "../page.js";
import { useAtProvider, useAuthState, useSignOut } from "../state.js";
import { useT } from "../t.js";
import { Agents } from "./agents.js";
import { DeleteAccount } from "./delete-account.js";
import { EmailSection } from "./email.js";
import { LinkedProviders } from "./linked-providers.js";
import { PasswordSection } from "./password.js";
import { ProfileSection } from "./profile.js";
import { AtProvider, SecondFactors } from "./second-factors.js";
import { Sessions } from "./sessions.js";
import { UsernameSection } from "./username.js";

export type AccountPageProps = {
  /** Above the page's title, e.g. a link back to where the person came from. */
  before?: ReactNode;
  /** The app's own settings, in the profile under name and language: Setting rows saved with useUpdateMe. */
  profile?: ReactNode;
  /** The app's own sections, in the second column under the ways to sign in. */
  aside?: ReactNode;
  /** The app's own sections, under the sessions and above the deletion. */
  children?: ReactNode;
  /** What a username change warns of, in the app's words. */
  usernameWarning?: string;
};

/** The signed-in person's own account: profile, email and password, then the ways to sign in, side by side from lg; the
 * sessions and the deletion under them. Adding or turning something on sits in a card's header, a form's submit at
 * its foot. What the server turned off isn't shown. */
export function AccountPage({ before, profile, aside, children, usernameWarning }: AccountPageProps) {
  const { t } = useT();
  const { usernames, providers, agentScopes } = useAccounts();
  const atProvider = useAtProvider();
  const toastError = useErrorToast();
  const logout = useSignOut(toastError());
  const { passwordsOff, localOff } = useAuthState().data ?? {};
  return (
    <Page
      before={before}
      title={t("account.title")}
      description={t("account.description")}
      actions={
        <Button variant="outline" loading={logout.isPending} onClick={() => logout.mutate()}>
          <LogOut data-icon="inline-start" />
          {t("account.signOut")}
        </Button>
      }
    >
      <div className="grid gap-4 lg:grid-cols-2 lg:items-start">
        <div className="min-w-0 space-y-4">
          <ProfileSection>{profile}</ProfileSection>
          {usernames !== false && <UsernameSection warning={usernameWarning} />}
          {!localOff && !atProvider && <EmailSection />}
          {!passwordsOff && !localOff && !atProvider && <PasswordSection />}
        </div>
        <div className="min-w-0 space-y-4">
          {atProvider ? <AtProvider /> : <SecondFactors />}
          {providers !== false && !atProvider && <LinkedProviders />}
          {aside}
        </div>
      </div>
      <Sessions />
      {agentScopes && <Agents />}
      {children}
      <DeleteAccount />
    </Page>
  );
}
