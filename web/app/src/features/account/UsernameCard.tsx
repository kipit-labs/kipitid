import { useMutation, useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { useTranslation } from "react-i18next";
import { toast } from "sonner";
import { Button } from "@kipit-labs/kipitidy/button";
import { ConfirmDialog } from "@kipit-labs/kipitidy/confirm-dialog";
import { FloatingInput } from "@kipit-labs/kipitidy/floating-input";
import { Section } from "@kipit-labs/kipitidy/section";

import { api, type User } from "@/lib/api";
import { appsQuery, useSetMe } from "@/lib/auth";
import { errorMessage } from "@/lib/errors";

/** The name the apps know the person by. Picking the first one saves at once; a rename warns first, naming the apps
 * they use: an app keeping people by their username sees a new person. */
export function UsernameCard({ me }: { me: User }) {
  const { t } = useTranslation();
  const setMe = useSetMe();
  const [username, setUsername] = useState(me.username ?? "");
  const apps = useQuery({ ...appsQuery, enabled: !!me.username }).data ?? [];
  const save = useMutation({
    meta: { error: false },
    mutationFn: api.setUsername,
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
          description={
            apps.length
              ? t("account.usernameConfirmApps", { apps: apps.map((a) => a.name).join(", ") })
              : t("account.usernameConfirm")
          }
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
