import { LogOut } from "lucide-react";
import type { ReactNode } from "react";
import { Button } from "@kipit-labs/kipitidy/button";

import { useAccounts } from "../context.js";
import { useErrorToast } from "../errors.js";
import { Page } from "../page.js";
import { useAtProvider, useAuthState, useMe, useSignOut } from "../state.js";
import { useT } from "../t.js";
import { Agents } from "./agents.js";
import { DeleteAccount } from "./delete-account.js";
import { EmailSection } from "./email.js";
import { LinkedProviders } from "./linked-providers.js";
import { PasswordSection } from "./password.js";
import { Identity, ProfileSection } from "./profile.js";
import { Rows } from "./rows.js";
import { AtProvider, SecondFactors } from "./second-factors.js";
import { Sessions } from "./sessions.js";
import { UsernameSection } from "./username.js";

export type AccountPageProps = {
  /** Above the page's title, e.g. a link back to where the person came from. */
  before?: ReactNode;
  /** The app's own settings, in the profile's rows; Setting rows saved with useUpdateMe. */
  profile?: ReactNode;
  /** The app's own sections, under the ways to sign in: a kit SettingsGroup looks like the page's. */
  aside?: ReactNode;
  /** The app's own sections, under the sessions and above the deletion. */
  children?: ReactNode;
  /** What a username change warns of, in the app's words. */
  usernameWarning?: string;
};

/** The signed-in person's own account, one column: who they are, then their profile, their ways to sign in, their devices
 * and the deletion. A row shows what is set; changing it opens a dialog. What the server turned off isn't shown. */
export function AccountPage({ before, profile, aside, children, usernameWarning }: AccountPageProps) {
  const { t } = useT();
  const me = useMe();
  const { usernames, providers, agentScopes } = useAccounts();
  const atProvider = useAtProvider();
  const toastError = useErrorToast();
  const logout = useSignOut(toastError());
  const { passwordsOff, localOff } = useAuthState().data ?? {};
  const emailRow = !localOff && !atProvider;
  return (
    <Page
      className="mx-auto w-full max-w-2xl space-y-8"
      before={before}
      title={t("account.title")}
      description={t("account.description")}
      // The email has its row, unless it can't be changed here.
      header={<Identity large line={[usernames !== false && me.username && `@${me.username}`, !emailRow && me.email].filter(Boolean).join("\u2003")} />}
      actions={
        <Button variant="outline" loading={logout.isPending} onClick={() => logout.mutate()}>
          <LogOut data-icon="inline-start" />
          {t("account.signOut")}
        </Button>
      }
    >
      <Rows title={t("account.profile")}>
        <ProfileSection>
          {usernames !== false && <UsernameSection warning={usernameWarning} />}
          {profile}
        </ProfileSection>
      </Rows>
      <Rows title={t("account.signingIn")}>
        {emailRow && <EmailSection />}
        {!passwordsOff && emailRow && <PasswordSection />}
        {atProvider ? <AtProvider /> : <SecondFactors />}
        {providers !== false && !atProvider && <LinkedProviders />}
      </Rows>
      {aside}
      <Sessions />
      {agentScopes && <Agents />}
      {children}
      <DeleteAccount />
    </Page>
  );
}
