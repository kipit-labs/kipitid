import type { HowToStep } from "@kipit-labs/kipitidy/how-to";
import type { TFunction } from "i18next";
import { LogIn } from "lucide-react";
import type { ReactNode } from "react";

import { AuthentikIcon, GoogleIcon, KeycloakIcon, MicrosoftIcon } from "./brandIcons";

/** A well-known identity provider: where its issuer is and how to register kipitid there. "other" is any OpenID
 * Connect provider. Its strings are admin.providerPreset.<id>.*. */
export type ProviderPreset = {
  id: string;
  /** The name on the sign-in button, to start from. */
  name: string;
  icon: ReactNode;
  /** The issuer, when it is the same for everyone: the field is then hidden. */
  issuer?: string;
  issuerPlaceholder: string;
  matches: (issuer: string) => boolean;
  /** Where the provider's console is, for the first step. */
  console?: string;
  /** How many steps its guide has, and which one registers the redirect URI (it copies it). */
  steps: number;
  copyAt: number;
};

export const providerPresets: ProviderPreset[] = [
  {
    id: "google",
    name: "Google",
    icon: <GoogleIcon />,
    issuer: "https://accounts.google.com",
    issuerPlaceholder: "https://accounts.google.com",
    matches: (i) => i.startsWith("https://accounts.google.com"),
    console: "https://console.cloud.google.com/apis/credentials",
    steps: 3,
    copyAt: 1,
  },
  {
    id: "microsoft",
    name: "Microsoft",
    icon: <MicrosoftIcon />,
    issuerPlaceholder: "https://login.microsoftonline.com/<tenant ID>/v2.0",
    matches: (i) => i.startsWith("https://login.microsoftonline.com/"),
    console: "https://entra.microsoft.com/#view/Microsoft_AAD_RegisteredApps/ApplicationsListBlade",
    steps: 3,
    copyAt: 0,
  },
  {
    id: "authentik",
    name: "Authentik",
    icon: <AuthentikIcon className="text-[#FD4B2D]" />,
    issuerPlaceholder: "https://auth.example.com/application/o/kipitid/",
    matches: (i) => i.includes("/application/o/"),
    steps: 3,
    copyAt: 0,
  },
  {
    id: "keycloak",
    name: "Keycloak",
    icon: <KeycloakIcon />,
    issuerPlaceholder: "https://keycloak.example.com/realms/company",
    matches: (i) => i.includes("/realms/"),
    steps: 3,
    copyAt: 1,
  },
  {
    id: "other",
    name: "",
    icon: <LogIn />,
    issuerPlaceholder: "https://id.example.com",
    matches: () => true,
    steps: 2,
    copyAt: 0,
  },
];

export const presetFor = (issuer: string) => providerPresets.find((p) => p.matches(issuer))!;

/** The preset's setup steps: the one that registers the redirect URI copies it, the first opens the console. */
export function guide(p: ProviderPreset, t: TFunction, redirectURI: string): HowToStep[] {
  return Array.from({ length: p.steps }, (_, i) => {
    const key = `admin.providerPreset.${p.id}`;
    return {
      title: t(`${key}.step${i + 1}`),
      text: t(`${key}.step${i + 1}Text`),
      link: i === 0 && p.console ? { href: p.console, label: t(`${key}.console`) } : undefined,
      copy: i === p.copyAt ? redirectURI : undefined,
    };
  });
}
