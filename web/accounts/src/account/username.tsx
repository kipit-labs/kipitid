import { useMutation } from "@tanstack/react-query";
import { useState } from "react";
import { toast } from "sonner";
import { Button } from "@kipit-labs/kipitidy/button";
import { ConfirmDialog } from "@kipit-labs/kipitidy/confirm-dialog";
import { FloatingInput } from "@kipit-labs/kipitidy/floating-input";
import { Section } from "@kipit-labs/kipitidy/section";

import { useErrorMessage } from "../errors.js";
import { useApi, useMe, useSetMe } from "../state.js";
import { useT } from "../t.js";

/** The name others know the person by. Picking the first one saves at once; a rename warns first: warning, the app's
 * own words, else the package's. */
export function UsernameSection({ warning }: { warning?: string }) {
  const { t } = useT();
  const api = useApi();
  const me = useMe();
  const setMe = useSetMe();
  const errorMessage = useErrorMessage();
  const [username, setUsername] = useState(me.username ?? "");
  const save = useMutation({
    meta: { error: false },
    mutationFn: (name: string) => api.setUsername(name),
    onSuccess: (user) => {
      setMe(user);
      setUsername(user.username ?? "");
      toast.success(t("account.usernameSaved"));
    },
  });
  const changed = username.trim() !== "" && username.trim().toLowerCase() !== me.username;
  return (
    <Section title={t("account.username")} description={t("account.usernameDescription")}>
      <FloatingInput
        label={t("account.username")}
        autoComplete="username"
        autoCapitalize="none"
        spellCheck={false}
        value={username}
        onChange={(e) => setUsername(e.target.value)}
      />
      {save.isError && (
        <p role="alert" className="text-sm text-destructive">
          {errorMessage(save.error)}
        </p>
      )}
      {me.username ? (
        <ConfirmDialog
          trigger={
            <Button disabled={!changed} loading={save.isPending}>
              {t("account.usernameChange")}
            </Button>
          }
          title={t("account.usernameConfirmTitle", { username: username.trim().toLowerCase() })}
          description={warning ?? t("account.usernameConfirm")}
          confirmLabel={t("account.usernameChange")}
          cancelLabel={t("common.cancel")}
          destructive={false}
          onConfirm={() => save.mutate(username)}
        />
      ) : (
        <Button disabled={!changed} loading={save.isPending} onClick={() => save.mutate(username)}>
          {t("account.usernameSave")}
        </Button>
      )}
    </Section>
  );
}
