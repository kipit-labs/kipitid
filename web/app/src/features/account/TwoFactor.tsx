import { useMutation } from "@tanstack/react-query";
import { ShieldCheck, ShieldOff } from "lucide-react";
import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { encode } from "uqr";
import { Button } from "@kipit-labs/kipitidy/button";
import { CopyButton, CopyField } from "@kipit-labs/kipitidy/copy-button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@kipit-labs/kipitidy/dialog";
import { FloatingInput } from "@kipit-labs/kipitidy/floating-input";
import { Section } from "@kipit-labs/kipitidy/section";

import { api, type MFAState } from "@/lib/api";
import { useMFAChanged } from "@/lib/auth";
import { errorMessage } from "@/lib/errors";

import { ConfirmPassword } from "./ConfirmPassword";

/** The authenticator app (TOTP): turned on with a code it shows, with recovery codes for when it is lost. */
export function TwoFactor({ state }: { state: MFAState }) {
  const { t } = useTranslation();
  const [open, setOpen] = useState<"enable" | "disable" | null>(null);
  const changed = useMFAChanged();
  // Refetched once the dialog closes: the admin pages, which wait for a second factor, would close it early.
  const close = () => {
    setOpen(null);
    void changed();
  };
  return (
    <Section
      title={t("mfa.appTitle")}
      description={t("mfa.appDescription")}
      actions={
        !state.totp && (
          <Button size="sm" onClick={() => setOpen("enable")}>
            <ShieldCheck data-icon="inline-start" />
            {t("mfa.turnOn")}
          </Button>
        )
      }
    >
      {state.totp && (
        <div className="flex flex-wrap items-center justify-between gap-3">
          <p className={state.recoveryCodes <= 3 ? "text-sm text-amber-600 dark:text-amber-400" : "text-sm text-muted-foreground"}>
            {t("mfa.appOn", { count: state.recoveryCodes })}
          </p>
          <Button size="sm" variant="outline" className="text-destructive" onClick={() => setOpen("disable")}>
            <ShieldOff data-icon="inline-start" />
            {t("mfa.turnOff")}
          </Button>
        </div>
      )}
      <Dialog open={open !== null} onOpenChange={(o) => !o && close()}>
        <DialogContent className="sm:max-w-md">
          {/* Remounted on every open, so a secret or the codes never show again. */}
          {open === "enable" && <EnableTOTP onDone={close} />}
          {open === "disable" && <DisableTOTP onDone={close} />}
        </DialogContent>
      </Dialog>
    </Section>
  );
}

function EnableTOTP({ onDone }: { onDone: () => void }) {
  const { t } = useTranslation();
  const [code, setCode] = useState("");
  const begin = useMutation({ meta: { error: false }, mutationFn: api.beginTOTP });
  const enable = useMutation({ meta: { error: false }, mutationFn: () => api.enableTOTP(code), onSettled: () => setCode("") });
  if (enable.data) return <RecoveryCodes codes={enable.data.recoveryCodes} onDone={onDone} />;
  if (!begin.data)
    return (
      <ConfirmPassword
        title={t("mfa.enableTitle")}
        description={t("mfa.enablePassword")}
        submit={t("common.continue")}
        pending={begin.isPending}
        error={begin.isError ? errorMessage(begin.error) : null}
        onSubmit={(p) => begin.mutate(p)}
      />
    );
  return (
    <form
      className="contents"
      onSubmit={(e) => {
        e.preventDefault();
        enable.mutate();
      }}
    >
      <DialogHeader>
        <DialogTitle>{t("mfa.scanTitle")}</DialogTitle>
        <DialogDescription>{t("mfa.scanDescription")}</DialogDescription>
      </DialogHeader>
      <QrCode value={begin.data.uri} label={t("mfa.qrCode")} />
      <div className="space-y-1.5">
        <p className="text-xs text-muted-foreground">{t("mfa.manualKey")}</p>
        <CopyField value={begin.data.secret.replace(/(.{4})/g, "$1 ").trim()} label={t("mfa.copyKey")} />
      </div>
      <FloatingInput
        label={t("mfa.code")}
        required
        autoFocus
        inputMode="numeric"
        autoComplete="one-time-code"
        maxLength={7}
        value={code}
        onChange={(e) => setCode(e.target.value)}
        inputClassName="font-mono tracking-widest"
        aria-invalid={enable.isError || undefined}
        description={enable.isError ? errorMessage(enable.error) : undefined}
      />
      <DialogFooter>
        <Button type="submit" loading={enable.isPending}>
          {t("mfa.turnOn")}
        </Button>
      </DialogFooter>
    </form>
  );
}

/** Dark modules on white whatever the theme: scanners expect that. */
function QrCode({ value, label }: { value: string; label: string }) {
  const { path, size } = useMemo(() => {
    const qr = encode(value, { ecc: "M", border: 2 });
    let d = "";
    qr.data.forEach((row, y) => row.forEach((on, x) => on && (d += `M${x} ${y}h1v1h-1z`)));
    return { path: d, size: qr.size };
  }, [value]);
  return (
    <svg viewBox={`0 0 ${size} ${size}`} role="img" aria-label={label} className="mx-auto size-48 rounded-lg bg-white" shapeRendering="crispEdges">
      <path d={path} fill="#000" />
    </svg>
  );
}

/** The recovery codes, shown once: only their hashes are kept. */
function RecoveryCodes({ codes, onDone }: { codes: string[]; onDone: () => void }) {
  const { t } = useTranslation();
  return (
    <>
      <DialogHeader>
        <DialogTitle>{t("mfa.codesTitle")}</DialogTitle>
        <DialogDescription>{t("mfa.codesDescription")}</DialogDescription>
      </DialogHeader>
      <ul aria-label={t("mfa.codesList")} className="grid grid-cols-2 gap-x-6 gap-y-1.5 rounded-lg border bg-muted/40 px-4 py-3 font-mono text-sm">
        {codes.map((c) => (
          <li key={c}>{c}</li>
        ))}
      </ul>
      <DialogFooter className="sm:justify-between">
        <CopyButton value={codes.join("\n")} label={t("mfa.copyCodes")} />
        <Button onClick={onDone}>{t("mfa.savedCodes")}</Button>
      </DialogFooter>
    </>
  );
}

/** Turns the app off with one of its codes, or the password when the app is lost. */
function DisableTOTP({ onDone }: { onDone: () => void }) {
  const { t } = useTranslation();
  const [byPassword, setByPassword] = useState(false);
  const [code, setCode] = useState("");
  const disable = useMutation({
    meta: { error: false },
    mutationFn: api.disableTOTP,
    onSuccess: () => {
      toast.success(t("mfa.appOff"));
      onDone();
    },
  });
  const error = disable.isError ? errorMessage(disable.error) : null;
  const switchTo = (
    <Button type="button" variant="link" className="h-auto p-0" onClick={() => setByPassword(!byPassword)}>
      {t(byPassword ? "mfa.useCode" : "mfa.usePassword")}
    </Button>
  );
  if (byPassword)
    return (
      <ConfirmPassword
        title={t("mfa.disableTitle")}
        description={t("mfa.disableDescription")}
        submit={t("mfa.turnOff")}
        destructive
        pending={disable.isPending}
        error={error}
        onSubmit={(password) => disable.mutate({ password })}
      >
        {switchTo}
      </ConfirmPassword>
    );
  return (
    <form
      className="contents"
      onSubmit={(e) => {
        e.preventDefault();
        disable.mutate({ code });
      }}
    >
      <DialogHeader>
        <DialogTitle>{t("mfa.disableTitle")}</DialogTitle>
        <DialogDescription>{t("mfa.disableDescription")}</DialogDescription>
      </DialogHeader>
      <FloatingInput
        label={t("mfa.code")}
        description={error ?? t("mfa.codeHint")}
        aria-invalid={!!error || undefined}
        required
        autoFocus
        autoComplete="one-time-code"
        maxLength={11}
        value={code}
        onChange={(e) => setCode(e.target.value)}
        inputClassName="font-mono tracking-widest"
      />
      {switchTo}
      <DialogFooter>
        <Button type="submit" variant="destructive" loading={disable.isPending}>
          {t("mfa.turnOff")}
        </Button>
      </DialogFooter>
    </form>
  );
}
