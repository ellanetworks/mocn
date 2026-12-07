import type { IPsecCertificate } from "@/queries/operators";
import { type AddressRow, isIPAddress } from "@/utils/operators";

export const MAX_SANS = 16;
export const EXPIRY_WARNING_DAYS = 30;

const DAY_MS = 86_400_000;

const SUBJECT_ATTRIBUTES = ["CN", "O", "OU", "C", "ST", "L", "DC"];

const DNS_NAME =
  /^(?=.{1,253}$)(\*\.)?([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)*[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/i;

export const subjectError = (subject: string) => {
  const s = subject.trim();
  if (s === "") return undefined;
  const types = s
    .split(/(?<!\\),/)
    .map((rdn) => rdn.split("=")[0]?.trim().toUpperCase() ?? "");
  const unknown = types.find((t) => !SUBJECT_ATTRIBUTES.includes(t));
  if (unknown !== undefined)
    return `"${unknown}" is not one of ${SUBJECT_ATTRIBUTES.join(", ")}`;
  if (!types.includes("CN") || !(types.includes("O") || types.includes("DC")))
    return "Needs CN, and O or DC";
  return undefined;
};

export const sanErrors = (rows: AddressRow[]) => {
  const seen = new Set<string>();
  return rows.map(({ address }) => {
    const a = address.trim().toLowerCase();
    if (a === "") return undefined;
    if (!isIPAddress(a) && !DNS_NAME.test(a))
      return "Not a DNS name or an IP address";
    if (seen.has(a)) return "Duplicate name";
    seen.add(a);
    return undefined;
  });
};

export const isValidSANs = (rows: AddressRow[]) =>
  rows.length > 0 &&
  rows.length <= MAX_SANS &&
  rows.every((r) => r.address.trim() !== "") &&
  sanErrors(rows).every((e) => e === undefined);

export const daysLeft = (certificate: IPsecCertificate, now = Date.now()) =>
  Math.floor((Date.parse(certificate.not_after) - now) / DAY_MS);

export type CertificateStatus = "expired" | "expiring" | "warnings" | "valid";

export const certificateStatus = (
  certificate: IPsecCertificate,
  now = Date.now(),
): CertificateStatus => {
  const days = daysLeft(certificate, now);
  if (days < 0) return "expired";
  if (days < EXPIRY_WARNING_DAYS) return "expiring";
  return certificate.warnings.length > 0 ? "warnings" : "valid";
};

export const certificateHint = (
  certificate: IPsecCertificate,
  now = Date.now(),
): string | undefined => {
  const days = daysLeft(certificate, now);
  const parts = [
    days >= 0 && days < EXPIRY_WARNING_DAYS
      ? `Expires in ${days} days.`
      : undefined,
    ...certificate.warnings,
  ].filter((p): p is string => p !== undefined);
  return parts.length > 0 ? parts.join(" ") : undefined;
};
