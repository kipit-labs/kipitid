import { useMutation } from "@tanstack/react-query";
import { KeyRound, Pencil, Plus, Trash2 } from "lucide-react";
import { useState } from "react";
import { toast } from "sonner";
import { Button } from "@kipit-labs/kipitidy/button";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@kipit-labs/kipitidy/dialog";
import { FloatingInput } from "@kipit-labs/kipitidy/floating-input";
import { SettingRow } from "@kipit-labs/kipitidy/settings-group";

import { useErrorMessage } from "../errors.js";
import { useFormat } from "../format-hooks.js";
import { usePasskeyError } from "../passkeys.js";
import { useApi, useAuthState, useMFAChanged } from "../state.js";
import { useT } from "../t.js";
import { MaxPasskeyName, type MFAState, type Passkey } from "../types.gen.js";
import { createPasskey, passkeysSupported } from "../webauthn.js";
import { ConfirmPassword } from "./confirm-password.js";
import { RecoveryCodes } from "./recovery-codes.js";
import { Rows } from "./rows.js";

type Open = { action: "add" } | { action: "rename" | "remove"; passkey: Passkey };

/** The account's passkeys: each signs in alone, or passes as the second factor after the password. */
export function Passkeys({ state }: { state: MFAState }) {
  const { t } = useT();
  const format = useFormat();
  const [open, setOpen] = useState<Open | null>(null);
  const changed = useMFAChanged();
  const close = () => {
    setOpen(null);
    void changed();
  };
  const none = state.passkeys.length === 0;
  const usable = !!useAuthState().data?.passkeys && passkeysSupported();
  return (
    <Rows>
      <div className="space-y-3">
        <SettingRow
          label={t("passkeys.title")}
          value={none && t("passkeys.none")}
          hint={
            <>
              {none && t("passkeys.description")}
              {/* With the app on, its row counts them. */}
              {!none && !state.totp && <span className={state.recoveryCodes <= 3 ? "text-warning" : undefined}>{t("passkeys.codesLeft", { count: state.recoveryCodes })}</span>}
              {!usable && <span className="block text-warning">{t("passkeys.unavailable")}</span>}
            </>
          }
        >
          <Button
            size="sm"
            variant="outline"
            aria-label={t("passkeys.add")}
            className={none ? "text-primary" : undefined}
            disabled={!usable}
            onClick={() => setOpen({ action: "add" })}
          >
            <Plus data-icon="inline-start" />
            {t("common.add")}
          </Button>
        </SettingRow>
        {!none && (
          <ul aria-label={t("passkeys.title")} className="divide-y rounded-lg border">
            {state.passkeys.map((p) => (
              <li key={p.id} className="flex items-center gap-3 px-3 py-2.5">
                <span className="flex size-9 shrink-0 items-center justify-center rounded-lg bg-muted [&>svg]:size-4">
                  <KeyRound />
                </span>
                <div className="min-w-0 flex-1">
                  <p className="truncate text-sm font-medium">{p.name}</p>
                  <p className="truncate text-xs text-muted-foreground">
                    {t("passkeys.added", { when: format.relative(p.createdAt) })} ·{" "}
                    {p.lastUsedAt ? t("passkeys.used", { when: format.relative(p.lastUsedAt) }) : t("passkeys.neverUsed")}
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
      </div>
      <Dialog open={open !== null} onOpenChange={(o) => !o && close()}>
        <DialogContent className="sm:max-w-md">
          {open?.action === "add" && <AddPasskey onDone={close} />}
          {open?.action === "rename" && <RenamePasskey passkey={open.passkey} onDone={close} />}
          {open?.action === "remove" && <RemovePasskey passkey={open.passkey} onDone={close} />}
        </DialogContent>
      </Dialog>
    </Rows>
  );
}

/** Names the passkey, takes the password, then has the browser make one; the account's first shows its recovery
 * codes. */
function AddPasskey({ onDone }: { onDone: () => void }) {
  const { t } = useT();
  const api = useApi();
  const passkeyError = usePasskeyError();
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
      description={t("passkeys.addDescription", { host: window.location.hostname })}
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
        maxLength={MaxPasskeyName}
        value={name}
        onChange={(e) => setName(e.target.value)}
      />
    </ConfirmPassword>
  );
}

function RenamePasskey({ passkey, onDone }: { passkey: Passkey; onDone: () => void }) {
  const { t } = useT();
  const api = useApi();
  const message = useErrorMessage();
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
        maxLength={MaxPasskeyName}
        value={name}
        onChange={(e) => setName(e.target.value)}
        aria-invalid={rename.isError || undefined}
        description={rename.isError ? message(rename.error) : undefined}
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
  const { t } = useT();
  const api = useApi();
  const message = useErrorMessage();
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
      error={remove.isError ? message(remove.error) : null}
      onSubmit={(password) => remove.mutate(password)}
    />
  );
}
