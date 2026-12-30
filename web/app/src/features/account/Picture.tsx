import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useRef } from "react";
import { useTranslation } from "react-i18next";
import { Setting } from "@kipit-labs/accounts";
import { Button } from "@kipit-labs/kipitidy/button";

import { api, type User } from "@/lib/api";
import { authQuery, useMe } from "@/lib/auth";
import { squarePhoto, withUser } from "@/lib/picture";

/** The person's picture, to upload, replace or remove; nothing while the server keeps none (KIPITID_S3_ENDPOINT). The
 * profile's title shows it. */
export function Picture() {
  const { t } = useTranslation();
  const me = useMe();
  const qc = useQueryClient();
  const input = useRef<HTMLInputElement>(null);
  const meta = { error: t("account.saveFailed") };
  const onSuccess = (user: User) => qc.setQueryData(authQuery.queryKey, withUser(user));
  const upload = useMutation({ meta, mutationFn: async (file: File) => api.setPicture(await squarePhoto(file)), onSuccess });
  const remove = useMutation({ meta, mutationFn: api.removePicture, onSuccess });
  if (!useQuery(authQuery).data?.pictures) return null;
  return (
    <Setting label={t("account.picture")} hint={t("account.pictureHint")}>
      <div className="flex shrink-0 flex-wrap justify-end gap-2">
        {/* These types, not image/*: an iPhone then gives its photos as JPEG. */}
        <input
          ref={input}
          type="file"
          accept="image/png,image/jpeg,image/webp"
          aria-label={t("account.pictureFile")}
          className="hidden"
          onChange={(e) => {
            const file = e.target.files?.[0];
            if (file) upload.mutate(file);
            e.target.value = "";
          }}
        />
        {me.picture && (
          <Button size="sm" variant="outline" loading={remove.isPending} disabled={upload.isPending} onClick={() => remove.mutate()}>
            {t("account.pictureRemove")}
          </Button>
        )}
        <Button size="sm" variant="outline" loading={upload.isPending} disabled={remove.isPending} onClick={() => input.current?.click()}>
          {t(me.picture ? "account.pictureChange" : "account.pictureAdd")}
        </Button>
      </div>
    </Setting>
  );
}
