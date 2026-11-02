import type { Credential, CredentialSummary, Rotation, RotationPlan, Settings } from "./types";

export const DEMO_MODE = import.meta.env.VITE_DEMO_MODE === "true";

export class ApiError extends Error {
  constructor(message: string, readonly status: number) {
    super(message);
    this.name = "ApiError";
  }
}

async function getJSON<T>(path: string, signal?: AbortSignal): Promise<T> {
  const response = await fetch(path, { headers: { Accept: "application/json" }, cache: "no-store", signal });
  if (!response.ok) {
    if (response.status === 503) throw new ApiError("The collector is still connecting.", 503);
    if (response.status === 404) throw new ApiError("This credential is not in the current snapshot.", 404);
    throw new ApiError(`The API returned ${response.status}.`, response.status);
  }
  return (await response.json()) as T;
}

export async function fetchCredentials(signal?: AbortSignal): Promise<CredentialSummary[]> {
  const body = await getJSON<{ items: CredentialSummary[] }>("/api/v1/credentials?limit=200", signal);
  return body.items;
}

export interface CredentialDetail {
  credential: Credential;
  rotation: Rotation | null;
}

export async function fetchCredential(id: string, signal?: AbortSignal): Promise<CredentialDetail> {
  const path = `/api/v1/credentials/${encodeURIComponent(id)}`;
  const [detail, plan, rotation] = await Promise.all([
    getJSON<{ credential: Credential }>(path, signal),
    getJSON<{ plan: RotationPlan }>(`${path}/plan`, signal),
    fetchRotation(path, signal),
  ]);
  return { credential: { ...detail.credential, plan: plan.plan }, rotation };
}

// An older server has no rotation route, so a 404 means no rotation seen.
// Any other error fails the load, and the page keeps the last good data.
async function fetchRotation(path: string, signal?: AbortSignal): Promise<Rotation | null> {
  try {
    const body = await getJSON<{ rotation: Rotation | null }>(`${path}/rotation`, signal);
    return body.rotation ?? null;
  } catch (reason) {
    if (reason instanceof ApiError && reason.status === 404) return null;
    throw reason;
  }
}

export function fetchSettings(signal?: AbortSignal): Promise<Settings> {
  return getJSON<Settings>("/api/v1/settings", signal);
}
