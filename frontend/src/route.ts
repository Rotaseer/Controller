import type { ObjectRef } from "./types";

export interface SecretFilters {
  query: string;
  source: string; // sourceId, or "" for all
  namespace: string;
  ready: string; // "", ready, failing, unknown
  rollout: string; // "", Auto, Manual
}

export const NO_FILTERS: SecretFilters = { query: "", source: "", namespace: "", ready: "", rollout: "" };

export type Route =
  | { page: "overview" }
  | { page: "sources" }
  | { page: "source"; kind: string; namespace?: string; name: string }
  | { page: "secrets"; filters: SecretFilters }
  | { page: "secret"; namespace: string; name: string }
  | { page: "credentials" }
  | { page: "credential"; id: string }
  | { page: "cli" }
  | { page: "scope" };

export type Page = Route["page"];

const NAME = "[A-Za-z0-9][A-Za-z0-9._-]*";
const SOURCE_KINDS = "SecretSource|ClusterSecretSource";

function parseFilters(search: string): SecretFilters {
  const params = new URLSearchParams(search);
  const pick = (name: string, allowed?: string[]) => {
    const value = params.get(name) ?? "";
    return allowed && !allowed.includes(value) ? "" : value;
  };
  return {
    query: pick("q"),
    source: pick("source"),
    namespace: pick("namespace"),
    ready: pick("ready", ["", "ready", "failing", "unknown"]),
    rollout: pick("rollout", ["", "Auto", "Manual"]),
  };
}

export function parseRoute(hash: string): Route {
  const raw = hash.replace(/^#/, "");
  const [path, search = ""] = raw.split("?");
  let match = path.match(/^\/credentials\/([a-z2-7]{16})$/);
  if (match) return { page: "credential", id: match[1] };
  match = path.match(new RegExp(`^/sources/(${SOURCE_KINDS})/(?:(${NAME})/)?(${NAME})$`));
  if (match) {
    if (match[1] === "SecretSource" && !match[2]) return { page: "sources" };
    if (match[1] === "ClusterSecretSource" && match[2]) return { page: "sources" };
    return match[2] ? { page: "source", kind: match[1], namespace: match[2], name: match[3] } : { page: "source", kind: match[1], name: match[3] };
  }
  match = path.match(new RegExp(`^/secrets/(${NAME})/(${NAME})$`));
  if (match) return { page: "secret", namespace: match[1], name: match[2] };
  switch (path) {
    case "/sources": return { page: "sources" };
    case "/secrets": return { page: "secrets", filters: parseFilters(search) };
    case "/credentials": return { page: "credentials" };
    case "/cli": return { page: "cli" };
    case "/scope": return { page: "scope" };
    default: return { page: "overview" };
  }
}

// The nav section a page belongs to.
export function section(page: Page): Page {
  if (page === "source") return "sources";
  if (page === "secret") return "secrets";
  if (page === "credential") return "credentials";
  return page;
}

export function credentialHref(id: string): string {
  return `#/credentials/${id}`;
}

export function sourceId(ref: ObjectRef): string {
  return ref.namespace ? `${ref.kind}/${ref.namespace}/${ref.name}` : `${ref.kind}/${ref.name}`;
}

export function sourceHref(ref: ObjectRef): string {
  return `#/sources/${sourceId(ref)}`;
}

export function secretHref(namespace: string, name: string): string {
  return `#/secrets/${namespace}/${name}`;
}

export function secretsHref(filters: Partial<SecretFilters> = {}): string {
  const params = new URLSearchParams();
  const names: Record<keyof SecretFilters, string> = { query: "q", source: "source", namespace: "namespace", ready: "ready", rollout: "rollout" };
  for (const key of Object.keys(names) as Array<keyof SecretFilters>) {
    const value = filters[key];
    if (value) params.set(names[key], value);
  }
  const text = params.toString();
  return text ? `#/secrets?${text}` : "#/secrets";
}

// A stable key for a route, so the page scrolls to the top only when it really changes.
export function routeKey(route: Route): string {
  switch (route.page) {
    case "credential": return `credential:${route.id}`;
    case "source": return `source:${sourceId(route)}`;
    case "secret": return `secret:${route.namespace}/${route.name}`;
    default: return route.page;
  }
}
