import { useMutation } from "@tanstack/react-query";
import { useState } from "react";
import { toast } from "sonner";
import { Button } from "@kipit-labs/kipitidy/button";
import { DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@kipit-labs/kipitidy/dialog";
import { FloatingInput } from "@kipit-labs/kipitidy/floating-input";

import { useErrorMessage } from "../errors.js";
import { useApi, useMe, useSetMe } from "../state.js";
import { useT } from "../t.js";
import { EditRow, Rows } from "./rows.js";

/** The name others know the person by. Its dialog says what picking the first one means, and warns before a rename:
 * warning, the app's own words, else the package's. */
export function UsernameSection({ warning }: { warning?: string }) {
  const { t } = useT();
  const me = useMe();
  const title = me.username ? t("account.usernameChange") : t("account.usernameChoose");
  return (
    <Rows>
      <EditRow label={t("account.username")} value={me.username} action={title} shown={me.username ? undefined : title}>
        {(close) => <ChangeUsername title={title} description={me.username ? (warning ?? t("account.usernameConfirm")) : t("account.usernameDescription")} onDone={close} />}
      </EditRow>
    </Rows>
  );
}

function ChangeUsername({ title, description, onDone }: { title: string; description: string; onDone: () => void }) {
  const { t } = useT();
  const api = useApi();
  const me = useMe();
  const setMe = useSetMe();
  const errorMessage = useErrorMessage();
  const [username, setUsername] = useState(me.username ?? "");
  const save = useMutation({
    meta: { error: false },
    mutationFn: () => api.setUsername(username),
    onSuccess: (user) => {
      setMe(user);
      toast.success(t("account.usernameSaved"));
      onDone();
    },
  });
  const changed = username.trim() !== "" && username.trim().toLowerCase() !== me.username;
  return (
    <form
      className="contents"
      onSubmit={(e) => {
        e.preventDefault();
        if (changed) save.mutate();
      }}
    >
      <DialogHeader>
        <DialogTitle>{title}</DialogTitle>
        <DialogDescription>{description}</DialogDescription>
      </DialogHeader>
      <FloatingInput
        label={t("account.username")}
        autoComplete="username"
        autoCapitalize="none"
        spellCheck={false}
        autoFocus
        value={username}
        onChange={(e) => setUsername(e.target.value)}
      />
      {save.isError && (
        <p role="alert" className="text-sm text-destructive">
          {errorMessage(save.error)}
        </p>
      )}
      <DialogFooter>
        <Button type="submit" disabled={!changed} loading={save.isPending}>
          {me.username ? t("account.usernameChange") : t("account.usernameSave")}
        </Button>
      </DialogFooter>
    </form>
  );
}
