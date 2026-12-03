import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import { Members } from "./admin/members.js";
import type { Fetcher } from "./api.js";
import { accountsKeys } from "./state.js";
import { renderAccounts } from "./test/render.js";

class AppError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
  ) {
    super("app error");
  }
}

describe("the app's fetcher", () => {
  it("makes the requests, and an error asking to confirm it's you turns the pages to it", async () => {
    const fetcher = vi.fn(async () => {
      throw new AppError(403, "reauth_required");
    });
    const { qc } = renderAccounts(<Members />, { config: { fetcher } });
    expect(await screen.findByRole("alert")).toHaveTextContent("Sign in again at the provider first.");
    expect(fetcher).toHaveBeenCalledWith("/api/admin/users", {});
    expect(qc.getQueryData(accountsKeys.stepUp)).toBe("reauth_required");
  });

  it("retries a list that failed", async () => {
    let n = 0;
    const fetcher: Fetcher = async <T,>() => {
      if (n++ === 0) throw new TypeError("offline");
      return [] as T;
    };
    renderAccounts(<Members />, { config: { fetcher } });
    expect(await screen.findByRole("alert")).toHaveTextContent("Check your connection");
    await userEvent.click(screen.getByRole("button", { name: "Try again" }));
    expect(await screen.findByText("Nobody matches.")).toBeInTheDocument();
  });
});
