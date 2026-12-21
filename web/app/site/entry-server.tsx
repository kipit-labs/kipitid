import { renderToStaticMarkup } from "react-dom/server";

import { Page } from "./Page";
import { texts, type Lang } from "./texts";

/** Each language's page, for scripts/pages.mjs. */
export const pages = (Object.keys(texts) as Lang[]).map((lang) => ({
  lang,
  title: texts[lang].title,
  description: texts[lang].description,
  body: renderToStaticMarkup(<Page lang={lang} />),
}));
