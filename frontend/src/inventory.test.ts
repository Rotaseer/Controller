import { describe, expect, it } from "vitest";
import rawFixture from "./demo/fixture.json";
import {
  authLabel, bindingsOfSecret, buildOverview, candidateCredentials, consumersOf, convertCommands, filterSecrets, findSource,
  providerMark, providerName, readyState, secretFacets, secretsOfSource, shortVersion, sortSecrets, sortSources, sourceRefOf, spaced,
} from "./inventory";
import { NO_FILTERS } from "./route";
import type { Fixture, SecretSummary } from "./types";

const fixture = rawFixture as unknown as Fixture;
const secret = (namespace: string, name: string) => fixture.secrets.find((item) => item.namespace === namespace && item.name === name)!;

describe("labels", () => {
  it("names providers with text marks and auth methods in plain words", () => {
    expect(["aws", "azure", "vault", "gcp", "fake"].map(providerMark)).toEqual(["AWS", "Azure", "Vault", "GCP", "Fake"]);
    expect(providerName("vault")).toBe("HashiCorp Vault KV v2");
    expect(providerName("aws-secretsmanager")).toBe("AWS Secrets Manager");
    expect(providerName("")).toBe("Source missing");
    expect(authLabel("workloadIdentity")).toBe("Workload identity");
    expect(authLabel("tokenSecretRef")).toBe("Token in a Secret");
    expect(authLabel(undefined)).toBe("None");
  });

  it("turns conditions into a label and a tone", () => {
    expect(readyState("True", "Reachable")).toEqual({ label: "Ready", tone: "ok" });
    expect(readyState("False", "TargetNotOwned")).toEqual({ label: "Target not owned", tone: "failed" });
    expect(readyState("Unknown")).toEqual({ label: "Not reported yet", tone: "idle" });
    expect(spaced("RolloutDisabled")).toBe("Rollout disabled");
    expect(shortVersion("7f3c9a2e-1b4d-4c8a-9e21-5d6f0a8b3c71")).toBe("7f3c9a2e");
    expect(shortVersion("4")).toBe("4");
  });
});

describe("sources", () => {
  it("sorts by provider and finds a namespaced source", () => {
    expect(sortSources(fixture.sources).map((source) => source.provider)).toEqual(["aws", "azure", "vault", "gcp"]);
    expect(findSource(fixture.sources, { kind: "SecretSource", namespace: "ledger", name: "ledger-keyvault" })?.reason).toBe("Unauthorized");
    expect(findSource(fixture.sources, { kind: "SecretSource", name: "ledger-keyvault" })).toBeUndefined();
  });

  it("lists the SyncedSecrets that use a source", () => {
    const aws = secretsOfSource(fixture.secrets, { kind: "ClusterSecretSource", name: "aws-prod" });
    expect(aws.map((item) => `${item.namespace}/${item.name}`)).toEqual(["billing/orders-db", "checkout/orders-db", "payments/stripe-api-key"]);
    const local = { ...secret("ledger", "ledger-signing-key"), source: { kind: "SecretSource", name: "ledger-keyvault" } };
    expect(sourceRefOf(local)).toEqual({ kind: "SecretSource", namespace: "ledger", name: "ledger-keyvault" });
  });
});

describe("secret filters", () => {
  it("filters by source, namespace, status, rollout and text", () => {
    const names = (items: SecretSummary[]) => items.map((item) => `${item.namespace}/${item.name}`);
    expect(names(filterSecrets(fixture.secrets, { ...NO_FILTERS, source: "ClusterSecretSource/aws-prod", rollout: "Auto" }))).toEqual(["checkout/orders-db", "payments/stripe-api-key"]);
    expect(names(filterSecrets(fixture.secrets, { ...NO_FILTERS, ready: "failing" }))).toEqual(["ledger/ledger-signing-key"]);
    expect(names(filterSecrets(fixture.secrets, { ...NO_FILTERS, ready: "unknown" }))).toEqual(["analytics/warehouse-loader"]);
    expect(names(filterSecrets(fixture.secrets, { ...NO_FILTERS, namespace: "billing" }))).toEqual(["billing/orders-db"]);
    expect(names(filterSecrets(fixture.secrets, { ...NO_FILTERS, query: "  PROD/ORDERS " }))).toEqual(["billing/orders-db", "checkout/orders-db"]);
    expect(names(filterSecrets(fixture.secrets, { ...NO_FILTERS, source: "SecretSource/ledger/ledger-keyvault" }))).toEqual(["ledger/ledger-signing-key"]);
    expect(filterSecrets(fixture.secrets, NO_FILTERS)).toHaveLength(8);
  });

  it("puts problems first and builds the filter options", () => {
    expect(sortSecrets(fixture.secrets).slice(0, 2).map((item) => item.name)).toEqual(["ledger-signing-key", "warehouse-loader"]);
    const facets = secretFacets(fixture.secrets);
    expect(facets.namespaces).toEqual(["analytics", "billing", "checkout", "fraud", "ledger", "notifications", "payments", "reporting"]);
    expect(facets.sources.map((item) => item.id)).toContain("SecretSource/ledger/ledger-keyvault");
    expect(facets.sources.find((item) => item.id === "ClusterSecretSource/vault-platform")?.label).toBe("vault-platform (Vault)");
  });
});

describe("overview", () => {
  it("counts providers, sync health, verdicts and imports", () => {
    const overview = buildOverview(fixture.sources, fixture.secrets, fixture.credentials);
    expect(overview.providers.map((row) => [row.provider, row.ready, row.secrets])).toEqual([["aws", 1, 3], ["azure", 0, 1], ["vault", 1, 2], ["gcp", 1, 2]]);
    expect(overview.sync).toEqual({ ready: 6, failing: 1, unknown: 1, total: 8 });
    expect(overview.verdicts).toEqual({ BLOCKED: 2, UNKNOWN: 1, NEEDS_STEPS: 5, SAFE: 0 });
    expect(overview.imported).toBe(1);
    expect(overview.rotations).toEqual([]);
  });

  it("lists what needs attention without repeating a failing SyncedSecret", () => {
    const overview = buildOverview(fixture.sources, fixture.secrets, fixture.credentials);
    expect(overview.attention.map((item) => item.href)).toEqual([
      "#/sources/SecretSource/ledger/ledger-keyvault",
      "#/secrets/ledger/ledger-signing-key",
      "#/secrets/analytics/warehouse-loader",
      "#/credentials/wg773etccnz6xtyx",
    ]);
    expect(overview.attention[0]).toMatchObject({ tone: "failed", title: "Source ledger/ledger-keyvault is unauthorized" });
  });

  it("shows a rotation in progress", () => {
    const credentials = fixture.credentials.map((item) => (item.id === "jywg7ybosv6rcfhh" ? { ...item, rotationState: "CONSUMERS_PENDING" } : item));
    expect(buildOverview(fixture.sources, fixture.secrets, credentials).rotations.map((item) => item.id)).toEqual(["jywg7ybosv6rcfhh"]);
  });

  it("is quiet for an empty cluster", () => {
    const overview = buildOverview([], [], []);
    expect(overview.attention).toEqual([]);
    expect(overview.sync.total).toBe(0);
  });
});

describe("secret detail joins", () => {
  it("finds the bindings and consumers of one SyncedSecret", () => {
    const found = bindingsOfSecret(Object.values(fixture.details), { namespace: "checkout", name: "orders-db" });
    expect(found.map(({ credential }) => credential.id)).toEqual(["jywg7ybosv6rcfhh"]);
    expect(consumersOf(found).map(({ consumer }) => consumer.workload.name)).toEqual(["checkout-api"]);
    expect(consumersOf([...found, ...found])).toHaveLength(1);
  });

  it("narrows which credential details the live page loads", () => {
    expect(candidateCredentials(fixture.credentials, secret("billing", "orders-db")).map((item) => item.id)).toEqual(["jywg7ybosv6rcfhh"]);
    expect(candidateCredentials(fixture.credentials, { ...secret("billing", "orders-db"), namespace: "legacy" })).toEqual([]);
  });

  it("builds convert commands for ESO objects only", () => {
    expect(convertCommands(fixture.details["o2kjqtlz7cfgpnf4"])).toHaveLength(2);
    expect(convertCommands(fixture.details["jywg7ybosv6rcfhh"])).toEqual([]);
    const local = { ...fixture.details["o2kjqtlz7cfgpnf4"], key: { ...fixture.details["o2kjqtlz7cfgpnf4"].key, storeRef: "SecretStore/legacy/vault" } };
    expect(convertCommands(local)[1]).toBe("kubectl get secretstore vault -n legacy -o yaml | rotaseer convert eso -");
  });
});
