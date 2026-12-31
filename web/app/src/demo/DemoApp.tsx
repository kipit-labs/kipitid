import { ChefHat } from "lucide-react";
import { useEffect, useReducer } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";

import { app, signInToApp } from "./visitor";

const button = "inline-flex h-11 w-full items-center justify-center rounded-md bg-[#7c2d12] px-5 font-semibold text-white hover:bg-[#9a3412]";

/** A made-up app that has no accounts of its own: kipitid's real authorize and consent pages say who it is. It looks
 * like no page of kipitid's. */
export function DemoApp() {
  const { t } = useTranslation();
  const [, render] = useReducer((n: number) => n + 1, 0);
  // main.ts comes back here once the app was answered, to this same page when nothing was asked in between.
  useEffect(() => {
    addEventListener("popstate", render);
    return () => removeEventListener("popstate", render);
  }, []);
  const signOut = () => {
    app.user = undefined;
    render();
  };
  const { user } = app;
  return (
    <main className="flex min-h-svh flex-col items-center justify-center gap-6 bg-[#fef3c7] p-4 text-[#431407]">
      <div className="w-full max-w-md space-y-5 rounded-2xl bg-white p-6 shadow-sm sm:p-8">
        <p className="flex items-center gap-2 text-lg font-bold">
          <ChefHat aria-hidden />
          {t("demo.app.name")}
        </p>
        {user ? (
          <>
            <h1 className="text-2xl font-bold">{t("demo.app.hello", { name: user.name })}</h1>
            <p>{t("demo.app.told")}</p>
            <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-1.5 font-mono text-sm">
              {Object.entries({ sub: user.sub, name: user.name, email: user.email, groups: user.groups?.join(", ") }).map(
                ([claim, value]) =>
                  value && (
                    <div key={claim} className="contents">
                      <dt className="text-[#9a3412]">{claim}</dt>
                      <dd className="wrap-anywhere">{value}</dd>
                    </div>
                  ),
              )}
            </dl>
            <button type="button" className={button} onClick={signOut}>
              {t("demo.app.signOut")}
            </button>
          </>
        ) : (
          <>
            <h1 className="text-2xl font-bold">{t("demo.app.title")}</h1>
            <p role="status">{t(app.refused ? "demo.app.refused" : "demo.app.about")}</p>
            <button type="button" className={button} onClick={() => void signInToApp()}>
              {t("demo.app.signIn")}
            </button>
          </>
        )}
      </div>
      <Link to="/" className="font-semibold underline underline-offset-4">
        {t("demo.app.back")}
      </Link>
    </main>
  );
}
