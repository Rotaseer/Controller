import { refName } from "./format";
import { sourceId, type SecretFilters } from "./route";
import type { Binding, Consumer, Credential, CredentialSummary, ObjectRef, SecretSummary, SourceSummary } from "./types";

// Pure functions that shape sources, secrets and credentials for the pages.

export type Tone = "ok" | "pending" | "failed" | "idle";

export const PROVIDERS = ["aws", "azure", "vault", "gcp", "fake"] as const;

const providerNames: Record<string, { mark: string; name: string; location: string }> = {
  aws: { mark: "AWS", name: "AWS Secrets Manager", location: "Region" },
  "aws-secretsmanager": { mark: "AWS", name: "AWS Secrets Manager", location: "Region" },
  azure: { mark: "Azure", name: "Azure Key Vault", location: "Vault URL" },
  vault: { mark: "Vault", name: "HashiCorp Vault KV v2", location: "Server" },
  gcp: { mark: "GCP", name: "Google Secret Manager", location: "Project" },
  fake: { mark: "Fake", name: "Fake provider", location: "Data" },
};

export function providerMark(provider: string): string {
  return providerNames[provider]?.mark ?? (provider || "None");
}

export function providerName(provider: string): string {
  return providerNames[provider]?.name ?? (provider ? `Provider ${provider}` : "Source missing");
}

export function locationLabel(provider: string): string {
  return providerNames[provider]?.location ?? "Location";
}

const authLabels: Record<string, string> = {
  serviceAccount: "Service account",
  secretRef: "Access key in a Secret",
  workloadIdentity: "Workload identity",
  clientSecretRef: "Client secret in a Secret",
  kubernetes: "Kubernetes auth",
  tokenSecretRef: "Token in a Secret",
  serviceAccountKeyRef: "Service account key in a Secret",
  jwt: "Service account token",
};

export function authLabel(method?: string): string {
  if (!method) return "None";
  return authLabels[method] ?? method;
}

export function readyState(ready: string, reason?: string): { label: string; tone: Tone } {
  if (ready === "True") return { label: reason === "Synced" || reason === "Reachable" || !reason ? "Ready" : `Ready, ${spaced(reason)}`, tone: "ok" };
  if (ready === "False") return { label: reason ? spaced(reason) : "Not ready", tone: "failed" };
  return { label: "Not reported yet", tone: "idle" };
}

// Turns a condition reason such as TargetNotOwned into "Target not owned".
export function spaced(reason: string): string {
  const words = reason.replace(/([a-z0-9])([A-Z])/g, "$1 $2").toLowerCase();
  return words.charAt(0).toUpperCase() + words.slice(1);
}

export function readyBucket(ready: string): "ready" | "failing" | "unknown" {
  if (ready === "True") return "ready";
  if (ready === "False") return "failing";
  return "unknown";
}

export function sourceTitle(source: ObjectRef): string {
  return source.namespace ? `${source.namespace}/${source.name}` : source.name;
}

export function scopeLabel(kind: string): string {
  return kind === "ClusterSecretSource" ? "Cluster" : "Namespace";
}

export function sortSources(sources: SourceSummary[]): SourceSummary[] {
  const order = (provider: string) => {
    const index = (PROVIDERS as readonly string[]).indexOf(provider);
    return index < 0 ? PROVIDERS.length : index;
  };
  return [...sources].sort((a, b) => order(a.provider) - order(b.provider) || sourceTitle(a).localeCompare(sourceTitle(b)));
}

export function secretsOfSource(secrets: SecretSummary[], source: ObjectRef): SecretSummary[] {
  const id = sourceId(source);
  return secrets.filter((secret) => sourceId(sourceRefOf(secret)) === id);
}

// A SyncedSecret that uses a SecretSource names it without a namespace, because it must be its own.
export function sourceRefOf(secret: SecretSummary): ObjectRef {
  const { kind, name } = secret.source;
  if (kind === "SecretSource") return { kind, namespace: secret.source.namespace || secret.namespace, name };
  return { kind, name };
}

export function findSource(sources: SourceSummary[], ref: ObjectRef): SourceSummary | undefined {
  const id = sourceId(ref);
  return sources.find((source) => sourceId(source) === id);
}

export function filterSecrets(items: SecretSummary[], filters: SecretFilters): SecretSummary[] {
  const needle = filters.query.trim().toLowerCase();
  return items.filter((item) => {
    if (filters.source && sourceId(sourceRefOf(item)) !== filters.source) return false;
    if (filters.namespace && item.namespace !== filters.namespace) return false;
    if (filters.ready && readyBucket(item.ready) !== filters.ready) return false;
    if (filters.rollout && item.rollout !== filters.rollout) return false;
    if (!needle) return true;
    return [item.namespace, item.name, item.target, item.source.name, item.sourceProvider, ...item.remoteKeys].join(" ").toLowerCase().includes(needle);
  });
}

// Problems first, then by namespace and name.
export function sortSecrets(items: SecretSummary[]): SecretSummary[] {
  const rank = { failing: 0, unknown: 1, ready: 2 };
  return [...items].sort((a, b) => rank[readyBucket(a.ready)] - rank[readyBucket(b.ready)] || a.namespace.localeCompare(b.namespace) || a.name.localeCompare(b.name));
}

export interface SecretFacets {
  sources: Array<{ id: string; label: string }>;
  namespaces: string[];
}

export function secretFacets(items: SecretSummary[]): SecretFacets {
  const sources = new Map<string, string>();
  for (const item of items) {
    const ref = sourceRefOf(item);
    sources.set(sourceId(ref), `${sourceTitle(ref)} (${providerMark(item.sourceProvider)})`);
  }
  return {
    sources: [...sources].map(([id, label]) => ({ id, label })).sort((a, b) => a.label.localeCompare(b.label)),
    namespaces: [...new Set(items.map((item) => item.namespace))].sort(),
  };
}

export interface ProviderRow {
  provider: string;
  sources: number;
  ready: number;
  secrets: number;
}

export interface Overview {
  providers: ProviderRow[];
  sync: { ready: number; failing: number; unknown: number; total: number };
  namespaces: string[];
  rotations: CredentialSummary[];
  attention: Attention[];
  verdicts: Record<string, number>;
  imported: number;
}

export interface Attention {
  tone: Tone;
  title: string;
  detail: string;
  href: string;
}

const ACTIVE = new Set(["PENDING_SYNC", "SYNCED", "CONSUMERS_PENDING", "VERIFIED", "STALLED"]);

export function isRotating(state?: string): boolean {
  return Boolean(state) && ACTIVE.has(state!);
}

// Everything the overview needs, in one pass.
export function buildOverview(sources: SourceSummary[], secrets: SecretSummary[], credentials: CredentialSummary[]): Overview {
  const providers = new Map<string, ProviderRow>();
  for (const source of sources) {
    const row = providers.get(source.provider) ?? { provider: source.provider, sources: 0, ready: 0, secrets: 0 };
    row.sources += 1;
    if (source.ready === "True") row.ready += 1;
    row.secrets += source.syncedSecretCount;
    providers.set(source.provider, row);
  }
  const sync = { ready: 0, failing: 0, unknown: 0, total: secrets.length };
  for (const secret of secrets) sync[readyBucket(secret.ready)] += 1;

  const attention: Attention[] = [];
  for (const source of sortSources(sources)) {
    if (source.ready === "True") continue;
    const state = readyState(source.ready, source.reason);
    attention.push({
      tone: state.tone === "failed" ? "failed" : "pending",
      title: `Source ${sourceTitle(source)} is ${state.label.toLowerCase()}`,
      detail: `${source.syncedSecretCount} ${source.syncedSecretCount === 1 ? "SyncedSecret depends" : "SyncedSecrets depend"} on it.`,
      href: `#/sources/${sourceId(source)}`,
    });
  }
  for (const secret of sortSecrets(secrets)) {
    const bucket = readyBucket(secret.ready);
    if (bucket === "ready") continue;
    attention.push({
      tone: bucket === "failing" ? "failed" : "pending",
      title: `${secret.namespace}/${secret.name} ${bucket === "failing" ? "is not syncing" : "has not reported yet"}`,
      detail: bucket === "failing" ? `${spaced(secret.reason || "Not ready")}. The Secret keeps its last value.` : "The controller has not written a status for it.",
      href: `#/secrets/${secret.namespace}/${secret.name}`,
    });
  }
  const listed = secrets.filter((secret) => secret.ready !== "True").map((secret) => `${secret.namespace}/${secret.name}`);
  for (const credential of credentials) {
    if (credential.verdict !== "BLOCKED") continue;
    // A blocked plan caused by a failing SyncedSecret is already listed above.
    if (listed.some((name) => credential.reason?.includes(name))) continue;
    attention.push({ tone: "failed", title: `${credential.displayName} cannot rotate`, detail: credential.reason ?? "The plan is blocked.", href: `#/credentials/${credential.id}` });
  }

  const verdicts: Record<string, number> = { BLOCKED: 0, UNKNOWN: 0, NEEDS_STEPS: 0, SAFE: 0 };
  for (const credential of credentials) verdicts[credential.verdict] = (verdicts[credential.verdict] ?? 0) + 1;

  const order = (provider: string) => {
    const index = (PROVIDERS as readonly string[]).indexOf(provider);
    return index < 0 ? PROVIDERS.length : index;
  };
  return {
    providers: [...providers.values()].sort((a, b) => order(a.provider) - order(b.provider)),
    sync,
    namespaces: [...new Set(secrets.map((secret) => secret.namespace))].sort(),
    rotations: credentials.filter((credential) => isRotating(credential.rotationState) || credential.rotationState === "RETIRE_READY"),
    attention,
    verdicts,
    imported: credentials.filter((credential) => credential.origin === "eso").length,
  };
}

// The bindings in credential details that belong to one SyncedSecret.
export function bindingsOfSecret(details: Credential[], secret: { namespace: string; name: string }): Array<{ credential: Credential; binding: Binding }> {
  const found: Array<{ credential: Credential; binding: Binding }> = [];
  for (const credential of details) {
    for (const binding of credential.bindings) {
      const ref = binding.externalSecret;
      if (ref.kind === "SyncedSecret" && ref.namespace === secret.namespace && ref.name === secret.name) found.push({ credential, binding });
    }
  }
  return found;
}

// Credentials that may be read by this SyncedSecret, to narrow what the live page loads.
export function candidateCredentials(credentials: CredentialSummary[], secret: SecretSummary): CredentialSummary[] {
  return credentials.filter((credential) => credential.origin !== "eso" && credential.namespaces.includes(secret.namespace) && secret.remoteKeys.includes(credential.key.key));
}

// One entry per workload, even when the same workload reads through two credentials.
export function consumersOf(found: Array<{ binding: Binding }>): Array<{ consumer: Consumer; binding: Binding }> {
  const seen = new Set<string>();
  const out: Array<{ consumer: Consumer; binding: Binding }> = [];
  for (const { binding } of found) {
    for (const consumer of binding.consumers) {
      const key = `${consumer.workload.kind}/${refName(consumer.workload)}/${consumer.container ?? ""}/${consumer.mode}`;
      if (seen.has(key)) continue;
      seen.add(key);
      out.push({ consumer, binding });
    }
  }
  return out;
}

export function shortVersion(version?: string): string {
  if (!version) return "";
  return version.length > 12 ? version.slice(0, 8) : version;
}

// The ESO objects a credential imports, as commands that turn them into rotaseer manifests.
export function convertCommands(credential: Credential): string[] {
  const commands: string[] = [];
  for (const binding of credential.bindings) {
    const ref = binding.externalSecret;
    if (ref.kind !== "ExternalSecret") continue;
    commands.push(`kubectl get externalsecret ${ref.name} -n ${ref.namespace} -o yaml | rotaseer convert eso -`);
  }
  const [kind, ...rest] = credential.key.storeRef.split("/");
  if (kind === "ClusterSecretStore" && rest.length === 1) commands.push(`kubectl get clustersecretstore ${rest[0]} -o yaml | rotaseer convert eso -`);
  if (kind === "SecretStore" && rest.length === 2) commands.push(`kubectl get secretstore ${rest[1]} -n ${rest[0]} -o yaml | rotaseer convert eso -`);
  return [...new Set(commands)];
}
