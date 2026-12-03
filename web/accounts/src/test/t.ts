import { createInstance, type TFunction } from "i18next";

import { accountsNamespace, accountsResources } from "../i18n/index.js";

/** The accounts namespace's t in lng, for the functions that take one. */
export function testT(lng = "en"): TFunction {
  const i18n = createInstance();
  void i18n.init({
    lng,
    ns: [accountsNamespace],
    defaultNS: accountsNamespace,
    resources: Object.fromEntries(Object.entries(accountsResources).map(([l, r]) => [l, { [accountsNamespace]: r }])),
    initAsync: false,
    interpolation: { escapeValue: false },
  });
  return i18n.t;
}
