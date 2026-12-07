import { afterEach, describe, expect, it, vi } from "vitest";
import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import type { Operator } from "@/queries/operators";
import { json, readOnlyAuth } from "@/test/render";
import {
  click,
  fill,
  operatorA,
  renderAt,
  saved,
  serve,
  submit,
  table,
  valueOf,
} from "@/test/operators";

afterEach(() => {
  vi.unstubAllGlobals();
});

const PEM = "-----BEGIN CERTIFICATE-----\nMII\n-----END CERTIFICATE-----";

const withIPsec = (): Operator => ({
  ...operatorA(),
  ipsec: {
    segw: { address: "segw.operator-a.example", id: "segw.operator-a.example" },
    auth: "certificate",
    operator_ca: "-----BEGIN CERTIFICATE-----\nMII\n-----END CERTIFICATE-----",
    inner_addresses: ["192.0.2.10"],
    operator_networks: ["10.0.0.0/16"],
    status: {
      state: "down",
      segw_address: "203.0.113.1",
      since: "2026-12-06T10:00:00Z",
      reason: "no_answer",
      error: "no answer from the SeGW",
    },
  },
});

describe("IPsec section", () => {
  it("shows the tunnel state, the reason and the settings", async () => {
    serve({ operators: [withIPsec()] });
    renderAt("/operators/Operator%20A", readOnlyAuth);

    await screen.findByRole("table", { name: "IPsec" });
    const ipsec = table("IPsec");
    expect(ipsec.queryByText(/no answer from the SeGW/)).toBeNull();
    fireEvent.mouseOver(ipsec.getByText("Down"));
    expect(await screen.findByRole("tooltip")).toHaveTextContent(
      "The SeGW does not answer: no answer from the SeGW",
    );
    expect(valueOf("IPsec", "SeGW")).toBe(
      "segw.operator-a.example (203.0.113.1)",
    );
    expect(valueOf("IPsec", "Authentication")).toBe("Certificate");
    expect(screen.queryByRole("button", { name: "Reset" })).toBeNull();
  });

  it("turns IPsec on with a certificate", async () => {
    const requests = serve();
    renderAt("/operators/Operator%20A");

    await click("Edit IPsec");
    fill("SeGW address", "203.0.113.1");
    fill("SeGW ID", "segw.operator-a.example");
    fill("Operator CA", PEM);
    fill("IPv4", "192.0.2.10");
    fill("Network 1", "10.0.0.0/16");
    submit("Save");

    await saved("IPsec turned on successfully.");
    const put = requests.find((r) => r.method === "PUT")!;
    const ipsec = (put.body as Operator).ipsec;
    expect(ipsec).toEqual({
      segw: { address: "203.0.113.1", id: "segw.operator-a.example" },
      auth: "certificate",
      operator_ca: PEM,
      inner_addresses: ["192.0.2.10"],
      operator_networks: ["10.0.0.0/16"],
    });
  });

  it("turns IPsec on with a generated pre-shared key", async () => {
    const requests = serve();
    renderAt("/operators/Operator%20A");

    await click("Edit IPsec");
    const dialog = within(screen.getByRole("dialog"));
    fireEvent.click(dialog.getByRole("radio", { name: "Pre-shared key" }));
    expect(dialog.queryByLabelText(/Operator CA/)).toBeNull();
    fill("SeGW address", "203.0.113.1");
    fireEvent.click(dialog.getByRole("button", { name: "Generate" }));
    fill("IPv4", "192.0.2.10");
    fill("Network 1", "10.0.0.0/16");
    submit("Save");

    await saved("IPsec turned on successfully.");
    const put = requests.find((r) => r.method === "PUT")!;
    const ipsec = (put.body as Operator).ipsec!;
    expect(ipsec.auth).toBe("psk");
    expect(ipsec.psk).toMatch(/^[A-Za-z0-9]{32}$/);
    expect(ipsec).not.toHaveProperty("operator_ca");
  });

  it("shows a pre-shared key tunnel without the key", async () => {
    serve({
      operators: [
        {
          ...operatorA(),
          ipsec: {
            segw: { address: "203.0.113.1" },
            auth: "psk",
            psk_set: true,
            inner_addresses: ["192.0.2.10"],
            operator_networks: ["10.0.0.0/16"],
          },
        },
      ],
    });
    renderAt("/operators/Operator%20A", readOnlyAuth);

    await screen.findByRole("table", { name: "IPsec" });
    expect(valueOf("IPsec", "Authentication")).toBe("Pre-shared key");
    expect(valueOf("IPsec", "SeGW ID")).toBe("SeGW address");
    expect(valueOf("IPsec", "SeGW Certificate")).toBe("—");
  });

  it("resets the tunnel", async () => {
    const requests = serve({
      operators: [withIPsec()],
      answer: (req) =>
        req.path.endsWith("/ipsec/reset")
          ? json(200, { result: { message: "IPsec tunnel reset" } })
          : undefined,
    });
    renderAt("/operators/Operator%20A");

    await click("Reset");
    fireEvent.click(
      within(screen.getByRole("dialog")).getByRole("button", { name: "Reset" }),
    );

    expect(await screen.findByText("IPsec tunnel reset.")).toBeInTheDocument();
    await waitFor(() =>
      expect(requests).toContainEqual({
        method: "POST",
        path: "/api/v1/operators/Operator A/ipsec/reset",
        body: undefined,
      }),
    );
  });

  it("turns IPsec off", async () => {
    const requests = serve({ operators: [withIPsec()] });
    renderAt("/operators/Operator%20A");

    await click("Turn Off");
    fireEvent.click(
      within(screen.getByRole("dialog")).getByRole("button", {
        name: "Turn Off",
      }),
    );

    await saved("IPsec turned off successfully.");
    const put = requests.find((r) => r.method === "PUT")!;
    expect((put.body as Operator).ipsec).toBeUndefined();
  });
});
