import type { ReactNode } from "react";
import { PageHeader } from "@kipit-labs/kipitidy/page-header";

import { useAccounts, type AccountsPageParts } from "./context.js";

/** A signed-in page, laid out by the app's `page` when it has one, else the kit's PageHeader over the content.
 * `before` sits above the title block, or opens the content; `header` takes the place of the PageHeader, or comes under
 * the app's title; `className` is the default layout's. */
export function Page({
  before,
  header,
  className = "space-y-6",
  children,
  ...parts
}: AccountsPageParts & { before?: ReactNode; header?: ReactNode; className?: string }) {
  const { page } = useAccounts();
  if (page)
    return page({
      ...parts,
      children: (
        <>
          {before}
          {header}
          {children}
        </>
      ),
    });
  return (
    <div className={className}>
      {before}
      {header ? (
        <header className="flex flex-wrap items-center justify-between gap-4">
          <h1 className="sr-only">{parts.title}</h1>
          <div className="min-w-0 flex-1 basis-60">{header}</div>
          {parts.actions}
        </header>
      ) : (
        <PageHeader title={parts.title} description={parts.description} actions={parts.actions} />
      )}
      {children}
    </div>
  );
}
