import { useTranslation } from "react-i18next";
import { Link } from "react-router";

import { canOpenApp } from "./visitor";

const link = "font-medium whitespace-nowrap underline underline-offset-4";

/** Says the app is the website's demo, and leads to the made-up app that signs in with it. Free of the demo's server,
 * so other builds drop it. */
export function DemoBanner() {
  const { t } = useTranslation();
  return (
    <p className="shrink-0 bg-primary px-4 py-1.5 text-center text-sm text-primary-foreground">
      {t("demo.banner")}{" "}
      {canOpenApp() && (
        <Link to="/recipes" className={link}>
          {t("demo.openApp")}
        </Link>
      )}{" "}
      <a href="https://github.com/kipit-labs/kipitid#quick-start" className={`ml-2 ${link}`}>
        {t("demo.install")}
      </a>
    </p>
  );
}
