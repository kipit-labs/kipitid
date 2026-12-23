import type { FormEvent, ReactNode } from "react";
import { Button } from "@kipit-labs/kipitidy/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@kipit-labs/kipitidy/card";
import { FloatingInput } from "@kipit-labs/kipitidy/floating-input";

import { useAccounts, useLink } from "../context.js";
import { useErrorMessage } from "../errors.js";
import { useT } from "../t.js";
import { MinPassword } from "../types.gen.js";

/** A signed-out page: the app's logo over one card. Both hang from the same place on every page, so going from one
 * step to the next (the second step after the password) changes the card, not where it starts. */
export function Shell({ title, subtitle, footer, children }: { title: string; subtitle?: ReactNode; footer?: ReactNode; children: ReactNode }) {
  const { logo, appName } = useAccounts();
  return (
    <div className="flex min-h-svh justify-center bg-muted/40 wrap-anywhere px-4 pt-[max(2rem,10svh)] pb-8">
      <div className="w-full max-w-sm space-y-6">
        {logo ?? <p className="text-center font-heading text-lg font-semibold">{appName}</p>}
        <Card>
          <CardHeader>
            {/* The kit's CardTitle is a div: screen readers need the page's heading. */}
            <CardTitle>
              <h1 className="text-xl font-semibold tracking-tight">{title}</h1>
            </CardTitle>
            {subtitle && <CardDescription>{subtitle}</CardDescription>}
          </CardHeader>
          {children}
        </Card>
        {footer && <p className="text-center text-sm text-muted-foreground">{footer}</p>}
      </div>
    </div>
  );
}

/** "or", between a card's form and the other ways in (a passkey, the providers). */
export function OrDivider() {
  const { t } = useT();
  return (
    <CardContent className="flex items-center gap-3 text-xs text-muted-foreground">
      <span className="h-px flex-1 bg-border" />
      {t("auth.or")}
      <span className="h-px flex-1 bg-border" />
    </CardContent>
  );
}

/** "Question? Link", under a sign-in card. */
export function Switch({ question, to, link }: { question?: string; to: string; link: string }) {
  return (
    <>
      {question && `${question} `}
      <a {...useLink(to)} className="font-medium text-primary underline-offset-4 hover:underline">
        {link}
      </a>
    </>
  );
}

/** A form in a sign-in card: its fields, why it failed (an error, or a message), its submit button. */
export function Form({
  onSubmit,
  pending,
  error,
  submit,
  children,
}: {
  onSubmit: () => void;
  pending: boolean;
  error: unknown;
  submit: string;
  children?: ReactNode;
}) {
  const message = useErrorMessage();
  return (
    <form
      onSubmit={(e: FormEvent) => {
        e.preventDefault();
        onSubmit();
      }}
    >
      <CardContent className="space-y-4">
        {children}
        {error != null && (
          <p role="alert" className="text-sm text-destructive">
            {typeof error === "string" ? error : message(error)}
          </p>
        )}
        <Button type="submit" size="lg" className="mt-2 h-11 w-full rounded-xl" loading={pending}>
          {submit}
        </Button>
      </CardContent>
    </form>
  );
}

export function PasswordInput({ value, onChange, isNew, label }: { value: string; onChange: (v: string) => void; isNew?: boolean; label?: string }) {
  const { t } = useT();
  return (
    <FloatingInput
      label={label ?? t("auth.password")}
      type="password"
      required
      minLength={isNew ? MinPassword : undefined}
      autoComplete={isNew ? "new-password" : "current-password"}
      description={isNew ? t("auth.passwordHint", { min: MinPassword }) : undefined}
      value={value}
      onChange={(e) => onChange(e.target.value)}
    />
  );
}

/** The username an account is made with: others see it, and it stays the account's. None when the app has none. */
export function UsernameInput({ value, onChange }: { value: string; onChange: (v: string) => void }) {
  const { t } = useT();
  const { usernames } = useAccounts();
  if (usernames === false) return null;
  return (
    <FloatingInput
      label={t("account.username")}
      required
      autoCapitalize="none"
      autoCorrect="off"
      spellCheck={false}
      autoComplete="off"
      description={t("auth.usernameHint")}
      value={value}
      onChange={(e) => onChange(e.target.value)}
    />
  );
}
