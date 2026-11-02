import { describe, expect, it } from "vitest";
import rawFixture from "./demo/fixture.json";
import { buildResourceMap, childrenOf, consumerAnchor } from "./mapData";
import type { Binding, Consumer, Credential, Fixture } from "./types";

const fixture = rawFixture as unknown as Fixture;
const STORY = "jywg7ybosv6rcfhh";
const story = fixture.details[STORY];
const step = (index: number) => fixture.story[index].rotation;
const OLD = "2c81e5f0-9a3b-4d27-8c64-1e0f7b9d2a55";

const consumer = (name: string, patch: Partial<Consumer> = {}): Consumer => ({
  workload: { kind: "Deployment", namespace: "team", name }, mode: "env", reloadHint: "none", rolloutComplete: true, ...patch,
});

const binding = (name: string, consumers: Consumer[], patch: Partial<Binding> = {}): Binding => ({
  externalSecret: { kind: "ExternalSecret", namespace: "team", name }, targetSecret: name, refreshPolicy: "Periodic",
  refreshInterval: "1h", syncState: "healthy", consumers, ...patch,
});

const credential = (bindings: Binding[]): Credential => ({ ...story, bindings });

describe("resource map builder", () => {
  it("lays out the remote key, SyncedSecrets, Secrets and workloads, all idle before a rotation", () => {
    const map = buildResourceMap(story, null);
    expect(map.columns).toBe(4);
    expect(map.rows).toBe(2);
    expect(map.nodes.map((node) => node.kind)).toEqual(["store", "external", "secret", "workload", "external", "secret", "workload"]);
    expect(map.edges).toHaveLength(6);
    expect(map.nodes.every((node) => node.tone === "idle")).toBe(true);
    expect(map.nodes[0]).toMatchObject({ label: "Remote key", name: "prod/orders-db", chip: "No rotation seen", span: 2 });
    expect(map.nodes.filter((node) => node.kind === "external").map((node) => [node.label, node.chip])).toEqual([
      ["SyncedSecret", "Synced, rollout Manual"], ["SyncedSecret", "Synced, rollout Auto"],
    ]);
    expect(map.nodes.filter((node) => node.kind === "secret").map((node) => node.chip)).toEqual(["Holds version 2c81e5f0", "Holds version 2c81e5f0"]);
    expect(map.nodes.filter((node) => node.kind === "workload").map((node) => node.chip)).toEqual(["subPath file", "Env variable"]);
    expect(map.edges.map((edge) => edge.label)).toContain("SyncedSecret billing/orders-db reads remote key prod/orders-db. Synced, rollout Manual.");
  });

  it("links each workload to its consumer row", () => {
    const map = buildResourceMap(story, null);
    const worker = map.nodes.find((node) => node.name === "invoice-worker")!;
    expect(worker.anchor).toBe(consumerAnchor(story.bindings[0], story.bindings[0].consumers[0].workload));
    expect(map.nodes.filter((node) => node.anchor).map((node) => node.kind)).toEqual(["workload", "workload"]);
  });

  it("shows the new version while every Secret still holds the old one", () => {
    const map = buildResourceMap(story, step(1));
    expect(map.nodes[0]).toMatchObject({ chip: "New version 7f3c9a2e", tone: "ok", at: step(1)!.t0 });
    expect(map.nodes.filter((node) => node.kind === "external").every((node) => node.tone === "pending")).toBe(true);
    expect(map.nodes.filter((node) => node.kind === "secret").map((node) => [node.chip, node.tone])).toEqual([
      ["Holds version 2c81e5f0", "pending"], ["Holds version 2c81e5f0", "pending"],
    ]);
    expect(map.edges.filter((edge) => edge.tone === "pending")).toHaveLength(6);
  });

  it("grades each workload during verification", () => {
    const map = buildResourceMap(story, step(2));
    const node = (name: string) => map.nodes.find((item) => item.name === name)!;
    expect(node("checkout-api")).toMatchObject({ tone: "ok", grade: "A", chip: "Adopted" });
    expect(node("invoice-worker")).toMatchObject({ tone: "pending", grade: "D", chip: "Waiting for restart" });
    expect(map.nodes.find((item) => item.id === "es:billing/orders-db")).toMatchObject({ chip: "Updated", tone: "ok", at: "2026-11-02T10:01:10Z" });
    expect(map.nodes.find((item) => item.id === "secret:billing/orders-db")).toMatchObject({ chip: "Holds version 7f3c9a2e", tone: "ok" });
    const pending = map.edges.filter((edge) => edge.tone === "pending");
    expect(pending.map((edge) => edge.to)).toEqual([node("invoice-worker").id]);
    expect(pending[0].label).toBe("Deployment billing/invoice-worker reads Secret billing/orders-db as subpath file. Waiting for restart.");
  });

  it("marks every edge adopted and the key ready to retire at the end", () => {
    expect(buildResourceMap(story, step(3)).edges.every((edge) => edge.tone === "ok")).toBe(true);
    expect(buildResourceMap(story, step(4)).nodes[0]).toMatchObject({ chip: "Old version can retire", tone: "ok" });
  });

  it("shows a failing sync with its reason", () => {
    const map = buildResourceMap(fixture.details["zqlbcg3mi4l67nns"], null);
    expect(map.nodes.find((node) => node.kind === "external")).toMatchObject({ parent: "store", chip: "Sync failing, unauthorized", tone: "failed", column: 1 });
    expect(map.edges.filter((edge) => edge.tone === "failed").map((edge) => edge.id)).toEqual(["store>es:ledger/ledger-signing-key", "es:ledger/ledger-signing-key>secret:ledger/ledger-signing-key"]);
  });

  it("keeps the ESO kinds for an imported credential", () => {
    const map = buildResourceMap(fixture.details["o2kjqtlz7cfgpnf4"], null);
    expect(map.nodes.find((node) => node.kind === "external")).toMatchObject({ label: "ExternalSecret", chip: "Synced" });
    expect(map.nodes.find((node) => node.kind === "secret")).toMatchObject({ chip: "Value not shown" });
  });

  it("gives each of twelve workloads its own row", () => {
    const many = Array.from({ length: 12 }, (_, index) => consumer(`app-${index}`));
    const map = buildResourceMap(credential([binding("db", many)]), null);
    expect(map.rows).toBe(12);
    expect(map.nodes.filter((node) => node.kind === "workload").map((node) => node.row)).toEqual([...Array(12).keys()]);
    expect(map.nodes.find((node) => node.kind === "external")).toMatchObject({ row: 0, span: 12 });
    expect(map.nodes[0].span).toBe(12);
  });

  it("keeps a row for a Secret nobody reads and merges containers of one workload", () => {
    const map = buildResourceMap(credential([
      binding("unused", []),
      binding("db", [consumer("api", { container: "a" }), consumer("api", { container: "b", mode: "subPath" })]),
    ]), null);
    expect(map.rows).toBe(2);
    const workloads = map.nodes.filter((node) => node.kind === "workload");
    expect(workloads).toHaveLength(1);
    expect(workloads[0]).toMatchObject({ row: 1, chip: "Env variable, subPath file" });
    expect(childrenOf(map, "secret:team/unused")).toEqual([]);
  });

  it("adds a column for ClusterExternalSecret parents and mixes them with plain bindings", () => {
    const parent = { kind: "ClusterExternalSecret", name: "shared" };
    const map = buildResourceMap(credential([
      binding("a", [consumer("x")], { parent }),
      binding("b", [consumer("y")]),
      binding("c", [consumer("z")], { externalSecret: { kind: "ExternalSecret", namespace: "other", name: "c" }, parent }),
    ]), null);
    expect(map.columns).toBe(5);
    expect(childrenOf(map, "ces:shared").map((node) => node.id)).toEqual(["es:team/a", "es:other/c"]);
    expect(childrenOf(map, "store").map((node) => node.id)).toEqual(["ces:shared", "es:team/b"]);
    expect(map.nodes.find((node) => node.id === "ces:shared")).toMatchObject({ row: 0, span: 2, chip: "Owns 2" });
    expect(map.nodes.find((node) => node.id === "es:team/b")).toMatchObject({ row: 2, column: 2 });
  });

  it("shows workloads the verifier skips as idle, not pending", () => {
    const job = consumer("migrate", { workload: { kind: "Job", namespace: "team", name: "migrate" } });
    const puller = consumer("puller", { mode: "imagePull" });
    const api = consumer("api");
    const rotation = { ...step(4)!, consumers: [{ ...step(4)!.consumers[0], workload: api.workload }] };
    expect(rotation.state).toBe("RETIRE_READY");
    const map = buildResourceMap(credential([binding("db", [job, puller, api])]), rotation);
    const node = (name: string) => map.nodes.find((item) => item.name === name)!;
    expect(node("migrate")).toMatchObject({ chip: "Not running", tone: "idle" });
    expect(node("puller")).toMatchObject({ chip: "Image pull only", tone: "idle" });
    expect(node("api")).toMatchObject({ tone: "ok" });
    expect(map.edges.some((edge) => edge.tone === "pending")).toBe(false);
  });

  it("returns a lone key node when nothing syncs the value", () => {
    const map = buildResourceMap(credential([]), null);
    expect(map.nodes).toHaveLength(1);
    expect(map.edges).toEqual([]);
    expect(map.rows).toBe(1);
  });

  it("never puts a value in the map", () => {
    const text = JSON.stringify([0, 1, 2, 3, 4].map((index) => buildResourceMap(story, step(index))));
    expect(text).not.toContain("demo-password");
    expect(text).toContain(OLD.slice(0, 8));
  });
});
