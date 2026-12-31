import { useQuery } from "@tanstack/react-query";
import { useEffect } from "react";
import { useTranslation } from "react-i18next";
import { Navigate, useLocation, useNavigate } from "react-router";
import {
  AcceptInvite,
  AccountsProvider,
  ConfirmEmail,
  ForgotPassword,
  NewRecoveryCodes,
  Register,
  ResetPassword,
  SecondStep,
  Setup,
  SignIn as PlainSignIn,
  VerifyEmail,
} from "@kipit-labs/accounts";
import { Button } from "@kipit-labs/kipitidy/button";
import { Loading } from "@kipit-labs/kipitidy/loading";

import { DemoApp } from "@/demo/DemoApp";
import { DemoSignIn } from "@/demo/DemoSignIn";
import { isLanguage, setLanguage } from "@/i18n";
import { fetchJSON } from "@/lib/api";
import { afterSignIn, authQuery, signedOutPaths, signInAgain } from "@/lib/auth";
import { defaultName } from "@/lib/branding";
import { pictureOfURL, pictureURL } from "@/lib/picture";

import { AppSecondFactor } from "./features/auth/AppSecondFactor";
import { Consent, NoAccess } from "./features/auth/Consent";
import { Brand } from "./features/layout/Brand";
import { SignOut } from "./features/auth/SignOut";
import { Layout } from "./features/layout/Layout";
import { Wordmark } from "./features/layout/Logo";

const SignIn = import.meta.env.MODE === "demo" ? DemoSignIn : PlainSignIn;
const onLanguage = (lng: string) => isLanguage(lng) && setLanguage(lng);
const auditOf = (email?: string) => (email ? `/admin/audit?email=${encodeURIComponent(email)}` : "/admin/audit");

/** Shows the sign-in screen the auth state calls for, else the app, in the instance's branding; the recovery codes a
 * sign-in brought over it. */
export function App() {
  const navigate = useNavigate();
  const { branding, user: me } = useQuery(authQuery).data ?? {};
  const name = branding?.name || defaultName;
  return (
    <AccountsProvider
      appName={name}
      logo={<Wordmark className="justify-center text-lg" />}
      navigate={(href, options) => void navigate(href, options)}
      fetcher={fetchJSON}
      afterSignIn={afterSignIn}
      paths={{ audit: auditOf }}
      onLanguage={onLanguage}
      picture={(u) => (u.id === me?.id ? pictureURL(u) : pictureOfURL(u))}
    >
      <Brand>
        <Screen />
        <NewRecoveryCodes />
      </Brand>
    </AccountsProvider>
  );
}

function Screen() {
  const { t } = useTranslation();
  const auth = useQuery(authQuery);
  const { pathname, search } = useLocation();
  const language = auth.data?.user?.language;
  // The account's language follows the user across devices.
  useEffect(() => {
    if (isLanguage(language)) setLanguage(language);
  }, [language]);

  if (auth.isPending) return <Loading className="min-h-svh items-center" />;
  if (auth.isError)
    return (
      <div className="flex min-h-svh flex-col items-center justify-center gap-4 p-4 text-center">
        <p>{t("errors.network")}</p>
        <Button variant="outline" onClick={() => auth.refetch()}>
          {t("common.retry")}
        </Button>
      </div>
    );
  if (import.meta.env.MODE === "demo" && pathname === "/recipes") return <DemoApp />;
  const { setupRequired, registrationOpen, mfa, user } = auth.data;
  // Signed in or not: the page asks for the sign-in itself, and keeps the link's token through it.
  if (pathname === "/confirm-email" && !setupRequired) return <ConfirmEmail />;
  if (!user) {
    if (setupRequired) return <Setup />;
    if (mfa?.length) return <SecondStep methods={mfa} />;
    if (pathname === "/invite") return <AcceptInvite />;
    if (pathname === "/register" && registrationOpen) return <Register />;
    if (pathname === "/verify-email") return <VerifyEmail />;
    if (pathname === "/forgot-password") return <ForgotPassword />;
    if (pathname === "/reset-password") return <ResetPassword />;
    return <SignIn />;
  }
  // An app asks for a new sign-in: the password, then the second step if the account has one.
  if (signInAgain(search)) return mfa?.length ? <SecondStep methods={mfa} /> : <SignIn />;
  if (signedOutPaths.includes(pathname)) return <Navigate to="/" replace />;
  if (pathname === "/sign-out") return <SignOut />;
  if (pathname === "/consent") return <Consent />;
  if (pathname === "/no-access") return <NoAccess />;
  if (pathname === "/second-factor") return <AppSecondFactor />;
  return <Layout />;
}
