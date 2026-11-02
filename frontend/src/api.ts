import { bindingsOfSecret, candidateCredentials } from "./inventory";
import type { Binding, Credential, CredentialSummary, Rotation, RotationPlan, SecretSummary, Settings, SourceSummary } from "./types";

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
    if (response.status === 404) throw new ApiError("This item is not in the current snapshot.", 404);
    throw new ApiError(`The API returned ${response.status}.`, response.status);
  }
  return (await response.json()) as T;
}

const PAGE = 200;
const MAX_PAGES = 25;

// Reads every page of a list route. The server caps a page at 200 items.
export async function fetchAll<T>(path: string, signal?: AbortSignal): Promise<T[]> {
  const items: T[] = [];
  for (let page = 0; page < MAX_PAGES; page += 1) {
    const separator = path.includes("?") ? "&" : "?";
    const body = await getJSON<{ items: T[]; total?: number }>(`${path}${separator}limit=${PAGE}&offset=${items.length}`, signal);
    items.push(...body.items);
    if (body.items.length < PAGE || (body.total !== undefined && items.length >= body.total)) break;
  }
  return items;
}

export function fetchCredentials(signal?: AbortSignal): Promise<CredentialSummary[]> {
  return fetchAll<CredentialSummary>("/api/v1/credentials", signal);
}

export function fetchSources(signal?: AbortSignal): Promise<SourceSummary[]> {
  return fetchAll<SourceSummary>("/api/v1/sources", signal);
}

export function fetchSecrets(signal?: AbortSignal): Promise<SecretSummary[]> {
  return fetchAll<SecretSummary>("/api/v1/secrets", signal);
}

export interface Inventory {
  sources: SourceSummary[];
  secrets: SecretSummary[];
  credentials: CredentialSummary[];
}

export async function fetchInventory(signal?: AbortSignal): Promise<Inventory> {
  const [sources, secrets, credentials] = await Promise.all([fetchSources(signal), fetchSecrets(signal), fetchCredentials(signal)]);
  return { sources, secrets, credentials };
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

export interface SecretDetail {
  secret: SecretSummary;
  sources: SourceSummary[];
  credentials: CredentialSummary[];
  found: Array<{ credential: Credential; binding: Binding }>;
}

// There is no single SyncedSecret route, so the page joins the lists with the credential details it needs.
export async function fetchSecretDetail(namespace: string, name: string, signal?: AbortSignal): Promise<SecretDetail> {
  const { sources, secrets, credentials } = await fetchInventory(signal);
  const secret = secrets.find((item) => item.namespace === namespace && item.name === name);
  if (!secret) throw new ApiError("This SyncedSecret is not in the current snapshot.", 404);
  const details = await Promise.all(candidateCredentials(credentials, secret).map((item) =>
    getJSON<{ credential: Credential }>(`/api/v1/credentials/${encodeURIComponent(item.id)}`, signal).then((body) => body.credential)));
  return { secret, sources, credentials, found: bindingsOfSecret(details, secret) };
}

export function fetchSettings(signal?: AbortSignal): Promise<Settings> {
  return getJSON<Settings>("/api/v1/settings", signal);
}
