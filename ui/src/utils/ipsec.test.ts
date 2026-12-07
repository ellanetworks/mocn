import { describe, expect, it } from "vitest";
import type { IPsec } from "@/queries/operators";
import {
  generatePSK,
  ipsecForm,
  ipsecParams,
  isValidIPsec,
  networkErrors,
  pskError,
  segwAddressError,
} from "@/utils/ipsec";

const certificateIPsec = (): IPsec => ({
  segw: { address: "segw.operator-a.example", id: "segw.operator-a.example" },
  auth: "certificate",
  operator_ca: "-----BEGIN CERTIFICATE-----\nMII\n-----END CERTIFICATE-----",
  inner_addresses: ["192.0.2.10", "2001:db8:10::a"],
  operator_networks: ["10.45.0.0/16", "2001:db8:45::/48"],
});

describe("ipsec form", () => {
  it("round-trips an operator's IPsec without the status", () => {
    const ipsec = {
      ...certificateIPsec(),
      status: { state: "up" as const, since: "2026-12-06T10:00:00Z" },
    };
    const form = ipsecForm(ipsec);

    expect(isValidIPsec(form)).toBe(true);
    expect(ipsecParams(form)).toEqual({
      segw: ipsec.segw,
      local_id: undefined,
      auth: "certificate",
      operator_ca: ipsec.operator_ca,
      inner_addresses: ipsec.inner_addresses,
      operator_networks: ipsec.operator_networks,
    });
  });

  it("requires the SeGW ID and the operator CA", () => {
    const form = ipsecForm(certificateIPsec());
    expect(isValidIPsec({ ...form, segwID: " " })).toBe(false);
    expect(isValidIPsec({ ...form, operatorCA: "not PEM" })).toBe(false);
  });

  it("keeps a stored pre-shared key unless a new one is typed", () => {
    const stored = ipsecForm({
      segw: { address: "203.0.113.1" },
      auth: "psk",
      psk_set: true,
      inner_addresses: ["192.0.2.10"],
      operator_networks: ["10.45.0.0/16"],
    });

    expect(isValidIPsec(stored)).toBe(true);
    expect(ipsecParams(stored)).toEqual({
      segw: { address: "203.0.113.1", id: undefined },
      local_id: undefined,
      auth: "psk",
      psk: undefined,
      inner_addresses: ["192.0.2.10"],
      operator_networks: ["10.45.0.0/16"],
    });

    const fresh = { ...stored, pskSet: false };
    expect(pskError(fresh)).toBe("Required");
    expect(pskError({ ...fresh, psk: "short" })).toBe("16 to 256 characters");
    expect(isValidIPsec({ ...fresh, psk: generatePSK() })).toBe(true);
    expect(ipsecParams({ ...stored, psk: "0123456789abcdef" }).psk).toBe(
      "0123456789abcdef",
    );
  });

  it("generates 32-character keys", () => {
    const key = generatePSK();
    expect(key).toMatch(/^[A-Za-z0-9]{32}$/);
    expect(generatePSK()).not.toBe(key);
  });

  it("checks addresses and networks", () => {
    expect(segwAddressError("203.0.113.1")).toBeUndefined();
    expect(segwAddressError("SeGW.example")).toBeUndefined();
    expect(segwAddressError("not a host!")).toBe("An IP address or an FQDN");

    const form = {
      ...ipsecForm(certificateIPsec()),
      innerIPv6: "",
      networks: [
        "10.45.0.0/16",
        "2001:db8::/32",
        "10.45.0.0/16",
        "10.0.0.0/0",
      ].map((address, key) => ({ key, address })),
    };
    expect(networkErrors(form)).toEqual([
      undefined,
      "Needs an inner IPv6 address",
      "Duplicate network",
      "An address or a prefix such as 10.45.0.0/16",
    ]);
    expect(isValidIPsec(form)).toBe(false);
  });
});
