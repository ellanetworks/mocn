import { afterEach, describe, expect, it, vi } from "vitest";
import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import App from "@/App";
import { RoleID } from "@/queries/users";
import { page } from "@/test/fixtures";
import { makeToken } from "@/test/jwt";
import { json, renderWithClient, stubApi } from "@/test/render";
import { rememberReturnPath, returnPath } from "@/utils/returnPath";

const serve = (role: RoleID | null = RoleID.Admin, logoutURL?: string) => {
  let session = role;
  vi.stubGlobal(
    "fetch",
    vi.fn(
      stubApi({
        "/api/v1/auth/refresh": () =>
          session === null
            ? json(401, { error: "No valid session" })
            : json(200, {
                result: { token: makeToken("user@example.com", session) },
              }),
        "/api/v1/auth/logout": () => {
          session = null;
          return logoutURL
            ? json(200, { result: { redirect_url: logoutURL } })
            : new Response(null, { status: 204 });
        },
        "/api/v1/status": () =>
          json(200, { result: { version: "v0.0.1", initialized: true } }),
        "/api/v1/users": () =>
          json(200, {
            result: page([{ email: "user@example.com", role_id: role }]),
          }),
        "/api/v1/users/me": () =>
          json(200, { result: { email: "user@example.com", role_id: role } }),
        "/api/v1/users/me/api-tokens": () => json(200, { result: page([]) }),
        "/api/v1/metrics": () => new Response("", { status: 200 }),
        "/api/v1/operators": () => json(200, { result: { items: [] } }),
        "/api/v1/radios": () => json(200, { result: page([]) }),
        "/api/v1/radio-allowlist": () => json(200, { result: page([]) }),
        "/api/v1/radio-admission": () =>
          json(200, { result: { mode: "open" } }),
      }),
    ),
  );
};

const renderAt = (path: string) =>
  renderWithClient(
    <MemoryRouter initialEntries={[path]}>
      <App />
    </MemoryRouter>,
  );

afterEach(() => {
  vi.unstubAllGlobals();
  sessionStorage.clear();
});

describe("App", () => {
  it("renders the top bar, the navigation and the footer", async () => {
    serve();
    renderAt("/users");

    expect(
      await screen.findByRole("img", { name: "Ella MOCN Logo" }),
    ).toBeInTheDocument();
    expect(screen.getByRole("banner")).toHaveTextContent("Ella MOCN");
    expect(
      within(screen.getByRole("navigation", { name: "Main" }))
        .getAllByRole("link")
        .map((link) => [link.textContent, link.getAttribute("href")]),
    ).toEqual([
      ["Dashboard", "/dashboard"],
      ["Radios", "/radios"],
      ["Radio Allowlist", "/radio-allowlist"],
      ["Operators", "/operators"],
      ["Users", "/users"],
      ["Single Sign-On", "/single-sign-on"],
    ]);
    const nav = within(screen.getByRole("navigation", { name: "Main" }));
    const system = nav.getByText("System");
    expect(
      system.compareDocumentPosition(nav.getByRole("link", { name: "Radios" })),
    ).toBe(Node.DOCUMENT_POSITION_PRECEDING);
    expect(
      system.compareDocumentPosition(nav.getByRole("link", { name: "Users" })),
    ).toBe(Node.DOCUMENT_POSITION_FOLLOWING);
    expect(screen.getByRole("main")).toBeInTheDocument();
    expect(screen.getByRole("contentinfo")).toBeInTheDocument();

    const docs = screen.getByRole("link", { name: "Documentation" });
    expect(docs).toHaveAttribute("href", "https://docs.ellanetworks.com/mocn/");
    expect(docs).toHaveAttribute("target", "_blank");

    const bug = screen.getByRole("link", { name: "Report a bug" });
    expect(bug).toHaveAttribute(
      "href",
      "https://github.com/ellanetworks/mocn/issues/new/choose",
    );
    expect(bug).toHaveAttribute("target", "_blank");
  });

  it("opens the Dashboard by default", async () => {
    serve();
    renderAt("/");

    expect(
      await screen.findByRole("heading", { level: 1, name: "Dashboard" }),
    ).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Dashboard" })).toHaveAttribute(
      "aria-current",
      "page",
    );
    expect(document.title).toBe("Dashboard · Ella MOCN");
  });

  it("returns to the page asked for before single sign-on", async () => {
    serve();
    rememberReturnPath("/operators");
    renderAt("/");

    expect(
      await screen.findByRole("heading", { level: 1, name: "Operators (0)" }),
    ).toBeInTheDocument();
    expect(returnPath()).toBeUndefined();
  });

  it("opens the home page when the page asked for is not allowed", async () => {
    serve(RoleID.ReadOnly);
    rememberReturnPath("/users");
    renderAt("/");

    expect(
      await screen.findByRole("heading", { level: 1, name: "Dashboard" }),
    ).toBeInTheDocument();
  });

  it("forgets a page asked for long ago", async () => {
    serve();
    sessionStorage.setItem(
      "mocn.returnPath",
      JSON.stringify({ path: "/operators", at: Date.now() - 11 * 60_000 }),
    );
    renderAt("/");

    expect(
      await screen.findByRole("heading", { level: 1, name: "Dashboard" }),
    ).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Dashboard" })).toHaveAttribute(
      "aria-current",
      "page",
    );
    expect(document.title).toBe("Dashboard · Ella MOCN");
  });

  it("goes to the login page without a session", async () => {
    serve(null);
    renderAt("/users");

    expect(
      await screen.findByRole("heading", { level: 1, name: "Login" }),
    ).toBeInTheDocument();
  });

  it("shows a Read Only user the Dashboard and not Users", async () => {
    serve(RoleID.ReadOnly);
    renderAt("/users");

    expect(
      await screen.findByRole("heading", { level: 1, name: "Dashboard" }),
    ).toBeInTheDocument();
    expect(
      within(screen.getByRole("navigation", { name: "Main" }))
        .getAllByRole("link")
        .map((link) => link.textContent),
    ).toEqual(["Dashboard", "Radios", "Radio Allowlist", "Operators"]);
    expect(
      within(screen.getByRole("navigation", { name: "Main" })).queryByText(
        "System",
      ),
    ).not.toBeInTheDocument();
  });

  it("shows a Read Only user the Operators", async () => {
    serve(RoleID.ReadOnly);
    renderAt("/operators");

    expect(
      await screen.findByRole("heading", { level: 1, name: "Operators (0)" }),
    ).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "Operators" })).toHaveAttribute(
      "aria-current",
      "page",
    );
  });

  it.each([RoleID.Admin, RoleID.NetworkManager, RoleID.ReadOnly])(
    "shows role %i the Radios",
    async (role) => {
      serve(role);
      renderAt("/radios");

      expect(
        await screen.findByRole("heading", { level: 1, name: "Radios (0)" }),
      ).toBeInTheDocument();
      expect(screen.getByRole("link", { name: "Radios" })).toHaveAttribute(
        "aria-current",
        "page",
      );
    },
  );

  it.each([RoleID.Admin, RoleID.NetworkManager, RoleID.ReadOnly])(
    "shows role %i the Radio Allowlist",
    async (role) => {
      serve(role);
      renderAt("/radio-allowlist");

      expect(
        await screen.findByRole("heading", {
          level: 1,
          name: "Radio Allowlist (0)",
        }),
      ).toBeInTheDocument();
      expect(
        screen.getByRole("link", { name: "Radio Allowlist" }),
      ).toHaveAttribute("aria-current", "page");
      expect(screen.getByRole("link", { name: "Radios" })).not.toHaveAttribute(
        "aria-current",
      );
    },
  );

  it("opens the profile from the account menu", async () => {
    serve();
    renderAt("/users");

    fireEvent.click(
      await screen.findByRole("button", { name: "Account menu" }),
    );
    fireEvent.click(screen.getByRole("menuitem", { name: "Profile" }));

    expect(
      await screen.findByRole("heading", { level: 1, name: "Profile" }),
    ).toBeInTheDocument();
  });

  it("logs out at the identity provider after a single sign-on session", async () => {
    const assign = vi.fn();
    vi.spyOn(window, "location", "get").mockReturnValue({
      ...window.location,
      assign,
    });
    serve(RoleID.Admin, "https://idp.example.com/logout?client_id=mocn");
    renderAt("/users");

    fireEvent.click(
      await screen.findByRole("button", { name: "Account menu" }),
    );
    fireEvent.click(screen.getByRole("menuitem", { name: "Log Out" }));

    await waitFor(() =>
      expect(assign).toHaveBeenCalledWith(
        "https://idp.example.com/logout?client_id=mocn",
      ),
    );
    vi.restoreAllMocks();
  });

  it("logs out from the account menu", async () => {
    serve();
    renderAt("/users");

    fireEvent.click(
      await screen.findByRole("button", { name: "Account menu" }),
    );
    expect(screen.getByText("user@example.com")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("menuitem", { name: "Log Out" }));

    expect(
      await screen.findByRole("heading", { level: 1, name: "Login" }),
    ).toBeInTheDocument();
    await waitFor(() =>
      expect(
        vi
          .mocked(fetch)
          .mock.calls.some(
            ([input]) => String(input) === "/api/v1/auth/logout",
          ),
      ).toBe(true),
    );
  });
});
