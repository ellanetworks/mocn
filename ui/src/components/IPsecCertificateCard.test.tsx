import { afterEach, describe, expect, it, vi } from "vitest";
import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { json, readOnlyAuth } from "@/test/render";
import {
  fill,
  operatorA,
  renderAt,
  saved,
  serve,
  submit,
  valueOf,
} from "@/test/operators";
import type { Operator } from "@/queries/operators";

afterEach(() => vi.unstubAllGlobals());

const PEM = "-----BEGIN CERTIFICATE-----\nMII\n-----END CERTIFICATE-----";

const withIPsec = (ipsec: Partial<Operator["ipsec"]> = {}): Operator => ({
  ...operatorA(),
  ipsec: {
    segw: { address: "203.0.113.1", id: "segw.operator-a.example" },
    auth: "certificate",
    operator_ca: PEM,
    inner_addresses: ["192.0.2.10"],
    operator_networks: ["10.0.0.0/16"],
    ...ipsec,
  },
});

const CERTIFICATE = {
  origin: "generated" as const,
  subject: "CN=mocn.neutralhost.example,O=Neutral Host",
  sans: ["mocn.neutralhost.example"],
  not_after: "2099-01-01T00:00:00Z",
  warnings: [],
};

const CSR = { subject: "CN=m,O=n", sans: ["m.example"], csr: "CSR PEM" };

const openActions = async () => {
  fireEvent.click(
    await screen.findByRole("button", { name: "Certificate actions" }),
  );
  await screen.findByRole("menu");
};

const choose = async (name: string) => {
  await openActions();
  fireEvent.click(screen.getByRole("menuitem", { name }));
};

describe("IPsec certificate card", () => {
  it("shows the stored certificate while IPsec is off", async () => {
    serve({
      operators: [operatorA()],
      answerGet: (req) =>
        req.path.endsWith("/ipsec/certificate")
          ? json(200, { result: CERTIFICATE })
          : undefined,
    });
    renderAt("/operators/Operator%20A");

    await waitFor(
      () => expect(valueOf("Certificate", "Subject")).toBe(CERTIFICATE.subject),
      { timeout: 5000 },
    );
    expect(valueOf("IPsec", "Status")).toBe("Off");
    expect(valueOf("Certificate", "Pending CSR")).toBe("—");
  });

  it("says when the operator has no certificate yet", async () => {
    serve({ operators: [withIPsec()] });
    renderAt("/operators/Operator%20A");

    await screen.findByRole("table", { name: "Certificate" });
    expect(valueOf("Certificate", "Status")).toBe("Missing");
    await openActions();
    expect(
      screen.getByRole("menuitem", { name: "Generate CSR" }),
    ).toBeEnabled();
    expect(
      screen.getByRole("menuitem", { name: "Import Certificate" }),
    ).toBeEnabled();
    expect(screen.getByRole("menuitem", { name: "View CSR" })).toHaveAttribute(
      "aria-disabled",
      "true",
    );
  });

  it("keeps its rows for a pre-shared key tunnel", async () => {
    serve({
      operators: [
        withIPsec({ auth: "psk", psk_set: true, operator_ca: undefined }),
      ],
    });
    renderAt("/operators/Operator%20A");

    await screen.findByRole("table", { name: "Certificate" });
    expect(valueOf("Certificate", "Status")).toBe("None");
    expect(valueOf("Certificate", "Pending CSR")).toBe("—");
  });

  it("generates a CSR and shows it", async () => {
    const requests = serve({
      operators: [withIPsec()],
      answer: (req) =>
        req.path.endsWith("/ipsec/csr")
          ? json(201, { result: CSR })
          : undefined,
      answerGet: (req) =>
        req.path.endsWith("/ipsec/csr")
          ? json(200, { result: CSR })
          : undefined,
    });
    renderAt("/operators/Operator%20A");

    await choose("Generate CSR");
    fill("Subject", "CN=m,O=n");
    fill("Name 1", "m.example");
    submit("Generate");

    expect(
      await screen.findByText("Private key and CSR generated."),
    ).toBeInTheDocument();
    expect(requests).toContainEqual({
      method: "POST",
      path: "/api/v1/operators/Operator A/ipsec/csr",
      body: { subject: "CN=m,O=n", sans: ["m.example"] },
    });
    const dialog = await screen.findByRole("dialog", { name: "Pending CSR" });
    await waitFor(() =>
      expect(within(dialog).getByRole("textbox", { name: "CSR" })).toHaveValue(
        "CSR PEM",
      ),
    );
  });

  it("installs the signed certificate for a pending CSR", async () => {
    const requests = serve({
      operators: [
        withIPsec({
          certificate: CERTIFICATE,
          csr: { subject: "CN=new,O=Neutral Host", sans: ["new.example"] },
        }),
      ],
      answer: (req) =>
        req.path.endsWith("/ipsec/certificate")
          ? json(200, { result: CERTIFICATE })
          : undefined,
    });
    renderAt("/operators/Operator%20A");

    await screen.findByRole("table", { name: "Certificate" });
    expect(valueOf("Certificate", "Status")).toBe("Valid");
    expect(valueOf("Certificate", "Pending CSR")).toBe("CSR pending");
    await choose("Install Signed Certificate");
    fill("Certificate chain", PEM);
    submit("Install");

    await saved("Certificate installed successfully.");
    expect(requests).toContainEqual({
      method: "PUT",
      path: "/api/v1/operators/Operator A/ipsec/certificate",
      body: { certificate_chain: PEM },
    });
  });

  it("renews from the current subject and names", async () => {
    serve({ operators: [withIPsec({ certificate: CERTIFICATE })] });
    renderAt("/operators/Operator%20A");

    await choose("Generate CSR");
    const dialog = within(
      screen.getByRole("dialog", { name: "Renew Certificate" }),
    );
    expect(dialog.getByRole("textbox", { name: "Subject" })).toHaveValue(
      CERTIFICATE.subject,
    );
    expect(dialog.getByRole("textbox", { name: "Name 1" })).toHaveValue(
      "mocn.neutralhost.example",
    );
  });

  it("lets a Read Only user see the CSR but not change anything", async () => {
    serve({
      operators: [
        withIPsec({ csr: { subject: "CN=new,O=n", sans: ["new.example"] } }),
      ],
      answerGet: (req) =>
        req.path.endsWith("/ipsec/csr")
          ? json(200, {
              result: {
                subject: "CN=new,O=n",
                sans: ["new.example"],
                csr: "X",
              },
            })
          : undefined,
    });
    renderAt("/operators/Operator%20A", readOnlyAuth);

    await openActions();
    for (const name of [
      "Generate CSR",
      "Install Signed Certificate",
      "Import Certificate",
    ])
      expect(screen.getByRole("menuitem", { name })).toHaveAttribute(
        "aria-disabled",
        "true",
      );
    fireEvent.click(screen.getByRole("menuitem", { name: "View CSR" }));
    await screen.findByRole("dialog", { name: "Pending CSR" });
    expect(screen.queryByRole("button", { name: "Delete CSR" })).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Close" }));
  });
});
