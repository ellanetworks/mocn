import { afterEach, describe, expect, it, vi } from "vitest";
import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import SignallingMessages from "@/pages/SignallingMessages";
import type { SignallingMessage } from "@/queries/signalling_messages";
import { hexDump } from "@/components/SignallingMessagePanel";
import { legGroups } from "@/utils/signallingMessages";
import {
  adminAuth,
  json,
  readOnlyAuth,
  renderWithClient,
  stubApi,
} from "@/test/render";

const RADIO = "eNB:001-01:MacroeNB-0019b";

const leg = {
  protocol: "S1AP" as const,
  local_address: "10.0.0.5:36412",
  remote_address: "10.0.1.20:36412",
  radio: null,
  radio_name: null,
  operator: null,
};

const MESSAGES: SignallingMessage[] = [
  {
    ...leg,
    id: 2,
    timestamp: "2026-12-08T15:04:05Z",
    message_type: "InitialUEMessage",
    side: "radio",
    direction: "received",
    radio: RADIO,
    radio_name: "enb-north",
    legs: [
      {
        ...leg,
        id: 3,
        timestamp: "2026-12-08T15:04:05Z",
        message_type: "InitialUEMessage",
        side: "core",
        direction: "sent",
        operator: "Operator A",
      },
    ],
  },
  {
    ...leg,
    id: 1,
    timestamp: "2026-12-08T15:04:00Z",
    message_type: "S1SetupRequest",
    side: "radio",
    direction: "received",
    radio: RADIO,
    legs: [
      {
        ...leg,
        id: 4,
        timestamp: "2026-12-08T15:04:00Z",
        message_type: "S1SetupResponse",
        side: "radio",
        direction: "sent",
        radio: RADIO,
      },
    ],
  },
  {
    ...leg,
    id: 0,
    timestamp: "2026-12-08T15:03:00Z",
    message_type: "S1SetupRequest",
    side: "core",
    direction: "sent",
    operator: "Operator B",
    legs: [],
  },
];

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

const serve = ({ capped = false } = {}) => {
  const fetch = vi.fn(
    stubApi({
      "/api/v1/signalling-messages": (_, init) =>
        init?.method === "DELETE"
          ? json(200, { result: { message: "Signalling messages cleared" } })
          : json(200, {
              result: {
                items: MESSAGES,
                page: 1,
                per_page: 25,
                total_count: capped ? 10000 : MESSAGES.length,
                total_count_capped: capped,
              },
            }),
      "/api/v1/radios": () =>
        json(200, {
          result: { items: [], page: 1, per_page: 100, total_count: 0 },
        }),
      "/api/v1/operators": () => json(200, { result: [] }),
      "/api/v1/signalling-messages/settings": () =>
        json(200, {
          result: {
            enabled: true,
            retention_days: 7,
            max_size_gb: 10,
            stored_bytes: 2048,
          },
        }),
      "/api/v1/signalling-messages/2": () =>
        json(200, {
          result: {
            ...MESSAGES[0],
            raw: "AAwAAQ==",
            legs: [{ ...MESSAGES[0].legs[0], raw: "AAwAAg==" }],
          },
        }),
    }),
  );
  vi.stubGlobal("fetch", fetch);
  return fetch;
};

const renderAt = (path: string, auth = adminAuth) =>
  renderWithClient(
    <MemoryRouter initialEntries={[path]}>
      <Routes>
        <Route path="/signalling-messages" element={<SignallingMessages />} />
      </Routes>
    </MemoryRouter>,
    auth,
  );

const rows = () =>
  within(screen.getByRole("grid", { name: "Signalling messages" }))
    .getAllByRole("row")
    .slice(1)
    .map((row) =>
      within(row)
        .getAllByRole("gridcell")
        .map((cell) => cell.textContent),
    );

describe("SignallingMessages", () => {
  it("shows the radio, the direction and the operator of each message", async () => {
    serve();
    renderAt("/signalling-messages");

    await screen.findByRole("grid", { name: "Signalling messages" });
    expect(
      screen.getAllByRole("columnheader").map((h) => h.textContent),
    ).toEqual([
      "Timestamp",
      "Protocol",
      "Message Type",
      "Radio",
      "Direction",
      "Operator",
    ]);
    expect(rows().map((r) => r.slice(1))).toEqual([
      ["S1AP (4G)", "InitialUEMessage", "enb-north", "", "Operator A"],
      ["S1AP (4G)", "S1SetupRequest", RADIO, "", "Ella MOCN"],
      ["S1AP (4G)", "S1SetupRequest", "Ella MOCN", "", "Operator B"],
    ]);
    expect(screen.getAllByLabelText("Radio to operator")).toHaveLength(3);
    expect(screen.getByRole("link", { name: "enb-north" })).toHaveAttribute(
      "href",
      "/radios/eNB%3A001-01%3AMacroeNB-0019b",
    );
    expect(screen.getByRole("link", { name: "Operator A" })).toHaveAttribute(
      "href",
      "/operators/Operator%20A",
    );
  });

  it("filters by the radio in the address", async () => {
    const fetch = serve();
    renderAt(`/signalling-messages?radio=${encodeURIComponent(RADIO)}`);

    await screen.findByRole("grid", { name: "Signalling messages" });
    const listed = fetch.mock.calls
      .map(([u]) => new URL(String(u), "http://mocn.test"))
      .filter((u) => u.pathname === "/api/v1/signalling-messages");
    expect(listed[0].searchParams.get("radio")).toBe(RADIO);
    expect(screen.getByRole("combobox", { name: "Radio" })).toHaveValue(RADIO);
  });

  it("filters by the direction in the list", async () => {
    const fetch = serve();
    renderAt("/signalling-messages");

    await screen.findByRole("grid", { name: "Signalling messages" });
    fireEvent.mouseDown(screen.getByRole("combobox", { name: "Direction" }));
    fireEvent.click(
      within(screen.getByRole("listbox")).getByText("Radio → Operator"),
    );

    await waitFor(() => {
      const last = fetch.mock.calls
        .map(([u]) => new URL(String(u), "http://mocn.test"))
        .filter((u) => u.pathname === "/api/v1/signalling-messages")
        .at(-1);
      expect(last?.searchParams.get("flow")).toBe("uplink");
      expect(last?.searchParams.has("side")).toBe(false);
      expect(last?.searchParams.has("direction")).toBe(false);
    });
  });

  it("says when more messages match than it counted", async () => {
    serve({ capped: true });
    renderAt("/signalling-messages");

    await screen.findByRole("grid", { name: "Signalling messages" });
    expect(screen.getByText("1–25 of 10,000+")).toBeInTheDocument();
  });

  it("moves a relative time range forward on each refresh", async () => {
    const fetch = serve();
    renderAt("/signalling-messages");
    const starts = () =>
      fetch.mock.calls
        .map(([u]) => new URL(String(u), "http://mocn.test"))
        .filter((u) => u.pathname === "/api/v1/signalling-messages")
        .map((u) => u.searchParams.get("start"))
        .filter((v) => v !== null);

    fireEvent.click(
      await screen.findByRole("button", { name: "Time range: Any time" }),
    );
    fireEvent.click(await screen.findByText("Last 5 minutes"));
    await waitFor(() => expect(starts()).toHaveLength(1));

    const later = Date.now() + 60_000;
    vi.spyOn(Date, "now").mockReturnValue(later);
    fireEvent.click(screen.getByRole("button", { name: "Pause" }));
    fireEvent.click(screen.getByRole("button", { name: "Live" }));

    await waitFor(() => expect(starts().length).toBeGreaterThan(1));
    expect(starts().at(-1)).toBe(new Date(later - 5 * 60_000).toISOString());
  });

  it("opens a message with one tab per leg", async () => {
    serve();
    renderAt("/signalling-messages");

    fireEvent.click(await screen.findByText("InitialUEMessage"));

    const panel = await screen.findByRole("complementary", {
      name: "InitialUEMessage",
    });
    expect(
      (await within(panel).findAllByRole("tab")).map((t) => t.textContent),
    ).toEqual(["Radio → MOCN", "MOCN → Operator"]);
    expect(
      within(panel).getByRole("link", { name: "enb-north" }),
    ).toHaveAttribute("href", "/radios/eNB%3A001-01%3AMacroeNB-0019b");
    expect(
      within(panel).getByRole("link", { name: "Operator A" }),
    ).toHaveAttribute("href", "/operators/Operator%20A");
    expect(within(panel).getByText(/^0000 00 0c 00 01/)).toBeVisible();

    fireEvent.click(
      within(panel).getByRole("tab", { name: "MOCN → Operator" }),
    );
    expect(within(panel).getByText(/^0000 00 0c 00 02/)).toBeVisible();
  });

  it("does not let read-only users open messages or change settings", async () => {
    const fetch = serve();
    renderAt("/signalling-messages", readOnlyAuth);

    fireEvent.click(await screen.findByText("InitialUEMessage"));

    expect(screen.queryByRole("complementary")).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Clear All" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", {
        name: "edit signalling message retention",
      }),
    ).not.toBeInTheDocument();
    expect(
      screen.getByRole("switch", { name: "record signalling messages" }),
    ).toBeDisabled();
    expect(
      fetch.mock.calls.some(([u]) =>
        String(u).startsWith("/api/v1/signalling-messages/2"),
      ),
    ).toBe(false);
  });

  it("clears the messages after confirmation", async () => {
    const fetch = serve();
    renderAt("/signalling-messages");

    fireEvent.click(await screen.findByRole("button", { name: "Clear All" }));
    fireEvent.click(
      within(screen.getByRole("dialog")).getByRole("button", {
        name: "Clear All",
      }),
    );

    await waitFor(() =>
      expect(
        fetch.mock.calls.some(
          ([u, init]) =>
            String(u) === "/api/v1/signalling-messages" &&
            init?.method === "DELETE",
        ),
      ).toBe(true),
    );
  });

  it("turns recording off", async () => {
    const fetch = serve();
    renderAt("/signalling-messages");

    const toggle = await screen.findByRole("switch", {
      name: "record signalling messages",
    });
    await waitFor(() => expect(toggle).toBeEnabled());
    fireEvent.click(toggle);

    await waitFor(() => {
      const put = fetch.mock.calls.find(([, init]) => init?.method === "PUT");
      expect(JSON.parse(String(put?.[1]?.body))).toEqual({
        enabled: false,
        retention_days: 7,
        max_size_gb: 10,
      });
    });
  });

  it("saves the retention", async () => {
    const fetch = serve();
    renderAt("/signalling-messages");

    const edit = await screen.findByRole("button", {
      name: "edit signalling message retention",
    });
    await waitFor(() => expect(edit).toBeEnabled());
    expect(screen.getByText(/7 days, up to 10 GiB/)).toBeInTheDocument();
    fireEvent.click(edit);
    const dialog = screen.getByRole("dialog");
    fireEvent.change(within(dialog).getByLabelText(/Retention/), {
      target: { value: "0" },
    });
    expect(within(dialog).getByRole("button", { name: "Save" })).toBeDisabled();
    fireEvent.change(within(dialog).getByLabelText(/Retention/), {
      target: { value: "30" },
    });
    fireEvent.click(within(dialog).getByRole("button", { name: "Save" }));

    await waitFor(() => {
      const put = fetch.mock.calls.find(([, init]) => init?.method === "PUT");
      expect(JSON.parse(String(put?.[1]?.body))).toEqual({
        enabled: true,
        retention_days: 30,
        max_size_gb: 10,
      });
    });
  });
});

describe("hexDump", () => {
  it("prints offsets, bytes and printable characters", () => {
    expect(hexDump(btoa("ABC\u0000"))).toBe(
      "0000  41 42 43 00" + " ".repeat(37) + "  ABC.",
    );
  });
});

describe("legGroups", () => {
  const base = MESSAGES[0].legs[0];
  const titles = (legs: (typeof base)[]) =>
    legGroups(legs).map((g) => [g.title, g.legs.length]);

  it("puts identical copies sent to several radios in one tab", () => {
    expect(
      titles([
        { ...base, id: 1, side: "core", direction: "received", raw: "AA==" },
        { ...base, id: 2, side: "radio", direction: "sent", raw: "AA==" },
        { ...base, id: 3, side: "radio", direction: "sent", raw: "AA==" },
      ]),
    ).toEqual([
      ["Operator → MOCN", 1],
      ["MOCN → Radios (2)", 2],
    ]);
  });

  it("keeps different copies in their own tabs", () => {
    expect(
      titles([
        { ...base, id: 2, side: "radio", direction: "sent", raw: "AA==" },
        { ...base, id: 3, side: "radio", direction: "sent", raw: "AQ==" },
      ]),
    ).toEqual([
      ["MOCN → Radio 1", 1],
      ["MOCN → Radio 2", 1],
    ]);
  });
});
