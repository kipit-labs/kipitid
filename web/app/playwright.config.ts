import { defineConfig, devices } from "@playwright/test";

import { BUCKET } from "./e2e/bucket";
import { MAIL_APP, SMTP_PORT } from "./e2e/mail";
import { PASSKEY_APP } from "./e2e/passkeys";
import { E2E_PORT as port, PROVISION_SECRET, RP, RP_CLIENT, RP_MFA_CLIENT, RP_OIDC_CLIENT, RP_RESTRICTED_CLIENT } from "./e2e/rp";

export const SETUP_TOKEN = "e2e-setup-token";

// UI tests drive the real app (Go binary, embedded build, SQLite) in a real browser: WebKit at phone size, as on the
// iPhone, and Chromium at desktop size. Run them with `make e2e`, which builds bin/kipitid first. Each run starts the
// server on a fresh database; each test deletes the accounts it made.
export default defineConfig({
  testDir: "e2e",
  testMatch: "*.e2e.ts",
  fullyParallel: true,
  forbidOnly: !!process.env.CI,
  retries: 0, // a flaky test is a bug to fix, not to retry
  reporter: process.env.CI ? [["list"], ["html", { open: "never" }]] : "list",
  globalSetup: "./e2e/global-setup.ts",
  use: {
    baseURL: `http://localhost:${port}`,
    trace: "retain-on-failure",
  },
  projects: [
    { name: "iphone", use: { ...devices["iPhone 13"] } },
    { name: "desktop", use: { ...devices["Desktop Chrome"] } },
  ],
  webServer: [{
    command: "rm -rf e2e-data && exec ../../bin/kipitid",
    url: `http://localhost:${port}/api/health`,
    reuseExistingServer: false,
    timeout: 120_000,
    env: {
      KIPITID_ADDR: `:${port}`,
      KIPITID_DATA_DIR: "e2e-data",
      KIPITID_APP_URL: `http://localhost:${port}`,
      KIPITID_SETUP_TOKEN: SETUP_TOKEN,
      // On, so the sign-up page can be tested; invites work either way (the API tests cover it off).
      KIPITID_REGISTRATION_ENABLED: "true",
      // Each test's browser says it is its own client (fixtures.ts), so the per-IP sign-in limiter, shared by every
      // test on localhost otherwise, counts each test apart.
      KIPITID_REAL_IP_HEADER: "X-Real-IP",
      KIPITID_TRUSTED_PROXIES: "127.0.0.1,::1",
      KIPITID_SMTP_HOST: "",
      KIPITID_S3_ENDPOINT: BUCKET.url,
      KIPITID_S3_BUCKET: BUCKET.name,
      KIPITID_S3_ACCESS_KEY_ID: BUCKET.key,
      KIPITID_S3_SECRET_ACCESS_KEY: BUCKET.secret,
      // The app e2e/rp.ts serves, signing in through kipitid; the secret key is for these tests only.
      KIPITID_CLIENTS: JSON.stringify([{ id: RP_CLIENT.id, profile: "kipit", secrets: [RP_CLIENT.secret],
        redirectURIs: [`${RP}/callback`], postLogoutRedirectURIs: [`${RP}/`], poke: `${RP}/api/kipitid/poke` },
        { id: RP_OIDC_CLIENT.id, profile: "oidc", name: "Gallery", secrets: [RP_OIDC_CLIENT.secret], redirectURIs: [`${RP}/callback`],
          postLogoutRedirectURIs: [`${RP}/`] },
        { id: RP_RESTRICTED_CLIENT.id, profile: "oidc", name: "Vault", skipConsent: true, restricted: true, groups: ["user"],
          secrets: [RP_RESTRICTED_CLIENT.secret], redirectURIs: [`${RP}/callback`] },
        { id: RP_MFA_CLIENT.id, profile: "oidc", name: "Locker", skipConsent: true, mfa: true, secrets: [RP_MFA_CLIENT.secret],
          redirectURIs: [`${RP}/callback`] }]),
      KIPITID_SECRET_KEY: "AGE-SECRET-KEY-1DS9GU848SK2K0Q34SV3975MSWNHNQ7CMD9VTN9ADDTDDARF4DE7QTL5D9R",
      KIPITID_PROVISION_SECRET: PROVISION_SECRET,
    },
  }, {
    // The same, sending email to e2e/mail.ts: sign-up then goes by an emailed link.
    command: "rm -rf e2e-mail-data && exec ../../bin/kipitid",
    url: `${MAIL_APP}/api/health`,
    reuseExistingServer: false,
    timeout: 120_000,
    env: {
      KIPITID_ADDR: `:${new URL(MAIL_APP).port}`,
      KIPITID_DATA_DIR: "e2e-mail-data",
      KIPITID_APP_URL: MAIL_APP,
      KIPITID_SETUP_TOKEN: SETUP_TOKEN,
      KIPITID_REGISTRATION_ENABLED: "true",
      KIPITID_REAL_IP_HEADER: "X-Real-IP",
      KIPITID_TRUSTED_PROXIES: "127.0.0.1,::1",
      KIPITID_SMTP_HOST: "127.0.0.1",
      KIPITID_SMTP_PORT: String(SMTP_PORT),
      KIPITID_SMTP_FROM: "kipitid@e2e.test",
      KIPITID_SECRET_KEY: "AGE-SECRET-KEY-1DS9GU848SK2K0Q34SV3975MSWNHNQ7CMD9VTN9ADDTDDARF4DE7QTL5D9R",
    },
  }, {
    // Passkey-only (e2e/passkeys.ts), without email: accounts are made with a passkey and sign in with it.
    command: "rm -rf e2e-passkey-data && exec ../../bin/kipitid",
    url: `${PASSKEY_APP}/api/health`,
    reuseExistingServer: false,
    timeout: 120_000,
    env: {
      KIPITID_ADDR: `:${new URL(PASSKEY_APP).port}`,
      KIPITID_DATA_DIR: "e2e-passkey-data",
      KIPITID_APP_URL: PASSKEY_APP,
      KIPITID_PASSWORDS: "false",
      KIPITID_SETUP_TOKEN: SETUP_TOKEN,
      KIPITID_REGISTRATION_ENABLED: "true",
      KIPITID_REAL_IP_HEADER: "X-Real-IP",
      KIPITID_TRUSTED_PROXIES: "127.0.0.1,::1",
      KIPITID_SMTP_HOST: "",
      KIPITID_SECRET_KEY: "AGE-SECRET-KEY-1DS9GU848SK2K0Q34SV3975MSWNHNQ7CMD9VTN9ADDTDDARF4DE7QTL5D9R",
    },
  }],
});
