import { useMutation, useQuery } from "@tanstack/react-query";
import { KeyRound, Pencil, Plus, Trash2 } from "lucide-react";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { Button } from "@kipit-labs/kipitidy/button";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@kipit-labs/kipitidy/dialog";
import { FloatingInput } from "@kipit-labs/kipitidy/floating-input";
import { Section } from "@kipit-labs/kipitidy/section";

import { api, type MFAState, type Passkey } from "@/lib/api";
import { authQuery, useMFAChanged } from "@/lib/auth";
import { errorMessage } from "@/lib/errors";
import { formatRelative } from "@/lib/format";
import { createPasskey, passkeyError, passkeysSupported } from "@/lib/webauthn";

import { ConfirmPassword } from "./ConfirmPassword";
import { RecoveryCodes } from "./RecoveryCodes";

/** The server's limit on a passkey's name. */
const MAX_NAME = 60;

type Open = { action: "add" } | { action: "rename" | "remove"; passkey: Passkey };

/** The account's passkeys: each signs in alone, or passes as the second factor after the password. */
export function Passkeys({ state }: { state: MFAState }) {
  const { t } = useTranslation();
  const [open, setOpen] = useState<Open | null>(null);
  const changed = useMFAChanged();
  const close = () => {
    setOpen(null);
    void changed();
  };
  const usable = !!useQuery(authQuery).data?.passkeys && passkeysSupported();
  return (
    <Section
      title={t("passkeys.title")}
      description={t("passkeys.description")}
      actions={
        <Button size="sm" disabled={!usable} onClick={() => setOpen({ action: "add" })}>
          <Plus data-icon="inline-start" />
          {t("passkeys.add")}
        </Button>
      }
    >
      {!usable && <p className="text-sm text-warning">{t("passkeys.unavailable")}</p>}
      {/* With the app on, its card counts them. */}
      {!state.totp && state.passkeys.length > 0 && (
        <p className={state.recoveryCodes <= 3 ? "text-sm text-warning" : "text-sm text-muted-foreground"}>
          {t("passkeys.codesLeft", { count: state.recoveryCodes })}
        </p>
      )}
      {state.passkeys.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t("passkeys.none", { host: window.location.hostname })}</p>
      ) : (
        <ul aria-label={t("passkeys.title")} className="divide-y rounded-lg border">
          {state.passkeys.map((p) => (
            <li key={p.id} className="flex items-center gap-3 px-3 py-2.5">
              <span className="flex size-9 shrink-0 items-center justify-center rounded-lg bg-muted [&>svg]:size-4">
                <KeyRound />
              </span>
              <div className="min-w-0 flex-1">
                <p className="truncate text-sm font-medium">{p.name}</p>
                <p className="truncate text-xs text-muted-foreground">
                  {t("passkeys.added", { when: formatRelative(p.createdAt) })} ·{" "}
                  {p.lastUsedAt ? t("passkeys.used", { when: formatRelative(p.lastUsedAt) }) : t("passkeys.neverUsed")}
                </p>
              </div>
              <Button variant="ghost" size="icon-sm" aria-label={t("passkeys.renameOf", { name: p.name })} onClick={() => setOpen({ action: "rename", passkey: p })}>
                <Pencil />
              </Button>
              <Button
                variant="ghost"
                size="icon-sm"
                aria-label={t("passkeys.removeOf", { name: p.name })}
                className="text-muted-foreground hover:text-destructive"
                onClick={() => setOpen({ action: "remove", passkey: p })}
              >
                <Trash2 />
              </Button>
            </li>
          ))}
        </ul>
      )}
      <Dialog open={open !== null} onOpenChange={(o) => !o && close()}>
        <DialogContent className="sm:max-w-md">
          {open?.action === "add" && <AddPasskey onDone={close} />}
          {open?.action === "rename" && <RenamePasskey passkey={open.passkey} onDone={close} />}
          {open?.action === "remove" && <RemovePasskey passkey={open.passkey} onDone={close} />}
        </DialogContent>
      </Dialog>
    </Section>
  );
}

/** Names the passkey, takes the password, then has the browser make one; the account's first shows its recovery
 * codes. */
function AddPasskey({ onDone }: { onDone: () => void }) {
  const { t } = useTranslation();
  const [name, setName] = useState("");
  const [codes, setCodes] = useState<string[]>();
  const add = useMutation({
    meta: { error: false },
    mutationFn: async (password: string) => {
      const c = await api.passkeyOptions(password);
      return api.addPasskey({ ceremony: c.ceremony, name, credential: await createPasskey(c.options) });
    },
    onSuccess: (p) => {
      toast.success(t("passkeys.addedToast", { name: p.name }));
      if (p.recoveryCodes) setCodes(p.recoveryCodes);
      else onDone();
    },
  });
  if (codes) return <RecoveryCodes codes={codes} onDone={onDone} />;
  return (
    <ConfirmPassword
      title={t("passkeys.addTitle")}
      description={t("passkeys.addDescription")}
      submit={t("passkeys.add")}
      pending={add.isPending}
      error={passkeyError(add.error)}
      onSubmit={(password) => add.mutate(password)}
    >
      <FloatingInput
        label={t("passkeys.name")}
        description={t("passkeys.nameHint")}
        required
        autoFocus
        maxLength={MAX_NAME}
        value={name}
        onChange={(e) => setName(e.target.value)}
      />
    </ConfirmPassword>
  );
}

function RenamePasskey({ passkey, onDone }: { passkey: Passkey; onDone: () => void }) {
  const { t } = useTranslation();
  const [name, setName] = useState(passkey.name);
  const rename = useMutation({ meta: { error: false }, mutationFn: () => api.renamePasskey(passkey.id, name), onSuccess: onDone });
  return (
    <form
      className="contents"
      onSubmit={(e) => {
        e.preventDefault();
        rename.mutate();
      }}
    >
      <DialogHeader>
        <DialogTitle>{t("passkeys.renameTitle")}</DialogTitle>
      </DialogHeader>
      <FloatingInput
        label={t("passkeys.name")}
        required
        autoFocus
        maxLength={MAX_NAME}
        value={name}
        onChange={(e) => setName(e.target.value)}
        aria-invalid={rename.isError || undefined}
        description={rename.isError ? errorMessage(rename.error) : undefined}
      />
      <DialogFooter>
        <Button type="submit" loading={rename.isPending}>
          {t("passkeys.save")}
        </Button>
      </DialogFooter>
    </form>
  );
}

function RemovePasskey({ passkey, onDone }: { passkey: Passkey; onDone: () => void }) {
  const { t } = useTranslation();
  const remove = useMutation({
    meta: { error: false },
    mutationFn: (password: string) => api.deletePasskey(passkey.id, password),
    onSuccess: () => {
      toast.success(t("passkeys.removed", { name: passkey.name }));
      onDone();
    },
  });
  return (
    <ConfirmPassword
      title={t("passkeys.removeTitle", { name: passkey.name })}
      description={t("passkeys.removeDescription")}
      submit={t("passkeys.remove")}
      destructive
      pending={remove.isPending}
      error={remove.isError ? errorMessage(remove.error) : null}
      onSubmit={(password) => remove.mutate(password)}
    />
  );
}
