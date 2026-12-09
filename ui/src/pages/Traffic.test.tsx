import { afterEach, describe, expect, it, vi } from "vitest";
import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { ThemeProvider } from "@mui/material/styles";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import Traffic from "@/pages/Traffic";
import type { TrafficRow } from "@/queries/traffic";
import theme, { THEME_PROVIDER_PROPS } from "@/utils/theme";
import {
  adminAuth,
  json,
  readOnlyAuth,
  renderWithClient,
  stubApi,
} from "@/test/render";

const zero = {
  uplink_packets: 0,
  downlink_packets: 0,
  forwarded_uplink_bytes: 0,
  forwarded_downlink_bytes: 0,
  forwarded_uplink_packets: 0,
  forwarded_downlink_packets: 0,
};

const OPERATOR_ROWS: TrafficRow[] = [
  {
    ...zero,
    operator: { id: 1, name: "Operator A", deleted: false },
    uplink_bytes: 2_000_000,
    downlink_bytes: 10_000_000,
  },
  {
    ...zero,
    operator: { id: 2, name: "Old Operator", deleted: true },
    uplink_bytes: 1_000_000,
    downlink_bytes: 40_000_000,
  },
];

const serve = (rows: TrafficRow[] = OPERATOR_ROWS) => {
  const calls: URL[] = [];
  const deletes: URL[] = [];
  vi.stubGlobal(
    "fetch",
    vi.fn(
      stubApi({
        "/api/v1/status": () =>
          json(200, { result: { user_plane_aggregation: true } }),
        "/api/v1/operators": () =>
          json(200, {
            items: [{ name: "Operator A", plmns: [{ mcc: "001", mnc: "01" }] }],
          }),
        "/api/v1/radios": () =>
          json(200, {
            result: { items: [], total_count: 0, page: 1, per_page: 100 },
          }),
        "/api/v1/traffic/settings": () =>
          json(200, { result: { retention_days: 90 } }),
        "/api/v1/traffic": (url, init) => {
          if (init?.method === "DELETE") {
            deletes.push(url);
            return json(200, { result: { message: "Traffic cleared" } });
          }
          calls.push(url);
          const step = url.searchParams.get("step");
          return json(200, {
            result: {
              start: url.searchParams.get("start"),
              end: url.searchParams.get("end"),
              step: step ?? undefined,
              rows: step ? [] : rows,
            },
          });
        },
      }),
    ),
  );
  return { calls, deletes };
};

const renderAt = (path: string, auth = adminAuth) =>
  renderWithClient(
    <ThemeProvider
      theme={theme}
      {...THEME_PROVIDER_PROPS}
      storageManager={null}
    >
      <MemoryRouter initialEntries={[path]}>
        <Routes>
          <Route path="/traffic" element={<Traffic />} />
        </Routes>
      </MemoryRouter>
    </ThemeProvider>,
    auth,
  );

const cells = (row: HTMLElement) =>
  within(row)
    .getAllByRole("gridcell")
    .map((c) => c.textContent);

describe("Traffic", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("lists the totals by operator, largest first", async () => {
    serve();
    renderAt("/traffic");

    const grid = within(await screen.findByRole("grid", { name: "Totals" }));
    expect(grid.getAllByRole("row").slice(1).map(cells)).toEqual([
      ["Old Operator (deleted)", "40.0 MB", "1.00 MB", "41.0 MB"],
      ["Operator A", "10.0 MB", "2.00 MB", "12.0 MB"],
    ]);
    expect(grid.getByRole("link", { name: "Operator A" })).toHaveAttribute(
      "href",
      "/operators/Operator%20A",
    );
    expect(
      grid.queryByRole("link", { name: "Old Operator (deleted)" }),
    ).not.toBeInTheDocument();
    expect(screen.getByText("90 days")).toBeInTheDocument();
  });

  it("sends the filters from the URL", async () => {
    const { calls } = serve();
    renderAt("/traffic?operator=Operator%20A&plmn=00101&group_by=radio");

    await screen.findByRole("grid", { name: "Totals" });
    const totals = calls.find((u) => !u.searchParams.has("step"))!;
    expect(totals.searchParams.get("operator")).toBe("Operator A");
    expect(totals.searchParams.get("plmn")).toBe("00101");
    expect(totals.searchParams.get("group_by")).toBe("radio");
    const series = calls.find((u) => u.searchParams.has("step"))!;
    expect(series.searchParams.get("group_by")).toBe("none");
    expect(series.searchParams.get("step")).toBe("day");
  });

  it("shows an empty state", async () => {
    serve([]);
    renderAt("/traffic");

    expect(
      await screen.findByText("No traffic in this time range"),
    ).toBeInTheDocument();
  });

  it("clears the history after confirmation", async () => {
    const { deletes } = serve();
    renderAt("/traffic");

    fireEvent.click(await screen.findByRole("button", { name: "Clear All" }));
    const dialog = await screen.findByRole("dialog");
    fireEvent.click(within(dialog).getByRole("button", { name: "Clear All" }));
    await waitFor(() => expect(deletes).toHaveLength(1));
  });

  it("hides the clear and retention controls from read-only users", async () => {
    serve();
    renderAt("/traffic", readOnlyAuth);

    await screen.findByRole("grid", { name: "Totals" });
    expect(
      screen.queryByRole("button", { name: "Clear All" }),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "edit traffic retention" }),
    ).not.toBeInTheDocument();
  });
});
