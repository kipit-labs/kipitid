import { useState, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { Button } from "@kipit-labs/kipitidy/button";
import { DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@kipit-labs/kipitidy/dialog";
import { FloatingInput } from "@kipit-labs/kipitidy/floating-input";

import { useHasPassword } from "@/lib/auth";

/** A dialog's form asking for the password before a change to how the account signs in. An account without one
 * confirms at a provider instead (the step-up card), so it gets no field. */
export function ConfirmPassword({
  title,
  description,
  submit,
  destructive,
  pending,
  error,
  onSubmit,
  children,
}: {
  title: string;
  description: string;
  submit: string;
  destructive?: boolean;
  pending: boolean;
  /** Shown under the password: why the last try failed. */
  error?: string | null;
  onSubmit: (password: string) => void;
  /** More fields, above the password. */
  children?: ReactNode;
}) {
  const { t } = useTranslation();
  const [password, setPassword] = useState("");
  const hasPassword = useHasPassword();
  return (
    <form
      className="contents"
      onSubmit={(e) => {
        e.preventDefault();
        onSubmit(password);
      }}
    >
      <DialogHeader>
        <DialogTitle>{title}</DialogTitle>
        <DialogDescription>{description}</DialogDescription>
      </DialogHeader>
      {children}
      {hasPassword ? (
        <FloatingInput
          label={t("auth.password")}
          type="password"
          autoComplete="current-password"
          required
          autoFocus={!children}
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          aria-invalid={!!error || undefined}
          description={error ?? undefined}
        />
      ) : (
        error && (
          <p role="alert" className="text-sm text-destructive">
            {error}
          </p>
        )
      )}
      <DialogFooter>
        <Button type="submit" variant={destructive ? "destructive" : "default"} loading={pending}>
          {submit}
        </Button>
      </DialogFooter>
    </form>
  );
}
