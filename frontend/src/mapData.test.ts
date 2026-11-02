import { describe, expect, it } from "vitest";
import rawFixture from "./demo/fixture.json";
import { buildResourceMap, childrenOf, consumerAnchor } from "./mapData";
import type { Binding, Consumer, Credential, Fixture } from "./types";

const fixture = rawFixture as unknown as Fixture;
const story = fixture.details["w77q3mmzypexfsqj"];
const step = (index: number) => fixture.story[index].rotation;

const consumer = (name: string, patch: Partial<Consumer> = {}): Consumer => ({
  workload: { kind: "Deployment", namespace: "team", name }, mode: "env", reloadHint: "none", rolloutComplete: true, ...patch,
});

const binding = (name: string, consumers: Consumer[], patch: Partial<Binding> = {}): Binding => ({
  externalSecret: { kind: "ExternalSecret", namespace: "team", name }, targetSecret: name, refreshPolicy: "Periodic",
  refreshInterval: "1h", syncState: "healthy", consumers, ...patch,
});

const credential = (bindings: Binding[]): Credential => ({ ...story, bindings });

describe("resource map builder", () => {
  it("lays out store, parent, ExternalSecrets, Secrets and workloads, all idle before a rotation", () => {
    const map = buildResourceMap(story, null);
    expect(map.columns).toBe(5);
    expect(map.rows).toBe(2);
    expect(map.nodes.map((node) => node.kind)).toEqual(["store", "cluster", "external", "secret", "workload", "external", "secret", "workload"]);
    expect(map.edges).toHaveLength(7);
    expect(map.nodes.every((node) => node.tone === "idle")).toBe(true);
    expect(map.edges.every((edge) => edge.tone === "idle")).toBe(true);
    expect(map.nodes.find((node) => node.kind === "store")).toMatchObject({ name: "prod/orders-db", chip: "No rotation seen", span: 2 });
    expect(map.nodes.find((node) => node.kind === "cluster")).toMatchObject({ label: "ClusterExternalSecret", chip: "Owns 2", span: 2 });
    expect(map.nodes.filter((node) => node.kind === "secret").map((node) => node.chip)).toEqual(["Value not read", "Value not read"]);
    expect(map.nodes.filter((node) => node.kind === "workload").map((node) => node.chip)).toEqual(["subPath file", "Env variable"]);
  });

  it("links each workload to its consumer row", () => {
    const map = buildResourceMap(story, null);
    const worker = map.nodes.find((node) => node.name === "invoice-worker")!;
    expect(worker.anchor).toBe(consumerAnchor(story.bindings[0], story.bindings[0].consumers[0].workload));
    expect(map.nodes.filter((node) => node.anchor).map((node) => node.kind)).toEqual(["workload", "workload"]);
  });

  it("shows the store change while everything downstream waits for sync", () => {
    const map = buildResourceMap(story, step(1));
    expect(map.nodes[0]).toMatchObject({ chip: "Changed", tone: "ok", at: step(1)!.t0 });
    expect(map.nodes.filter((node) => node.kind === "external").every((node) => node.tone === "pending")).toBe(true);
    expect(map.nodes.find((node) => node.kind === "cluster")).toMatchObject({ chip: "0 of 2 updated", tone: "pending" });
    expect(map.edges.filter((edge) => edge.tone === "pending")).toHaveLength(7);
  });

  it("grades each workload during verification", () => {
    const map = buildResourceMap(story, step(2));
    const node = (name: string) => map.nodes.find((item) => item.name === name)!;
    expect(node("checkout-api")).toMatchObject({ tone: "ok", grade: "A", chip: "Adopted" });
    expect(node("invoice-worker")).toMatchObject({ tone: "pending", grade: "D", chip: "Waiting for restart" });
    expect(map.nodes.find((item) => item.kind === "cluster")).toMatchObject({ chip: "2 of 2 updated", tone: "ok" });
    const external = map.nodes.find((item) => item.id === "es:billing/orders-db")!;
    expect(external).toMatchObject({ chip: "Updated", tone: "ok", at: "2026-11-02T10:02:00Z" });
    const pending = map.edges.filter((edge) => edge.tone === "pending");
    expect(pending.map((edge) => edge.to)).toEqual([node("invoice-worker").id]);
    expect(pending[0].label).toBe("Deployment billing/invoice-worker reads Secret billing/orders-db as subpath file. Waiting for restart.");
  });

  it("marks every edge adopted and the store ready to retire at the end", () => {
    expect(buildResourceMap(story, step(3)).edges.every((edge) => edge.tone === "ok")).toBe(true);
    expect(buildResourceMap(story, step(4)).nodes[0]).toMatchObject({ chip: "Old version can retire", tone: "ok" });
  });

  it("skips the parent column and shows failing sync without a ClusterExternalSecret", () => {
    const map = buildResourceMap(fixture.details["hivlqxtyd2c62l7g"], null);
    expect(map.columns).toBe(4);
    expect(map.nodes.find((node) => node.kind === "external")).toMatchObject({ parent: "store", chip: "Sync failing", tone: "failed", column: 1 });
    expect(map.edges.filter((edge) => edge.tone === "failed").map((edge) => edge.id)).toEqual(["store>es:ledger/ledger-signing-key", "es:ledger/ledger-signing-key>secret:ledger/ledger-signing-key"]);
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

  it("mixes bindings with and without a parent", () => {
    const parent = { kind: "ClusterExternalSecret", name: "shared" };
    const map = buildResourceMap(credential([
      binding("a", [consumer("x")], { parent }),
      binding("b", [consumer("y")]),
      binding("c", [consumer("z")], { externalSecret: { kind: "ExternalSecret", namespace: "other", name: "c" }, parent }),
    ]), null);
    expect(childrenOf(map, "ces:shared").map((node) => node.id)).toEqual(["es:team/a", "es:other/c"]);
    expect(childrenOf(map, "store").map((node) => node.id)).toEqual(["ces:shared", "es:team/b"]);
    expect(map.nodes.find((node) => node.id === "ces:shared")).toMatchObject({ row: 0, span: 2 });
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

  it("returns a lone store node when nothing syncs the value", () => {
    const map = buildResourceMap(credential([]), null);
    expect(map.nodes).toHaveLength(1);
    expect(map.edges).toEqual([]);
    expect(map.rows).toBe(1);
  });
});
