import { useMutation } from "@tanstack/react-query";
import { useRef, type ReactNode } from "react";
import { useTranslation } from "react-i18next";
import { Button } from "@kipit-labs/kipitidy/button";
import { SettingRow } from "@kipit-labs/kipitidy/settings-group";

import { errorMessage } from "@/lib/errors";

/** A logo's row: a PNG or JPEG, which the server shrinks and re-encodes. Saved as it is picked. */
export function LogoPicker<T>({ preview, hint, has, upload: send, remove: drop, onSaved }: {
  preview: ReactNode;
  hint: string;
  /** Whether there is one to change or remove. */
  has: boolean;
  upload: (file: File) => Promise<T>;
  remove: () => Promise<T>;
  onSaved: (r: T) => void;
}) {
  const { t } = useTranslation();
  const input = useRef<HTMLInputElement>(null);
  const upload = useMutation({ meta: { error: false }, mutationFn: send, onSuccess: onSaved });
  const remove = useMutation({ meta: { error: t("admin.saveFailed") }, mutationFn: drop, onSuccess: onSaved });
  return (
    <SettingRow
      label={t("admin.logo")}
      value={preview}
      hint={
        upload.isError ? (
          <span role="alert" className="text-destructive">
            {errorMessage(upload.error)}
          </span>
        ) : (
          hint
        )
      }
    >
      <div className="flex flex-wrap justify-end gap-2">
        <input
          ref={input}
          type="file"
          accept="image/png,image/jpeg"
          aria-label={t("admin.logoFile")}
          className="hidden"
          onChange={(e) => {
            const file = e.target.files?.[0];
            if (file) upload.mutate(file);
            e.target.value = "";
          }}
        />
        {has && (
          <Button type="button" size="sm" variant="outline" aria-label={t("admin.logoRemove")} loading={remove.isPending} onClick={() => remove.mutate()}>
            {t("account.pictureRemove")}
          </Button>
        )}
        <Button type="button" size="sm" variant="outline" loading={upload.isPending} onClick={() => input.current?.click()}>
          {t(has ? "account.pictureChange" : "account.pictureAdd")}
        </Button>
      </div>
    </SettingRow>
  );
}
