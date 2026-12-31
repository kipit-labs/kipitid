import type { Page } from "@playwright/test";

import { expect, heading, path, PASSWORD, test, toAccount } from "./fixtures";
import { linkMailedTo, MAIL_APP } from "./mail";

const address = () => `e2e-${crypto.randomUUID()}@e2e.test`;

async function changeTo(page: Page, email: string) {
  await page.getByRole("button", { name: "Change email" }).click();
  const dialog = page.getByRole("dialog", { name: "Change email" });
  await dialog.getByLabel("New email").fill(email);
  await dialog.getByLabel("Password").fill(PASSWORD);
  await dialog.getByRole("button", { name: "Change email" }).click();
}

// On a server sending email, the new address gets a link; opened signed out, it asks for the sign-in (still the old
// address) and then makes the change.
test("changes the email once the link sent to the new one is opened", async ({ guest }) => {
  const [email, next] = [address(), address()];
  const signUp = await guest.request.post(`${MAIL_APP}/api/auth/register`, {
    data: { email, name: "Di", username: `di${email.slice(4, 12)}`, password: PASSWORD },
  });
  expect(signUp.status()).toBe(202);
  await guest.goto(MAIL_APP + path(await linkMailedTo(email)));
  await guest.getByRole("button", { name: "Confirm and sign in" }).click();
  await toAccount(guest);
  await changeTo(guest, next);
  await expect(guest.getByText(`A link is on its way to ${next}.`)).toBeVisible();
  await expect(guest.getByRole("main").getByText(email)).toBeVisible();

  await guest.context().clearCookies();
  await guest.goto(MAIL_APP + path(await linkMailedTo(next)));
  await guest.getByLabel("Email").fill(email);
  await guest.getByLabel("Password").fill(PASSWORD);
  await guest.getByRole("button", { name: "Sign in", exact: true }).click();
  await expect(heading(guest, "Confirm your new email")).toBeVisible();
  await guest.getByRole("button", { name: "Use this email" }).click();
  await toAccount(guest);
  await expect(guest.getByRole("main").getByText(next)).toBeVisible();

  const res = await guest.request.delete(`${MAIL_APP}/api/me`, { data: { password: PASSWORD } });
  expect(res.status()).toBe(204);
});

test("changes it at once on a server sending no email", async ({ page, account }) => {
  await page.goto("/account");
  const next = address();
  await changeTo(page, next);
  await expect(page.getByText("Email changed.")).toBeVisible();
  await expect(page.getByRole("main").getByText(next)).toBeVisible();
  account.email = next;
});
