import type { Credential, CredentialSummary, RotationPlan, Settings } from "./types";

export const DEMO_MODE = import.meta.env.VITE_DEMO_MODE === "true";

async function getJSON<T>(path: string, signal?: AbortSignal): Promise<T> {
  const response = await fetch(path, { headers: { Accept: "application/json" }, cache: "no-store", signal });
  if (!response.ok) {
    if (response.status === 503) throw new Error("The collector is still connecting.");
    if (response.status === 404) throw new Error("This credential is not in the current snapshot.");
    throw new Error(`The API returned ${response.status}.`);
  }
  return (await response.json()) as T;
}

export async function fetchCredentials(signal?: AbortSignal): Promise<CredentialSummary[]> {
  const body = await getJSON<{ items: CredentialSummary[] }>("/api/v1/credentials?limit=200", signal);
  return body.items;
}

export async function fetchCredential(id: string, signal?: AbortSignal): Promise<Credential> {
  const path = `/api/v1/credentials/${encodeURIComponent(id)}`;
  const [detail, plan] = await Promise.all([
    getJSON<{ credential: Credential }>(path, signal),
    getJSON<{ plan: RotationPlan }>(`${path}/plan`, signal),
  ]);
  return { ...detail.credential, plan: plan.plan };
}

export function fetchSettings(signal?: AbortSignal): Promise<Settings> {
  return getJSON<Settings>("/api/v1/settings", signal);
}
