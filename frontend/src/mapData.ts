import { refName, statusLabel } from "./format";
import { shortVersion, spaced } from "./inventory";
import type { Binding, Consumer, Credential, ObjectRef, Rotation } from "./types";

// How the value flows from the remote key to each workload, as a tree.
// Pure data: the component decides how to draw it.

export type Tone = "idle" | "ok" | "pending" | "failed";
export type NodeKind = "store" | "cluster" | "external" | "secret" | "workload";

export interface MapNode {
  id: string;
  parent?: string;
  kind: NodeKind;
  label: string; // resource kind in sentence case
  name: string;
  meta?: string;
  chip: string;
  tone: Tone;
  at?: string; // time that belongs with the chip
  grade?: string;
  anchor?: string; // consumer row to scroll to
  column: number;
  row: number;
  span: number;
}

export interface MapEdge {
  id: string;
  from: string;
  to: string;
  tone: Tone;
  label: string;
}

export interface ResourceMap {
  nodes: MapNode[];
  edges: MapEdge[];
  columns: number;
  rows: number;
}

function slug(text: string): string {
  return text.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "");
}

export function consumerAnchor(binding: Binding, workload: ObjectRef): string {
  return `consumer-${slug(refName(binding.externalSecret))}-${slug(`${workload.kind}-${refName(workload)}`)}`;
}

const modeChips: Record<string, string> = {
  env: "Env variable",
  envFrom: "All keys as env",
  subPath: "subPath file",
  volume: "Mounted volume",
  imagePull: "Image pull",
  csi: "CSI volume",
};

function modeChip(consumers: Consumer[]): string {
  const modes = [...new Set(consumers.map((consumer) => modeChips[consumer.mode] ?? "Unknown mode"))];
  return modes.join(", ");
}

function bindingState(binding: Binding, rotation: Rotation | null): { chip: string; tone: Tone; at?: string } {
  const sync = binding.syncState?.toLowerCase() ?? "";
  if (sync === "failed") return { chip: binding.syncReason && binding.syncReason !== "Synced" ? `Sync failing, ${spaced(binding.syncReason).toLowerCase()}` : "Sync failing", tone: "failed" };
  if (binding.versionPin) return { chip: "Pinned version", tone: "failed" };
  if (binding.refreshPolicy === "CreatedOnce") return { chip: "Never refreshes", tone: "failed" };
  if (rotation) {
    const proof = rotation.bindings.find((item) => refName(item.externalSecret) === refName(binding.externalSecret));
    if (!proof) return { chip: "No data", tone: "idle" };
    if (proof.status === "updated") return { chip: "Updated", tone: "ok", at: proof.updatedAt };
    if (proof.status === "weak_sync") return { chip: "Weak sync signal", tone: "pending" };
    return { chip: statusLabel(proof.status), tone: "pending" };
  }
  if (!sync || sync === "healthy" || sync === "synced") return { chip: binding.rollout ? `Synced, rollout ${binding.rollout}` : "Synced", tone: "idle" };
  if (sync === "unknown") return { chip: "Not reported yet", tone: "idle" };
  return { chip: `Sync ${sync}`, tone: "idle" };
}

// The version id the Secret holds, never the value.
function secretState(binding: Binding, rotation: Rotation | null): { chip: string; tone: Tone } {
  const proof = rotation?.bindings.find((item) => refName(item.externalSecret) === refName(binding.externalSecret));
  const version = rotation ? proof?.version : binding.syncedVersion;
  if (!version) return { chip: "Value not shown", tone: "idle" };
  const chip = `Holds version ${shortVersion(version)}`;
  if (!rotation || !rotation.newVersion) return { chip, tone: "idle" };
  return { chip, tone: version === rotation.newVersion ? "ok" : "pending" };
}

// The verifier grades no proof for a workload that holds no copy of the value.
function skippedChip(credential: Credential, workload: ObjectRef): string | undefined {
  const entries = credential.bindings.flatMap((binding) => binding.consumers)
    .filter((item) => item.workload.kind === workload.kind && refName(item.workload) === refName(workload));
  if ((workload.kind === "Job" || workload.kind === "Pod") && !entries[0]?.running) return "Not running";
  if (entries.length > 0 && entries.every((item) => item.mode === "imagePull")) return "Image pull only";
  return undefined;
}

function workloadState(credential: Credential, workload: ObjectRef, consumers: Consumer[], rotation: Rotation | null): { chip: string; tone: Tone } {
  if (!rotation) return { chip: modeChip(consumers), tone: "idle" };
  const proof = rotation.consumers.find((item) => item.workload.kind === workload.kind && refName(item.workload) === refName(workload));
  if (proof) return { chip: statusLabel(proof.status), tone: proofTone(proof.status) };
  const skipped = skippedChip(credential, workload);
  return skipped ? { chip: skipped, tone: "idle" } : { chip: "No data", tone: "pending" };
}

function proofTone(status: string): Tone {
  if (status === "adopted") return "ok";
  if (status === "failed_check") return "failed";
  return "pending";
}

function storeState(rotation: Rotation | null): { chip: string; tone: Tone; at?: string } {
  if (!rotation) return { chip: "No rotation seen", tone: "idle" };
  if (rotation.retire.recommended) return { chip: "Old version can retire", tone: "ok" };
  if (rotation.newVersion) return { chip: `New version ${shortVersion(rotation.newVersion)}`, tone: "ok", at: rotation.t0 };
  return { chip: "Changed", tone: "ok", at: rotation.t0 };
}

// Groups bindings that share a ClusterExternalSecret next to each other, in first seen order.
function groupByParent(bindings: Binding[]): Array<{ parent?: ObjectRef; bindings: Binding[] }> {
  const groups: Array<{ parent?: ObjectRef; bindings: Binding[] }> = [];
  for (const binding of bindings) {
    const key = binding.parent ? refName(binding.parent) : "";
    const group = groups.find((item) => (item.parent ? refName(item.parent) : "") === key);
    if (group) group.bindings.push(binding);
    else groups.push({ parent: binding.parent, bindings: [binding] });
  }
  return groups;
}

export function buildResourceMap(credential: Credential, rotation: Rotation | null): ResourceMap {
  const hasParent = credential.bindings.some((binding) => binding.parent);
  const col = { store: 0, cluster: 1, external: hasParent ? 2 : 1, secret: hasParent ? 3 : 2, workload: hasParent ? 4 : 3 };
  const nodes: MapNode[] = [];
  const edges: MapEdge[] = [];
  const storeId = "store";
  const store = storeState(rotation);
  const storeNode: MapNode = {
    id: storeId, kind: "store", label: "Remote key", name: credential.key.key, meta: credential.key.storeRef,
    ...store, column: col.store, row: 0, span: 1,
  };
  nodes.push(storeNode);

  const link = (from: MapNode, to: MapNode, state: MapNode, relation: string) => {
    edges.push({ id: `${from.id}>${to.id}`, from: from.id, to: to.id, tone: state.tone, label: `${relation}. ${state.chip}.` });
  };

  let row = 0;
  for (const group of groupByParent(credential.bindings)) {
    const groupStart = row;
    const children: Array<{ node: MapNode; ref: string }> = [];
    let parentNode: MapNode | undefined;
    if (group.parent) {
      parentNode = {
        id: `ces:${refName(group.parent)}`, parent: storeId, kind: "cluster", label: "ClusterExternalSecret",
        name: group.parent.name, meta: "Cluster scoped", chip: "", tone: "idle", column: col.cluster, row, span: 1,
      };
      nodes.push(parentNode);
    }

    for (const binding of group.bindings) {
      const es = binding.externalSecret;
      const esName = refName(es);
      const state = bindingState(binding, rotation);
      const esNode: MapNode = {
        id: `es:${esName}`, parent: parentNode?.id ?? storeId, kind: "external", label: es.kind || "ExternalSecret",
        name: es.name, meta: es.namespace ? `in ${es.namespace}` : undefined, ...state, column: col.external, row, span: 1,
      };
      const secretName = es.namespace ? `${es.namespace}/${binding.targetSecret}` : binding.targetSecret;
      const secretNode: MapNode = {
        id: `secret:${esName}`, parent: esNode.id, kind: "secret", label: "Secret", name: binding.targetSecret,
        meta: es.namespace ? `in ${es.namespace}` : undefined, ...secretState(binding, rotation), column: col.secret, row, span: 1,
      };
      nodes.push(esNode, secretNode);
      children.push({ node: esNode, ref: esName });

      // One node per workload, even when several containers read the Secret.
      const workloads = new Map<string, Consumer[]>();
      for (const consumer of binding.consumers) {
        const key = `${consumer.workload.kind}/${refName(consumer.workload)}`;
        workloads.set(key, [...(workloads.get(key) ?? []), consumer]);
      }
      const start = row;
      for (const consumers of workloads.values()) {
        const workload = consumers[0].workload;
        const proof = rotation?.consumers.find((item) => item.workload.kind === workload.kind && refName(item.workload) === refName(workload));
        const workloadNode: MapNode = {
          id: `wl:${esName}:${workload.kind}/${refName(workload)}`, parent: secretNode.id, kind: "workload", label: workload.kind,
          name: workload.name, meta: workload.namespace ? `in ${workload.namespace}` : undefined,
          ...workloadState(credential, workload, consumers, rotation),
          grade: proof?.grade, anchor: consumerAnchor(binding, workload), column: col.workload, row, span: 1,
        };
        nodes.push(workloadNode);
        link(secretNode, workloadNode, workloadNode, `${workload.kind} ${refName(workload)} reads Secret ${secretName} as ${modeChip(consumers).toLowerCase()}`);
        row += 1;
      }
      if (row === start) row += 1;
      esNode.row = secretNode.row = start;
      esNode.span = secretNode.span = row - start;
      link(esNode, secretNode, esNode, `${esNode.label} ${esName} writes Secret ${secretName}`);
    }

    if (parentNode) {
      parentNode.span = row - groupStart;
      const tones = children.map((child) => child.node.tone);
      const updated = tones.filter((tone) => tone === "ok").length;
      if (tones.includes("failed")) Object.assign(parentNode, { chip: "A child is failing", tone: "failed" });
      else if (!rotation) parentNode.chip = `Owns ${children.length}`;
      else if (updated === children.length) Object.assign(parentNode, { chip: `${updated} of ${children.length} updated`, tone: "ok" });
      else Object.assign(parentNode, { chip: `${updated} of ${children.length} updated`, tone: "pending" });
      link(storeNode, parentNode, parentNode, `ClusterExternalSecret ${parentNode.name} reads remote key ${storeNode.name}`);
      for (const child of children) link(parentNode, child.node, child.node, `ClusterExternalSecret ${parentNode.name} creates ExternalSecret ${child.ref}`);
    } else {
      for (const child of children) link(storeNode, child.node, child.node, `${child.node.label} ${child.ref} reads remote key ${storeNode.name}`);
    }
  }

  const rows = Math.max(row, 1);
  storeNode.span = rows;
  // Edges in the order a reader follows them: left to right, top to bottom.
  const order = new Map(nodes.map((node) => [node.id, node.column * 1000 + node.row]));
  edges.sort((a, b) => (order.get(a.to) ?? 0) - (order.get(b.to) ?? 0));
  return { nodes, edges, columns: col.workload + 1, rows };
}

export function childrenOf(map: ResourceMap, id: string): MapNode[] {
  return map.nodes.filter((node) => node.parent === id);
}
