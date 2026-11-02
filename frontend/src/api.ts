import type { DashboardData, Finding, ListResponse } from "./types";
import { demoDashboard } from "./demo-data";

export const DEMO_MODE = import.meta.env.VITE_DEMO_MODE === "true";

async function getJSON<T>(path: string, signal?: AbortSignal): Promise<T> {
  const response = await fetch(path, {
    headers: { Accept: "application/json" },
    cache: "no-store",
    signal,
  });
  if (!response.ok) {
    throw new Error(response.status === 503 ? "The collector is still connecting or degraded." : `API request failed (${response.status}).`);
  }
  return (await response.json()) as T;
}

export async function loadDashboard(signal?: AbortSignal): Promise<DashboardData> {
  if (DEMO_MODE) return demoDashboard;
  const [overview, externalSecrets, workloads, findings, settings] = await Promise.all([
    getJSON<DashboardData["overview"]>("/api/v1/overview", signal),
    getJSON<DashboardData["externalSecrets"]>("/api/v1/externalsecrets?limit=200", signal),
    getJSON<DashboardData["workloads"]>("/api/v1/workloads?limit=200", signal),
    getJSON<DashboardData["findings"]>("/api/v1/findings?limit=200", signal),
    getJSON<DashboardData["settings"]>("/api/v1/settings", signal),
  ]);
  return { overview, externalSecrets, workloads, findings, settings };
}

export async function loadFindings(signal?: AbortSignal): Promise<ListResponse<Finding>> {
  if (DEMO_MODE) return demoDashboard.findings;
  return getJSON<ListResponse<Finding>>("/api/v1/findings?limit=200", signal);
}
