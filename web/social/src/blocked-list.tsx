import { useTranslation } from "react-i18next";
import { PersonRow } from "@kipit-labs/kipitidy/person-row";
import { Section } from "@kipit-labs/kipitidy/section";

import { BlockButton } from "./block-button.js";
import { useNamed, usePicture } from "./context.js";
import { useBlocks } from "./hooks.js";

/** The people the viewer blocked, each with Unblock; nothing while there are none. ConnectionsList ends with it. */
export function BlockedList() {
  const { t } = useTranslation("social");
  const named = useNamed();
  const picture = usePicture();
  const blocks = useBlocks().data;
  if (!blocks?.length) return null;
  return (
    <Section title={t("blocks.list")}>
      <ul aria-label={t("blocks.list")} className="divide-y">
        {blocks.map((p) => (
          <li key={p.id} className="flex flex-wrap items-center justify-end gap-x-3 gap-y-1.5 py-1.5">
            <div className="min-w-0 flex-[1_1_12rem]">
              <PersonRow person={named(p)} src={picture(p)} />
            </div>
            <BlockButton person={p} relation="blocked" />
          </li>
        ))}
      </ul>
    </Section>
  );
}
