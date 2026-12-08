import { afterEach, describe, expect, it, vi } from "vitest";
import { fireEvent, screen, within } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import Dashboard, { formatBytes, formatUptime } from "@/pages/Dashboard";
import type { UserPlaneStatus } from "@/queries/operators";
import { json, renderWithClient, stubApi } from "@/test/render";

const METRICS = `# HELP process_resident_memory_bytes Resident memory size in bytes.
# TYPE process_resident_memory_bytes gauge
process_resident_memory_bytes 6.7108864e+07
process_start_time_seconds 1.7e+09
ellamocn_database_storage_bytes{file="main"} 1048576
ellamocn_database_storage_bytes{file="wal"} 524288
# TYPE ellamocn_radio_associations gauge
ellamocn_radio_associations{interface="s1",state="connected"} 4
ellamocn_radio_associations{interface="s1",state="up"} 2
# TYPE ellamocn_core_associations gauge
ellamocn_core_associations{interface="s1",operator="B",state="connected"} 0
ellamocn_core_associations{interface="s1",operator="B",state="disconnected"} 1
ellamocn_core_associations{interface="s1",operator="B",state="setup_failed"} 0
ellamocn_core_associations{interface="s1",operator="B",state="up"} 1
ellamocn_core_associations{interface="s1",operator="A",state="connected"} 1
ellamocn_core_associations{interface="s1",operator="A",state="disconnected"} 0
ellamocn_core_associations{interface="s1",operator="A",state="setup_failed"} 0
ellamocn_core_associations{interface="s1",operator="A",state="up"} 2
# TYPE ellamocn_ue_connections gauge
ellamocn_ue_connections{interface="s1",operator="B"} 3
ellamocn_ue_connections{interface="s1",operator="A"} 4
ellamocn_ue_connections{interface="s1",operator="C"} 0
# TYPE ellamocn_user_plane_bpf_map_memory_bytes gauge
ellamocn_user_plane_bpf_map_memory_bytes{map="tunnels"} 1048576
ellamocn_user_plane_bpf_map_memory_bytes{map="path_stats"} 524288
`;

afterEach(() => {
  vi.unstubAllGlobals();
});

const SINCE = "2026-11-12T10:05:00Z";

const USER_PLANES: Record<string, UserPlaneStatus> = {
  A: {
    state: "ready",
    interface: "xfrm-a",
    addresses: ["10.9.0.1"],
    since: SINCE,
  },
  B: {
    state: "unavailable",
    reason: "route_mismatch",
    interface: "xfrm-b",
    addresses: ["10.9.0.2"],
    since: SINCE,
  },
  C: { state: "off", addresses: [], since: SINCE },
  D: {
    state: "unavailable",
    reason: "not_connected",
    addresses: [],
    since: SINCE,
  },
};

const node = (state: "up" | "connected" | "disconnected", addr: string) => ({
  tnl_addresses: [addr],
  status: { state, since: SINCE, ue_connections: 0 },
});

const NODES: Record<string, { mmes: unknown[]; amfs: unknown[] }> = {
  A: {
    mmes: [node("up", "10.0.0.1"), node("up", "10.0.0.2")],
    amfs: [node("up", "10.0.0.3")],
  },
  B: {
    mmes: [node("up", "10.0.1.1"), node("disconnected", "10.0.1.2")],
    amfs: [],
  },
  C: { mmes: [], amfs: [] },
  D: { mmes: [], amfs: [node("connected", "10.0.3.1")] },
};

const OPERATORS = ["D", "A", "B", "C"].map((name) => ({
  name,
  pws_operator: false,
  plmns: [],
  ...NODES[name],
  user_plane: {
    aggregation: USER_PLANES[name].state !== "off",
    status: USER_PLANES[name],
  },
}));

const serve = (
  metrics: () => Response,
  operators: () => Response = () =>
    new Response(JSON.stringify({ result: { items: OPERATORS } }), {
      status: 200,
    }),
  aggregation = true,
  encryption: { key: string | null; locked: boolean } = {
    key: "file",
    locked: false,
  },
) =>
  vi.stubGlobal(
    "fetch",
    vi.fn(
      stubApi({
        "/api/v1/metrics": metrics,
        "/api/v1/operators": operators,
        "/api/v1/status": () =>
          new Response(
            JSON.stringify({
              result: {
                version: "v0.0.1",
                revision: "",
                initialized: true,
                user_plane_aggregation: aggregation,
                encryption_key: encryption.key,
                encryption_locked: encryption.locked,
              },
            }),
            { status: 200 },
          ),
      }),
    ),
  );

const renderDashboard = () =>
  renderWithClient(
    <MemoryRouter>
      <Dashboard />
    </MemoryRouter>,
  );

const findTile = async (title: string) =>
  (await screen.findByRole("heading", { level: 3, name: title })).closest(
    ".MuiCard-root",
  ) as HTMLElement;

const systemValue = async (label: string) => {
  const system = await screen.findByRole("region", { name: "System" });
  const dt = await within(system).findByText(label, { selector: "dt" });
  return dt.nextElementSibling?.textContent;
};

describe("Dashboard", () => {
  const ok = () => new Response(METRICS, { status: 200 });

  it("shows the system figures from the metrics", async () => {
    serve(ok);
    renderDashboard();

    expect(await systemValue("Process Memory")).toBe("64 MiB");
    expect(await systemValue("Database Size")).toBe("1.5 MiB");
    expect(await systemValue("Uptime")).toMatch(/^\d+ d \d+ h$/);
    expect(await systemValue("Datapath Memory")).toBe("1.5 MiB");
  });

  it("shows the datapath memory as off when user-plane aggregation is off", async () => {
    serve(ok, undefined, false);
    renderDashboard();

    expect(await systemValue("Datapath Memory")).toBe("Off");
    expect(await systemValue("User-Plane Aggregation")).toBe("Off");
  });

  it("shows whether user-plane aggregation is on", async () => {
    serve(ok);
    renderDashboard();

    expect(await systemValue("User-Plane Aggregation")).toBe("On");
  });

  it.each([
    ["pkcs11", false, "HSM"],
    ["file", false, "File"],
    [null, false, "N/A"],
    ["file", true, "Locked"],
  ] as const)(
    "shows the %s encryption key, locked %s, as %s",
    async (key, locked, label) => {
      serve(ok, undefined, true, { key, locked });
      renderDashboard();

      expect(await systemValue("Encryption Key")).toBe(label);
    },
  );

  it("explains a locked encryption key on hover", async () => {
    serve(ok, undefined, true, { key: "file", locked: true });
    renderDashboard();

    const system = await screen.findByRole("region", { name: "System" });
    fireEvent.mouseOver(await within(system).findByText("Locked"));
    expect(await screen.findByRole("tooltip")).toHaveTextContent(
      "cannot use its encryption key",
    );
  });

  it("explains an unavailable operator user plane on hover", async () => {
    serve(ok);
    renderDashboard();

    const table = await screen.findByRole("table", { name: "Operators" });
    const row = within(table).getByRole("link", { name: "B" }).closest("tr");
    fireEvent.mouseOver(within(row as HTMLElement).getByText("Unavailable"));
    expect(
      await screen.findByRole("tooltip", {
        name: /^The route to the operator's MMEs or AMFs changed\. Since /,
      }),
    ).toBeInTheDocument();
  });

  it("shows the radios with S1 Setup done and links to the radios", async () => {
    serve(ok);
    renderDashboard();

    const radios = await findTile("Radios");
    expect(await within(radios).findByText("2")).toBeVisible();
    expect(within(radios).queryByText(/setup failed/)).not.toBeInTheDocument();
    expect(radios.closest("a")).toHaveAttribute("href", "/radios");
  });

  it("counts the radios whose setup failed apart from the radios up", async () => {
    serve(
      () =>
        new Response(
          `ellamocn_radio_associations{interface="s1",state="connected"} 1
ellamocn_radio_associations{interface="s1",state="setup_failed"} 2
ellamocn_radio_associations{interface="s1",state="up"} 3
ellamocn_radio_associations{interface="ng",state="setup_failed"} 1
ellamocn_radio_associations{interface="ng",state="up"} 0
`,
          { status: 200 },
        ),
    );
    renderDashboard();

    const radios = await findTile("Radios");
    expect(await within(radios).findByText("3")).toBeVisible();
    expect(within(radios).getByText("3 setup failed")).toBeVisible();
  });

  it("shows the UE connections across every operator", async () => {
    serve(ok);
    renderDashboard();

    const tile = await findTile("UE Connections");
    expect(await within(tile).findByText("7")).toBeVisible();
  });

  it("lists the operators, sorted by name, with their core network nodes and a total", async () => {
    serve(ok);
    renderDashboard();

    const table = await screen.findByRole("table", { name: "Operators" });
    const rows = within(table)
      .getAllByRole("row")
      .map((row) =>
        Array.from(row.querySelectorAll("th, td"), (c) => c.textContent),
      );
    expect(rows).toEqual([
      [
        "Operator",
        "4G Core (MMEs)",
        "5G Core (AMFs)",
        "User Plane",
        "UE Connections",
      ],
      ["A", "2 / 2 up", "1 / 1 up", "Ready", "4"],
      ["B", "1 / 2 up", "None", "Unavailable", "3"],
      ["C", "None", "None", "Off", "0"],
      ["D", "None", "0 / 1 up", "Unavailable", "0"],
      ["Total", "3 / 4 up", "1 / 2 up", "", "7"],
    ]);
    expect(within(table).getByRole("link", { name: "A" })).toHaveAttribute(
      "href",
      "/operators/A",
    );
  });

  it("counts the operators and links to them", async () => {
    serve(ok);
    renderDashboard();

    const card = await findTile("Operators");
    expect(await within(card).findByText("4")).toBeVisible();
    expect(card.closest("a")).toHaveAttribute("href", "/operators");
  });

  it("says when there are no operators", async () => {
    serve(
      () =>
        new Response(
          `ellamocn_radio_associations{interface="s1",state="connected"} 0
ellamocn_radio_associations{interface="s1",state="up"} 0
`,
          { status: 200 },
        ),
      () => json(200, { result: { items: [] } }),
    );
    renderDashboard();

    const operators = await screen.findByRole("region", { name: "Operators" });
    expect(await within(operators).findByText(/^No operators\./)).toBeVisible();
    expect(within(operators).queryByRole("table")).not.toBeInTheDocument();
    expect(
      within(await findTile("UE Connections")).getByText("0"),
    ).toBeVisible();
  });

  it("orders the sections from overview to system", async () => {
    serve(ok);
    renderDashboard();

    await screen.findByRole("region", { name: "Overview" });
    expect(
      screen.getAllByRole("heading", { level: 2 }).map((h) => h.textContent),
    ).toEqual(["Overview", "Operators", "System"]);
    expect(
      within(screen.getByRole("region", { name: "Overview" }))
        .getAllByRole("heading", { level: 3 })
        .map((h) => h.textContent),
    ).toEqual(["Radios", "Operators", "UE Connections"]);
  });

  it("explains the radios figure on hover", async () => {
    serve(ok);
    renderDashboard();

    fireEvent.mouseOver(await findTile("Radios"));
    expect(
      await screen.findByRole("tooltip", {
        name: "4G and 5G radios connected to Ella MOCN and ready (S1 Setup or NG Setup done). Radios whose setup Ella MOCN refused are counted apart.",
      }),
    ).toBeInTheDocument();
  });

  it("says what the UE connections figure counts on hover", async () => {
    serve(ok);
    renderDashboard();

    fireEvent.mouseOver(await findTile("UE Connections"));
    expect(
      await screen.findByRole("tooltip", {
        name: "Devices connected through Ella MOCN, across every operator: one per active phone, over 4G (S1) or 5G (NG).",
      }),
    ).toBeInTheDocument();
  });

  it("shows N/A for a metric the MOCN does not expose", async () => {
    serve(() => new Response("", { status: 200 }));
    renderDashboard();

    expect(await systemValue("Database Size")).toBe("N/A");
    expect(await systemValue("Datapath Memory")).toBe("N/A");
    expect(within(await findTile("Radios")).getByText("N/A")).toBeVisible();
    expect(
      within(await findTile("UE Connections")).getByText("N/A"),
    ).toBeVisible();
  });

  it("says when the metrics fail to load", async () => {
    serve(() => new Response("boom", { status: 500 }));
    renderDashboard();

    const system = await screen.findByRole("region", { name: "System" });
    expect(
      await within(system).findByText("Failed to load data."),
    ).toBeVisible();
  });
});

describe("formatBytes", () => {
  it.each([
    [0, "0 B"],
    [1023, "1,023 B"],
    [1536, "1.5 KiB"],
    [64 * 1024 * 1024, "64 MiB"],
    [3 * 1024 ** 5, "3,072 TiB"],
  ])("formats %d as %s", (bytes, want) => {
    expect(formatBytes(bytes)).toBe(want);
  });
});

describe("formatUptime", () => {
  it.each([
    [42, "42 s"],
    [125, "2 min"],
    [3 * 3600 + 120, "3 h 2 min"],
    [2 * 86400 + 5 * 3600 + 59, "2 d 5 h"],
  ])("formats %d s as %s", (seconds, want) => {
    expect(formatUptime(seconds)).toBe(want);
  });
});
