import { afterEach, describe, expect, it, vi } from "vitest";

describe("static demo mode", () => {
  afterEach(() => {
    vi.unstubAllEnvs();
    vi.restoreAllMocks();
    vi.resetModules();
  });

  it("serves synthetic dashboard data without calling the API", async () => {
    vi.stubEnv("VITE_DEMO_MODE", "true");
    vi.resetModules();
    const fetchSpy = vi.spyOn(globalThis, "fetch");
    const { loadDashboard } = await import("./api");

    const dashboard = await loadDashboard();

    expect(dashboard.externalSecrets.items).toHaveLength(3);
    expect(dashboard.settings.connectionStatus).toBe("Demo");
    expect(fetchSpy).not.toHaveBeenCalled();
  });

  it("serves demo findings without calling the API", async () => {
    vi.stubEnv("VITE_DEMO_MODE", "true");
    vi.resetModules();
    const fetchSpy = vi.spyOn(globalThis, "fetch");
    const { loadFindings } = await import("./api");

    const findings = await loadFindings();

    expect(findings.items).toHaveLength(3);
    expect(fetchSpy).not.toHaveBeenCalled();
  });
});
