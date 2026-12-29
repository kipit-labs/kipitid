import { useState } from "react";
import { Button } from "@kipit-labs/kipitidy/button";
import { FloatingInput } from "@kipit-labs/kipitidy/floating-input";
import { OtpInput } from "@kipit-labs/kipitidy/otp-input";

import { useT } from "./t.js";

/** A second factor's code: six boxes for the app's, a plain field for a recovery code, and a link between the two when
 * both are accepted. */
export function CodeField({
  app,
  recovery,
  value,
  onChange,
  onComplete,
  error,
}: {
  app: boolean;
  recovery: boolean;
  value: string;
  onChange: (value: string) => void;
  /** The app's sixth digit was entered; not called for a recovery code. */
  onComplete?: (value: string) => void;
  error?: string | null;
}) {
  const { t } = useT();
  const [byRecovery, setByRecovery] = useState(false);
  const boxes = app && !byRecovery;
  // Proton Pass can take the field for a username, in French at least, unless both say otp.
  const field = { id: "otp", name: "otp", label: t("mfa.code"), required: true, autoFocus: true, value, error };
  return (
    <div className="space-y-2">
      {boxes ? (
        <OtpInput {...field} description={t("mfa.appHint")} onValueChange={onChange} onComplete={onComplete} />
      ) : (
        <FloatingInput
          {...field}
          description={t("mfa.recoveryHint")}
          autoComplete="one-time-code"
          autoCapitalize="none"
          spellCheck={false}
          maxLength={19}
          onChange={(e) => onChange(e.target.value)}
          inputClassName="font-mono tracking-widest"
        />
      )}
      {app && recovery && (
        <Button
          type="button"
          variant="link"
          className="h-auto p-0"
          onClick={() => {
            setByRecovery(boxes);
            onChange("");
          }}
        >
          {boxes ? t("mfa.useRecovery") : t("mfa.useApp")}
        </Button>
      )}
    </div>
  );
}
