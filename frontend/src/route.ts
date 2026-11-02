export type Route = { page: "list" } | { page: "credential"; id: string } | { page: "scope" };

export function parseRoute(hash: string): Route {
  const path = hash.replace(/^#/, "");
  const match = path.match(/^\/credentials\/([a-z2-7]{16})$/);
  if (match) return { page: "credential", id: match[1] };
  if (path === "/scope") return { page: "scope" };
  return { page: "list" };
}

export function credentialHref(id: string): string {
  return `#/credentials/${id}`;
}
