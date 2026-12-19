import type { ReactNode } from "react";
import { PageHeader } from "@kipit-labs/kipitidy/page-header";

import { useAccounts, type AccountsPageParts } from "./context.js";

/** A signed-in page, laid out by the app's `page` when it has one, else the kit's PageHeader over the content.
 * `before` sits above the title block, or opens the content; `className` is the default layout's. */
export function Page({ before, className = "space-y-6", children, ...parts }: AccountsPageParts & { before?: ReactNode; className?: string }) {
  const { page } = useAccounts();
  if (page)
    return page({
      ...parts,
      children: (
        <>
          {before}
          {children}
        </>
      ),
    });
  return (
    <div className={className}>
      {before}
      <PageHeader title={parts.title} description={parts.description} actions={parts.actions} />
      {children}
    </div>
  );
}
