import type { FormEvent, ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { Link } from "react-router";
import { Button } from "@kipit-labs/kipitidy/button";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@kipit-labs/kipitidy/card";
import { FloatingInput } from "@kipit-labs/kipitidy/floating-input";

import { errorMessage } from "@/lib/errors";

/** The minimum new password length, as the server checks it. */
export const MIN_PASSWORD = 10;

/** A signed-out page: the logo over one card. */
export function Shell({ title, subtitle, footer, children }: { title: string; subtitle?: string; footer?: ReactNode; children: ReactNode }) {
  return (
    <div className="flex min-h-svh items-center justify-center bg-muted/40 p-4">
      <div className="w-full max-w-sm space-y-6">
        <p className="flex items-center justify-center gap-2 font-heading text-2xl font-semibold">
          <img src="/logo.svg" alt="" className="size-8" />
          kipitid
        </p>
        <Card>
          <CardHeader>
            {/* The kit's CardTitle is a div: screen readers need the page's heading. */}
            <CardTitle>
              <h1>{title}</h1>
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

/** "Question? Link", under a sign-in card. */
export function Switch({ question, to, link }: { question?: string; to: string; link: string }) {
  return (
    <>
      {question && `${question} `}
      <Link to={to} className="font-medium text-primary underline-offset-4 hover:underline">
        {link}
      </Link>
    </>
  );
}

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
            {errorMessage(error)}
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
  const { t } = useTranslation();
  return (
    <FloatingInput
      label={label ?? t("auth.password")}
      type="password"
      required
      minLength={isNew ? MIN_PASSWORD : undefined}
      autoComplete={isNew ? "new-password" : "current-password"}
      description={isNew ? t("auth.passwordHint", { min: MIN_PASSWORD }) : undefined}
      value={value}
      onChange={(e) => onChange(e.target.value)}
    />
  );
}
