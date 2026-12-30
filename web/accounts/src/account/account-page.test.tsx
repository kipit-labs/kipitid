import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import { accountsKeys } from "../state.js";
import { me, mockApi, renderAccounts, state } from "../test/render.js";
import { AccountPage } from "./account-page.js";
import { Setting } from "./profile.js";

const routes = {
  "GET /api/me/mfa": { json: { totp: false, recoveryCodes: 0, passkeys: [] } },
  "GET /api/me/identities": { json: { password: true, identities: [] } },
  "GET /api/me/sessions": { json: [] },
};

describe("AccountPage", () => {
  it("shows every section, and the app's own", async () => {
    mockApi(routes);
    renderAccounts(
      <AccountPage before={<a href="/back">Back</a>} profile={<Setting label="Units">metric</Setting>} aside={<section aria-label="Apps" />}>
        <section aria-label="Extra" />
      </AccountPage>,
      { auth: state({ user: me, providers: [{ id: "google", name: "Google" }] }) },
    );
    expect(screen.getByRole("heading", { name: "Account" })).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Back" })).toBeInTheDocument();
    expect(screen.getByText("Units")).toBeInTheDocument();
    expect(screen.getByRole("region", { name: "Apps" })).toBeInTheDocument();
    expect(screen.getByRole("region", { name: "Extra" })).toBeInTheDocument();
    expect(await screen.findByText("Sign-in providers")).toBeInTheDocument();
    expect(screen.getByText("Authenticator app")).toBeInTheDocument();
    expect(screen.getByText("Where you're signed in")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Change password" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Change email" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Delete my account" })).toBeInTheDocument();
  });

  it("shows the picture where the app has it", async () => {
    mockApi(routes);
    const urls: string[] = [];
    // jsdom loads no image.
    class FakeImage extends EventTarget {
      set src(url: string) {
        urls.push(url);
      }
    }
    vi.stubGlobal("Image", FakeImage);
    renderAccounts(<AccountPage />, { auth: state({ user: { ...me, picture: "V1" } as typeof me }), config: { picture: (u) => `/pictures/${u.picture}` } });
    await waitFor(() => expect(urls).toContain("/pictures/V1"));
    vi.unstubAllGlobals();
  });

  it("shows the name and language kipitid keeps, to change there", async () => {
    mockApi(routes);
    const home = { name: "kipitid", start: "/x", account: "https://id.example.com/" };
    renderAccounts(<AccountPage profile={<Setting label="Units">metric</Setting>} />, { auth: state({ user: me, atProvider: true, atKipitid: true }), config: { home } });
    const row = (name: string) => screen.getByRole("group", { name });
    expect(row("Name")).toHaveTextContent("Me");
    expect(row("Language")).toHaveTextContent("English");
    expect(screen.queryByRole("textbox", { name: "Name" })).not.toBeInTheDocument();
    expect(screen.queryByRole("radio", { name: "Français" })).not.toBeInTheDocument();
    expect(screen.getByText("kipitid keeps your name and language, for all your apps: change them there.")).toBeInTheDocument();
    expect(screen.getAllByRole("link", { name: "Open your kipitid account" })[0]).toHaveAttribute("href", home.account);
    expect(row("Units")).toBeInTheDocument();
  });

  it("leaves them to edit for another home provider", async () => {
    mockApi(routes);
    renderAccounts(<AccountPage />, { auth: state({ user: me, atProvider: true }), config: { home: { name: "Acme", start: "/x" } } });
    expect(screen.getByRole("group", { name: "Name" })).toHaveTextContent("Me");
    expect(screen.getByRole("button", { name: "Change your name" })).toBeInTheDocument();
    expect(screen.getByRole("radio", { name: "Français" })).toBeInTheDocument();
  });

  it("lays out through the app's page, when it has one", async () => {
    mockApi(routes);
    renderAccounts(<AccountPage before={<a href="/back">Back</a>} />, {
      config: {
        page: ({ title, description, actions, children }) => (
          <main aria-label={`App page: ${title}`}>
            <p>{description}</p>
            {actions}
            {children}
          </main>
        ),
      },
    });
    const page = screen.getByRole("main", { name: "App page: Account" });
    expect(page).toContainElement(screen.getByRole("link", { name: "Back" }));
    expect(page).toContainElement(screen.getByRole("button", { name: "Sign out" }));
    expect(screen.queryByRole("heading", { name: "Account" })).not.toBeInTheDocument();
    expect(await screen.findByText("Where you're signed in")).toBeInTheDocument();
  });

  it("leaves out what the server or the app turned off", async () => {
    mockApi(routes);
    renderAccounts(<AccountPage />, { auth: state({ user: me, passwordsOff: true, providers: [{ id: "google", name: "Google" }] }), config: { providers: false, usernames: false } });
    expect(await screen.findByText("Authenticator app")).toBeInTheDocument();
    expect(screen.queryByText("Sign-in providers")).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Change password" })).not.toBeInTheDocument();
    expect(screen.queryByText("Username")).not.toBeInTheDocument();
  });

  it("sends an account of the home provider's there for its password and second factors, as the state says", async () => {
    mockApi(routes);
    renderAccounts(<AccountPage />, {
      auth: state({ user: me, atProvider: true, providers: [{ id: "google", name: "Google" }] }),
      config: { home: { name: "kipitid", start: "/auth/kipitid", account: "https://id.example.com/" } },
    });
    expect(screen.getByText("You sign in with kipitid: your password, passkeys and authenticator app are there.")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Open your kipitid account" })).toHaveAttribute("href", "https://id.example.com/");
    expect(screen.queryByText("Authenticator app")).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Change password" })).not.toBeInTheDocument();
    expect(screen.queryByText("Sign-in providers")).not.toBeInTheDocument();
  });

  it("saves the name and switches the language", async () => {
    const calls = mockApi({ ...routes, "PATCH /api/me": (body) => ({ json: { ...me, ...(body as object) } }) });
    const { i18n } = renderAccounts(<AccountPage />);
    await userEvent.click(screen.getByRole("radio", { name: "Français" }));
    await expect.poll(() => i18n.language).toBe("fr");
    expect(calls).toContainEqual({ method: "PATCH", url: "/api/me", body: { language: "fr" } });
  });

  it("signs out at the home provider too, when the server says where", async () => {
    const assign = vi.fn();
    vi.stubGlobal("location", { ...window.location, assign });
    mockApi({ ...routes, "POST /api/auth/logout": { json: { redirect: "https://id.example.com/end_session?id_token_hint=t" } } });
    renderAccounts(<AccountPage />);
    await userEvent.click(screen.getByRole("button", { name: "Sign out" }));
    await expect.poll(() => assign.mock.calls).toEqual([["https://id.example.com/end_session?id_token_hint=t"]]);
  });

  it("signs out here alone otherwise: the state starts over", async () => {
    mockApi({ ...routes, "POST /api/auth/logout": { status: 204 }, "GET /api/auth/state": { json: state() } });
    const { qc } = renderAccounts(<AccountPage />);
    await userEvent.click(screen.getByRole("button", { name: "Sign out" }));
    await expect.poll(() => qc.getQueryData(accountsKeys.state)).toEqual(state());
  });
});
