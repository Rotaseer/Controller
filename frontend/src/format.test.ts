import { describe, expect, it } from "vitest";
import { severityTone, timeAgo, titleCase } from "./format";

describe("dashboard labels", () => {
  it("formats normalized mechanism names", () => {
    expect(titleCase("environment-from")).toBe("Environment From");
  });

  it("keeps missing or invalid timestamps explicit", () => {
    expect(timeAgo()).toBe("Not observed");
    expect(timeAgo("not-a-date")).toBe("Unknown");
  });

  it("uses consistent severity tones", () => {
    expect(severityTone("critical")).toBe("danger");
    expect(severityTone("medium")).toBe("warning");
    expect(severityTone("informational")).toBe("neutral");
  });
});
