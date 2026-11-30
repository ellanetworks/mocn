import { afterEach, describe, expect, it, vi } from "vitest";
import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { authFor, type Auth } from "@/contexts/AuthContext";
import RadioDetail from "@/pages/RadioDetail";
import Radios from "@/pages/Radios";
import type { Operator } from "@/queries/operators";
import type { AllowlistEntry } from "@/queries/radio_allowlist";
import type { Radio } from "@/queries/radios";
import { RoleID } from "@/queries/users";
import { page } from "@/test/fixtures";
import { adminAuth, json, readOnlyAuth, renderWithClient } from "@/test/render";

const networkManagerAuth = authFor("nm@example.com", RoleID.NetworkManager);

const ANY_ENTRY: AllowlistEntry = {
  ref: "any",
  any_radio: true,
  addresses: [],
  plmns: [],
  tacs: [],
};

const ENB_ENTRY: AllowlistEntry = {
  ref: "eNB:001-01:MacroeNB-0019b",
  any_radio: false,
  type: "eNB",
  global_enb_id: {
    plmn: { mcc: "001", mnc: "01" },
    enb_id_type: "macro",
    enb_id: 411,
  },
  addresses: ["10.0.1.0/24", "10.0.2.7"],
  plmns: [{ mcc: "001", mnc: "01" }],
  tacs: ["000001", "000002"],
};

const GNB_ENTRY: AllowlistEntry = {
  ref: "gNB:001-01:00019c@24",
  any_radio: false,
  type: "gNB",
  global_gnb_id: {
    plmn: { mcc: "001", mnc: "01" },
    gnb_id: 412,
    bit_length: 24,
  },
  addresses: [],
  plmns: [
    { mcc: "001", mnc: "01" },
    { mcc: "315", mnc: "010" },
  ],
  tacs: ["010203"],
};

const LISTED: Radio = {
  ref: "eNB:001-01:MacroeNB-0019b",
  type: "eNB",
  global_enb_id: ENB_ENTRY.global_enb_id,
  name: "enb411",
  supported_tas: [
    {
      tac: "000001",
      broadcast_plmns: [{ plmn: { mcc: "001", mnc: "01" } }],
    },
  ],
  state: "up",
  admission: "allowed",
  connected_at: "2026-11-12T10:00:00Z",
  tnl_addresses: ["10.0.2.7"],
  ue_connections: 3,
};

const UNLISTED: Radio = {
  ref: "eNB:001-01:MacroeNB-00001",
  type: "eNB",
  global_enb_id: {
    plmn: { mcc: "001", mnc: "01" },
    enb_id_type: "macro",
    enb_id: 1,
  },
  name: "srsenb01",
  supported_tas: [
    {
      tac: "000007",
      broadcast_plmns: [
        { plmn: { mcc: "001", mnc: "01" } },
        { plmn: { mcc: "315", mnc: "010" } },
      ],
    },
  ],
  state: "up",
  admission: "any_radio",
  connected_at: "2026-11-12T10:00:00Z",
  tnl_addresses: ["10.0.0.5"],
  ue_connections: 2,
};

const MISMATCHED: Radio = {
  ...LISTED,
  supported_tas: [
    {
      tac: "000003",
      broadcast_plmns: [
        { plmn: { mcc: "001", mnc: "01" } },
        { plmn: { mcc: "001", mnc: "02" } },
      ],
    },
  ],
  admission: "plmn_not_allowed",
  tnl_addresses: ["10.0.3.1"],
  configuration_update_failure: {
    cause: "Unspecified",
    reason: "PLMN 001-02 is not allowed for eNB:001-01:MacroeNB-0019b",
    at: "2026-11-12T10:05:00Z",
  },
};

const REFUSED: Radio = {
  type: "gNB",
  global_gnb_id: {
    plmn: { mcc: "001", mnc: "03" },
    gnb_id: 2,
    bit_length: 22,
  },
  name: "gnb-west",
  supported_tas: [
    {
      tac: "000001",
      broadcast_plmns: [
        { plmn: { mcc: "001", mnc: "03" }, snssais: [{ sst: 1 }] },
      ],
    },
  ],
  state: "setup_failed",
  setup_failure: {
    cause: "Unspecified",
    reason: "gNB:001-03:000002@22 is not on the radio allowlist",
    at: "2026-11-12T10:00:21Z",
  },
  admission: "not_listed",
  connected_at: "2026-11-12T10:00:20Z",
  tnl_addresses: ["10.0.0.10"],
  ue_connections: 0,
};

const OPERATORS: Operator[] = [
  {
    name: "Operator A",
    pws_operator: false,
    plmns: [{ mcc: "001", mnc: "01" }],
    mmes: [],
    amfs: [],
  },
];

interface Request {
  method: string;
  path: string;
  body?: unknown;
}

const serve = ({
  entries = [ANY_ENTRY, ENB_ENTRY, GNB_ENTRY],
  radios = [LISTED],
  answer,
}: {
  entries?: AllowlistEntry[];
  radios?: Radio[];
  answer?: (req: Request) => Response | undefined;
} = {}) => {
  const requests: Request[] = [];
  const store = new Map(entries.map((e) => [e.ref, e]));
  vi.stubGlobal(
    "fetch",
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = new URL(String(input), "http://mocn.test");
      const path = decodeURIComponent(url.pathname);
      const req: Request = {
        method: init?.method ?? "GET",
        path,
        body: init?.body ? JSON.parse(String(init.body)) : undefined,
      };
      if (req.method !== "GET") {
        requests.push(req);
        const answered = answer?.(req);
        if (answered) return Promise.resolve(answered);
      }
      const reply = (): Response => {
        if (path === "/api/v1/radio-allowlist") {
          if (req.method === "POST") {
            return json(201, { result: { ref: "new", ...(req.body as {}) } });
          }
          return json(200, { result: page([...store.values()]) });
        }
        const prefix = "/api/v1/radio-allowlist/";
        if (path.startsWith(prefix)) {
          const entry = store.get(path.slice(prefix.length));
          if (!entry) return json(404, { error: "not listed" });
          if (req.method === "DELETE") {
            store.delete(entry.ref);
            return json(200, {
              result: { message: "Radio removed from the allowlist" },
            });
          }
          if (req.method === "PUT") {
            const updated = { ...entry, ...(req.body as {}) };
            store.set(entry.ref, updated);
            return json(200, { result: updated });
          }
          return json(200, { result: entry });
        }
        if (path === "/api/v1/radios") {
          return json(200, { result: page(radios) });
        }
        const radio = radios.find((r) => `/api/v1/radios/${r.ref}` === path);
        if (radio) return json(200, { result: radio });
        if (path === "/api/v1/operators") {
          return json(200, { result: { items: OPERATORS } });
        }
        return json(404, { error: "not found" });
      };
      return Promise.resolve(reply());
    }),
  );
  return requests;
};

const renderAt = (path: string, auth: Auth = adminAuth) =>
  renderWithClient(
    <MemoryRouter initialEntries={[path]}>
      <Routes>
        <Route path="/radios" element={<Radios />} />
        <Route path="/radios/:ref" element={<RadioDetail />} />
      </Routes>
    </MemoryRouter>,
    auth,
  );

const allowlist = () =>
  within(screen.getByRole("grid", { name: "Radio Allowlist" }));

const rows = () =>
  allowlist()
    .getAllByRole("row")
    .slice(1)
    .map((row) =>
      within(row)
        .getAllByRole("gridcell")
        .map((cell) => cell.textContent),
    );

const dialog = () => within(screen.getByRole("dialog"));

const fill = (label: string, value: string, index = 0) =>
  fireEvent.change(dialog().getAllByRole("textbox", { name: label })[index], {
    target: { value },
  });

const valueOf = (label: string, index = 0) =>
  dialog().getAllByRole<HTMLInputElement>("textbox", { name: label })[index]
    .value;

const closed = () =>
  waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());

afterEach(() => {
  vi.unstubAllGlobals();
});

const ENB_ID = "001-01 · Macro (20 bits) · 411";

const GNB_ID = "001-01 · 412 (24 bits)";

const enabled = async (name: string) => {
  const button = await screen.findByRole("button", { name });
  await waitFor(() => expect(button).toBeEnabled());
  return button;
};

const openAdd = async () => {
  fireEvent.click(await screen.findByRole("button", { name: "Add entry" }));
  await screen.findByRole("dialog", { name: "Add Allowlist Entry" });
};

describe("Allowlist", () => {
  it("lists the entries under the radios", async () => {
    serve();

    renderAt("/radios");

    await waitFor(() => expect(rows()).toHaveLength(3));
    expect(
      allowlist()
        .getAllByRole("columnheader")
        .map((h) => h.textContent),
    ).toEqual(["Radio", "Type", "Addresses", "PLMNs", "TACs", "Actions"]);
    expect(rows().map((row) => row.slice(0, 5))).toEqual([
      ["Any radio", "Any", "Any", "Any", "Any"],
      [ENB_ID, "eNB (4G)", "10.0.1.0/24, 10.0.2.7", "001-01", "000001, 000002"],
      [GNB_ID, "gNB (5G)", "Any", "001-01, 315-010", "010203"],
    ]);
    expect(screen.getByRole("button", { name: "Add entry" })).toBeEnabled();
  });

  it("shows a Read Only user the entries without write controls", async () => {
    serve();

    renderAt("/radios", readOnlyAuth);

    await waitFor(() => expect(rows()).toHaveLength(3));
    expect(
      allowlist()
        .getAllByRole("columnheader")
        .map((h) => h.textContent),
    ).not.toContain("Actions");
    expect(
      screen.queryByRole("button", { name: "Add entry" }),
    ).not.toBeInTheDocument();
  });

  it("lets a Network Manager add entries", async () => {
    serve();

    renderAt("/radios", networkManagerAuth);

    expect(
      await screen.findByRole("button", { name: "Add entry" }),
    ).toBeEnabled();
  });

  it("adds an eNB entry", async () => {
    const requests = serve({ entries: [] });

    renderAt("/radios");
    await openAdd();

    const add = dialog().getByRole("button", { name: "Add" });
    expect(add).toBeDisabled();
    expect(
      dialog().getByText(/Leave empty to allow any address/),
    ).toBeInTheDocument();

    fill("MCC", "001");
    fill("MNC", "01");
    fill("eNB ID", "411");
    fireEvent.click(dialog().getByRole("button", { name: "Add address" }));
    fill("Address 1", "10.0.1.0/24");
    fireEvent.click(
      await screen.findByRole("button", { name: "Add PLMN 001-01" }),
    );
    fireEvent.click(dialog().getByRole("button", { name: "Add TAC" }));
    fill("TAC 1", "100000");
    fireEvent.blur(dialog().getByRole("textbox", { name: "TAC 1" }));
    expect(dialog().getByText("At most 00ffff for an eNB")).toBeInTheDocument();
    expect(add).toBeDisabled();
    fill("TAC 1", "00000A");
    expect(add).toBeEnabled();

    fireEvent.click(add);

    expect(
      await screen.findByText("Allowlist entry added."),
    ).toBeInTheDocument();
    await closed();
    expect(requests).toEqual([
      {
        method: "POST",
        path: "/api/v1/radio-allowlist",
        body: {
          global_enb_id: {
            plmn: { mcc: "001", mnc: "01" },
            enb_id_type: "macro",
            enb_id: 411,
          },
          addresses: ["10.0.1.0/24"],
          plmns: [{ mcc: "001", mnc: "01" }],
          tacs: ["00000a"],
        },
      },
    ]);
  });

  it("adds a gNB entry that allows any PLMN and TAC", async () => {
    const requests = serve({ entries: [] });

    renderAt("/radios");
    await openAdd();

    fireEvent.click(dialog().getByRole("radio", { name: "gNB (5G)" }));
    fill("MCC", "001");
    fill("MNC", "01");
    fill("gNB ID", "412");
    fill("gNB ID length", "24");
    fireEvent.click(dialog().getByRole("button", { name: "Add" }));

    await closed();
    expect(requests[0].body).toEqual({
      global_gnb_id: {
        plmn: { mcc: "001", mnc: "01" },
        gnb_id: 412,
        bit_length: 24,
      },
      addresses: [],
      plmns: [],
      tacs: [],
    });
  });

  it("adds the Any radio entry", async () => {
    const requests = serve({ entries: [] });

    renderAt("/radios");
    await openAdd();

    fireEvent.click(dialog().getByRole("radio", { name: "Any radio" }));
    expect(
      dialog().queryByRole("textbox", { name: "MCC" }),
    ).not.toBeInTheDocument();
    fireEvent.click(dialog().getByRole("button", { name: "Add" }));

    await closed();
    expect(requests[0].body).toEqual({
      any_radio: true,
      addresses: [],
      plmns: [],
      tacs: [],
    });
  });

  it("checks addresses like the server", async () => {
    serve({ entries: [] });

    renderAt("/radios");
    await openAdd();
    fireEvent.click(dialog().getByRole("button", { name: "Add address" }));
    fireEvent.click(dialog().getByRole("button", { name: "Add address" }));
    fill("Address 1", "10.0.1.5/24");
    fireEvent.blur(dialog().getByRole("textbox", { name: "Address 1" }));
    expect(
      dialog().getByText("Host bits set in the prefix"),
    ).toBeInTheDocument();

    fill("Address 1", "10.0.1.0/24");
    fill("Address 2", "10.0.1.7");
    fireEvent.blur(dialog().getByRole("textbox", { name: "Address 2" }));
    expect(dialog().getByText("Overlaps 10.0.1.0/24")).toBeInTheDocument();
  });

  it("shows the server's error in the dialog", async () => {
    serve({
      entries: [],
      answer: () =>
        json(409, { error: "Radio any is already on the allowlist" }),
    });

    renderAt("/radios");
    await openAdd();
    fireEvent.click(dialog().getByRole("radio", { name: "Any radio" }));
    fireEvent.click(dialog().getByRole("button", { name: "Add" }));

    expect(
      await dialog().findByText(
        "Could not add the allowlist entry: Radio any is already on the allowlist",
      ),
    ).toBeInTheDocument();
  });

  it("edits an entry without changing its identity", async () => {
    const requests = serve();

    renderAt("/radios");
    fireEvent.click(
      await screen.findByRole("button", { name: `Edit ${ENB_ID}` }),
    );

    expect(
      await screen.findByRole("dialog", { name: "Edit Allowlist Entry" }),
    ).toBeInTheDocument();
    expect(valueOf("Global eNB ID")).toBe(ENB_ID);
    expect(
      dialog().getByRole("textbox", { name: "Global eNB ID" }),
    ).toHaveAttribute("readonly");
    const save = dialog().getByRole("button", { name: "Save" });
    expect(save).toBeDisabled();

    fill("Address 2", "10.0.2.7/32");
    expect(save).toBeDisabled();

    fireEvent.click(dialog().getByRole("button", { name: "Remove address 2" }));
    fireEvent.click(dialog().getByRole("button", { name: "Remove address 1" }));
    fireEvent.click(dialog().getByRole("button", { name: "Remove TAC 2" }));
    fireEvent.click(save);

    expect(
      await screen.findByText("Allowlist entry updated successfully."),
    ).toBeInTheDocument();
    await closed();
    expect(requests).toEqual([
      {
        method: "PUT",
        path: "/api/v1/radio-allowlist/eNB:001-01:MacroeNB-0019b",
        body: {
          addresses: [],
          plmns: [{ mcc: "001", mnc: "01" }],
          tacs: ["000001"],
        },
      },
    ]);
  });

  it("removes an entry", async () => {
    const requests = serve();

    renderAt("/radios");
    fireEvent.click(
      await screen.findByRole("button", { name: `Remove ${GNB_ID}` }),
    );

    expect(
      await dialog().findByText(`Remove ${GNB_ID} from the allowlist?`),
    ).toBeInTheDocument();
    fireEvent.click(dialog().getByRole("button", { name: "Remove" }));

    expect(
      await screen.findByText("Allowlist entry removed."),
    ).toBeInTheDocument();
    await closed();
    expect(requests).toEqual([
      {
        method: "DELETE",
        path: "/api/v1/radio-allowlist/gNB:001-01:00019c@24",
      },
    ]);
    await waitFor(() => expect(rows()).toHaveLength(2));
  });

  it("warns that removing the only entry of a connected radio disconnects it", async () => {
    serve({ entries: [ENB_ENTRY], radios: [LISTED] });

    renderAt("/radios");
    fireEvent.click(
      await screen.findByRole("button", { name: `Remove ${ENB_ID}` }),
    );

    expect(
      await dialog().findByText(
        `Remove ${ENB_ID} from the allowlist? enb411 is connected and will be disconnected, with its 3 UE connections.`,
      ),
    ).toBeInTheDocument();
  });

  it("says a connected radio depends on the Any radio entry after removal", async () => {
    serve({ radios: [LISTED] });

    renderAt("/radios");
    fireEvent.click(
      await screen.findByRole("button", { name: `Remove ${ENB_ID}` }),
    );

    expect(
      await dialog().findByText(
        `Remove ${ENB_ID} from the allowlist? enb411 is connected and stays connected only if the Any radio entry matches it.`,
      ),
    ).toBeInTheDocument();
  });

  it("lists the radios that removing the Any radio entry disconnects", async () => {
    serve({ radios: [LISTED, UNLISTED, REFUSED] });

    renderAt("/radios");
    fireEvent.click(
      await screen.findByRole("button", { name: "Remove Any radio" }),
    );

    expect(
      await dialog().findByText(
        "Remove Any radio from the allowlist? These connected radios are only allowed by this entry and will be disconnected: srsenb01 (2 UE connections).",
      ),
    ).toBeInTheDocument();
  });
});

describe("Add to allowlist", () => {
  it("adds a refused radio with its identity, PLMNs, TACs and addresses", async () => {
    const requests = serve({ radios: [REFUSED] });

    renderAt("/radios");
    fireEvent.click(await screen.findByRole("button", { name: "gnb-west" }));
    fireEvent.click(await enabled("Add to allowlist"));

    await screen.findByRole("dialog", { name: "Add Allowlist Entry" });
    expect(valueOf("Global gNB ID")).toBe("001-03 · 2 (22 bits)");
    expect(valueOf("Address 1")).toBe("10.0.0.10");
    expect(valueOf("MCC")).toBe("001");
    expect(valueOf("MNC")).toBe("03");
    expect(valueOf("TAC 1")).toBe("000001");
    fireEvent.click(dialog().getByRole("button", { name: "Add" }));

    await screen.findByText("Allowlist entry added.");
    expect(requests).toEqual([
      {
        method: "POST",
        path: "/api/v1/radio-allowlist",
        body: {
          global_gnb_id: {
            plmn: { mcc: "001", mnc: "03" },
            gnb_id: 2,
            bit_length: 22,
          },
          addresses: ["10.0.0.10"],
          plmns: [{ mcc: "001", mnc: "03" }],
          tacs: ["000001"],
        },
      },
    ]);
  });

  it("offers to add a radio the Any radio entry allows", async () => {
    serve({ radios: [UNLISTED] });

    renderAt("/radios/eNB%3A001-01%3AMacroeNB-00001");
    fireEvent.click(await enabled("Add to allowlist"));

    await screen.findByRole("dialog", { name: "Add Allowlist Entry" });
    expect(valueOf("Global eNB ID")).toBe("001-01 · Macro (20 bits) · 1");
    expect(
      dialog()
        .getAllByRole<HTMLInputElement>("textbox", { name: "MNC" })
        .map((input) => input.value),
    ).toEqual(["01", "010"]);
  });

  it("edits the entry of a listed radio with the union of both", async () => {
    const requests = serve({ radios: [MISMATCHED] });

    renderAt("/radios/eNB%3A001-01%3AMacroeNB-0019b");
    expect(
      await screen.findByText(
        /^Refused: Unspecified: PLMN 001-02 is not allowed/,
      ),
    ).toBeInTheDocument();
    fireEvent.click(await enabled("Edit allowlist entry"));

    await screen.findByRole("dialog", { name: "Edit Allowlist Entry" });
    fireEvent.click(dialog().getByRole("button", { name: "Save" }));

    await screen.findByText("Allowlist entry updated successfully.");
    expect(requests).toEqual([
      {
        method: "PUT",
        path: "/api/v1/radio-allowlist/eNB:001-01:MacroeNB-0019b",
        body: {
          addresses: ["10.0.1.0/24", "10.0.2.7", "10.0.3.1"],
          plmns: [
            { mcc: "001", mnc: "01" },
            { mcc: "001", mnc: "02" },
          ],
          tacs: ["000001", "000002", "000003"],
        },
      },
    ]);
  });

  it("keeps any PLMN and TAC when the entry allows any", async () => {
    const requests = serve({
      entries: [ANY_ENTRY, { ...ENB_ENTRY, plmns: [], tacs: [] }],
      radios: [{ ...MISMATCHED, admission: "address_not_allowed" }],
    });

    renderAt("/radios/eNB%3A001-01%3AMacroeNB-0019b");
    fireEvent.click(await enabled("Edit allowlist entry"));

    await screen.findByRole("dialog", { name: "Edit Allowlist Entry" });
    fireEvent.click(dialog().getByRole("button", { name: "Save" }));

    await screen.findByText("Allowlist entry updated successfully.");
    expect(requests[0].body).toEqual({
      addresses: ["10.0.1.0/24", "10.0.2.7", "10.0.3.1"],
      plmns: [],
      tacs: [],
    });
  });

  it("is not offered to a Read Only user", async () => {
    serve({ radios: [UNLISTED] });

    renderAt("/radios/eNB%3A001-01%3AMacroeNB-00001", readOnlyAuth);

    expect(
      await screen.findByRole("heading", { level: 2, name: "Overview" }),
    ).toBeInTheDocument();
    expect(
      screen.queryByRole("button", { name: "Add to allowlist" }),
    ).not.toBeInTheDocument();
  });
});
