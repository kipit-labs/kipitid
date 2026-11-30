import { expect, heading, path, PASSWORD, test } from "./fixtures";
import { linkMailedTo, MAIL_APP } from "./mail";

// On a server sending email, signing up mails a link; the account is made, signed in, when it is opened, once.
test("signing up verifies the email by a link", async ({ guest }) => {
  const email = `e2e-${crypto.randomUUID()}@e2e.test`;
  await guest.goto(`${MAIL_APP}/register`);
  const username = `cy${email.slice(4, 12)}`;
  await guest.getByLabel("Name", { exact: true }).fill("Cy");
  await guest.getByLabel("Username").fill(username.toUpperCase());
  await guest.getByLabel("Email").fill(email);
  await guest.getByLabel("Password").fill(PASSWORD);
  await guest.getByRole("button", { name: "Create account" }).click();
  await expect(guest.getByRole("status")).toHaveText(`A link to finish your account is on its way to ${email}. It works for a day.`);

  const link = MAIL_APP + path(await linkMailedTo(email));
  await guest.goto(link);
  await expect(heading(guest, "Confirm your email")).toBeVisible();
  // The token is off the address bar once read.
  expect(new URL(guest.url()).hash).toBe("");
  await guest.getByRole("button", { name: "Confirm and sign in" }).click();
  await expect(heading(guest, "Account")).toBeVisible();
  await expect(guest.getByRole("textbox", { name: "Username" })).toHaveValue(username);
  await expect(guest.getByRole("main").getByText(email)).toBeVisible();

  const res = await guest.request.delete(`${MAIL_APP}/api/me`, { data: { password: PASSWORD } });
  expect(res.status()).toBe(204);
  await guest.goto(link);
  await guest.getByRole("button", { name: "Confirm and sign in" }).click();
  await expect(guest.getByRole("alert")).toHaveText("This link is invalid, used or expired: sign up again.");
});
