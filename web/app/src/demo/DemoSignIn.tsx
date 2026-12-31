import { useEffect } from "react";
import { useTranslation } from "react-i18next";
import { SignIn } from "@kipit-labs/accounts";

import { admin, member, password } from "./visitor";

/** Types value in the page's input of a type, as the visitor would. */
function type(kind: string, value: string) {
  const input = document.querySelector<HTMLInputElement>(`input[type=${kind}]`);
  if (!input) return;
  Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!.call(input, value);
  input.dispatchEvent(new Event("input", { bubbles: true }));
}

/** The sign-in page, filled in, with who else there is to sign in as. */
export function DemoSignIn() {
  const { t } = useTranslation();
  useEffect(() => {
    type("email", admin);
    type("password", password);
  }, []);
  return (
    <>
      <p className="bg-primary px-4 py-2 text-center text-sm text-balance text-primary-foreground">{t("demo.signIn", { admin, member, password })}</p>
      <SignIn />
    </>
  );
}
