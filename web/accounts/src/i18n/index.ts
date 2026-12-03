import { en } from "./en.js";
import { fr } from "./fr.js";

/** The i18next namespace of the account strings. */
export const accountsNamespace = "accounts";

/** The account catalogs by language: i18n.addResourceBundle(lng, accountsNamespace, accountsResources[lng]). */
export const accountsResources = { en, fr };

/** The languages the package speaks, by their own name. */
export const languages = { en: "English", fr: "Français" } as const;
