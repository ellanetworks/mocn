import { describe, expect, it } from "vitest";
import type { IPsecCertificate } from "@/queries/operators";
import {
  certificateHint,
  certificateStatus,
  sanErrors,
  subjectError,
} from "@/utils/certificates";

describe("certificates", () => {
  it("checks the CSR subject", () => {
    expect(subjectError("CN=mocn.example,O=Neutral Host")).toBeUndefined();
    expect(subjectError("CN=mocn,DC=example,DC=com")).toBeUndefined();
    expect(subjectError("CN=a\\,b,O=x")).toBeUndefined();
    expect(subjectError("CN=mocn")).toBe("Needs CN, and O or DC");
    expect(subjectError("CN=mocn,EMAIL=x")).toMatch(/^"EMAIL" is not one of/);
  });

  it("checks the subject alternative names", () => {
    expect(
      sanErrors(
        ["mocn.example", "192.0.2.1", "MOCN.example", "not a name"].map(
          (address, key) => ({ key, address }),
        ),
      ),
    ).toEqual([
      undefined,
      undefined,
      "Duplicate name",
      "Not a DNS name or an IP address",
    ]);
  });

  it("tells the state of a certificate", () => {
    const now = Date.parse("2026-12-06T00:00:00Z");
    const cert = (not_after: string): IPsecCertificate => ({
      origin: "imported",
      subject: "CN=c,O=o",
      sans: [],
      not_after,
      warnings: [],
    });
    expect(certificateStatus(cert("2026-12-01T00:00:00Z"), now)).toBe(
      "expired",
    );
    expect(certificateStatus(cert("2026-12-20T00:00:00Z"), now)).toBe(
      "expiring",
    );
    expect(certificateHint(cert("2026-12-20T00:00:00Z"), now)).toBe(
      "Expires in 14 days.",
    );
    expect(certificateStatus(cert("2027-06-01T00:00:00Z"), now)).toBe("valid");
    expect(
      certificateStatus(
        { ...cert("2027-06-01T00:00:00Z"), warnings: ["w"] },
        now,
      ),
    ).toBe("warnings");
  });
});
