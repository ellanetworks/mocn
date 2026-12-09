import { describe, expect, it } from "vitest";
import {
  bucketLabel,
  buckets,
  formatTraffic,
  stepFor,
  trafficRange,
} from "@/utils/traffic";

const NOW = Date.parse("2026-12-09T15:30:00Z");

describe("traffic utils", () => {
  it("formats bytes with decimal units", () => {
    expect(formatTraffic(0)).toBe("0 B");
    expect(formatTraffic(999)).toBe("999 B");
    expect(formatTraffic(1500)).toBe("1.50 kB");
    expect(formatTraffic(12_340_000)).toBe("12.3 MB");
    expect(formatTraffic(456_000_000_000)).toBe("456 GB");
    expect(formatTraffic(2_000_000_000_000)).toBe("2.00 TB");
  });

  it("aligns presets on UTC days", () => {
    expect(trafficRange({ preset: "7d", from: "", to: "" }, NOW)).toEqual({
      start: "2026-12-03T00:00:00.000Z",
      end: "2026-12-10T00:00:00.000Z",
    });
    expect(
      trafficRange({ preset: "yesterday", from: "", to: "" }, NOW),
    ).toEqual({
      start: "2026-12-08T00:00:00.000Z",
      end: "2026-12-09T00:00:00.000Z",
    });
    expect(trafficRange({ preset: "bogus", from: "", to: "" }, NOW)).toEqual(
      trafficRange({ preset: "7d", from: "", to: "" }, NOW),
    );
  });

  it("uses hours up to two days and days beyond", () => {
    const today = trafficRange({ preset: "today", from: "", to: "" }, NOW);
    const week = trafficRange({ preset: "7d", from: "", to: "" }, NOW);
    expect(stepFor(today.start, today.end)).toBe("hour");
    expect(stepFor(week.start, week.end)).toBe("day");
  });

  it("lists buckets up to now", () => {
    const hours = buckets(
      "2026-12-09T00:00:00Z",
      "2026-12-10T00:00:00Z",
      "hour",
      NOW,
    );
    expect(hours).toHaveLength(16);
    expect(hours.at(-1)).toBe("2026-12-09T15:00:00.000Z");
    expect(bucketLabel(hours.at(-1)!, "hour")).toBe("Dec 9 15:00");
    expect(bucketLabel(hours[0], "day")).toBe("Dec 9");
  });
});
