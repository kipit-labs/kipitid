import { useQuery } from "@tanstack/react-query";
import { useEffect } from "react";
import { useTranslation } from "react-i18next";
import { Navigate, useLocation } from "react-router";
import { Button } from "@kipit-labs/kipitidy/button";
import { Loading } from "@kipit-labs/kipitidy/loading";

import { isLanguage, setLanguage } from "@/i18n";
import { authQuery, signedOutPaths, signInAgain } from "@/lib/auth";

import { AcceptInvite, Login, Register, Setup, VerifyEmail } from "./features/auth/Auth";
import { AppSecondFactor } from "./features/auth/AppSecondFactor";
import { Consent, NoAccess } from "./features/auth/Consent";
import { NewRecoveryCodes } from "./features/auth/NewRecoveryCodes";
import { Brand } from "./features/layout/Brand";
import { ForgotPassword, ResetPassword } from "./features/auth/Password";
import { SecondStep } from "./features/auth/SecondStep";
import { SignOut } from "./features/auth/SignOut";
import { Layout } from "./features/layout/Layout";

/** Shows the sign-in screen the auth state calls for, else the app, in the instance's branding; the recovery codes a
 * sign-in brought over it. */
export function App() {
  return (
    <>
      <Brand />
      <Screen />
      <NewRecoveryCodes />
    </>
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
  const { setupRequired, registrationOpen, mfa, user } = auth.data;
  if (!user) {
    if (setupRequired) return <Setup />;
    if (mfa?.length) return <SecondStep methods={mfa} />;
    if (pathname === "/invite") return <AcceptInvite />;
    if (pathname === "/register" && registrationOpen) return <Register />;
    if (pathname === "/verify-email") return <VerifyEmail />;
    if (pathname === "/forgot-password") return <ForgotPassword />;
    if (pathname === "/reset-password") return <ResetPassword />;
    return <Login />;
  }
  // An app asks for a new sign-in: the password, then the second step if the account has one.
  if (signInAgain(search)) return mfa?.length ? <SecondStep methods={mfa} /> : <Login />;
  if (signedOutPaths.includes(pathname)) return <Navigate to="/" replace />;
  if (pathname === "/sign-out") return <SignOut />;
  if (pathname === "/consent") return <Consent />;
  if (pathname === "/no-access") return <NoAccess />;
  if (pathname === "/second-factor") return <AppSecondFactor />;
  return <Layout />;
}
