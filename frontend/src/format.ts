import type { Consumer, ObjectRef, RotationPlan, Verdict } from "./types";

export const VERDICTS: Verdict[] = ["BLOCKED", "UNKNOWN", "NEEDS_STEPS", "SAFE"];

const verdictLabels: Record<Verdict, string> = {
  SAFE: "Safe",
  NEEDS_STEPS: "Needs steps",
  BLOCKED: "Blocked",
  UNKNOWN: "Unknown",
};

export function verdictLabel(verdict: string): string {
  return verdictLabels[verdict as Verdict] ?? "Unknown";
}

export function verdictTone(verdict: string): string {
  switch (verdict) {
    case "SAFE": return "safe";
    case "NEEDS_STEPS": return "steps";
    case "BLOCKED": return "blocked";
    default: return "unknown";
  }
}

// The direct answer to "can I rotate this now?".
export function verdictAnswer(plan: RotationPlan): string {
  const manual = plan.steps.filter((step) => !step.automatic && step.kind !== "retire").length;
  const first = plan.reasons[0] ?? "";
  switch (plan.verdict) {
    case "SAFE": return "Yes. No consumer needs a sync or a restart.";
    case "NEEDS_STEPS": return `Yes, if you follow the plan below. ${manual} of its ${plan.steps.length} steps ${manual === 1 ? "is" : "are"} yours to run.`;
    case "BLOCKED": return `No, not yet. ${first}`.trim();
    default: return `Rotaseer cannot tell yet. ${first}`.trim();
  }
}

export function refName(ref: ObjectRef): string {
  return ref.namespace ? `${ref.namespace}/${ref.name}` : ref.name;
}

export function readsAs(consumer: Consumer): string {
  const container = consumer.container ? ` in container ${consumer.container}` : "";
  switch (consumer.mode) {
    case "env": return `Environment variable${container}`;
    case "envFrom": return `All keys as environment variables${container}`;
    case "subPath": return `File mounted with subPath${container}`;
    case "volume": return `Mounted volume${container}`;
    case "imagePull": return `Image pull Secret${container}`;
    case "csi": return `CSI volume${container}`;
    default: return `Unknown mode${container}`;
  }
}

// What happens to a consumer when the value changes, in one sentence.
export function onRotation(consumer: Consumer, rollout?: string): { text: string; tone: "ok" | "act" | "blocked" } {
  const kind = consumer.workload.kind;
  const fileOrEnv = consumer.mode === "env" || consumer.mode === "envFrom" || consumer.mode === "subPath";
  const needsRestart = fileOrEnv || (consumer.mode === "volume" && consumer.reloadHint !== "hot");
  if (kind === "CronJob") return { text: "The next run picks up the new value after sync.", tone: "ok" };
  if ((kind === "Pod" || kind === "Job") && !consumer.running) return { text: "It has finished and holds no running copy of the value.", tone: "ok" };
  if (consumer.mode === "imagePull") return { text: "Used only to pull images. Running pods do not hold it.", tone: "ok" };
  if (consumer.mode === "csi") return { text: "Read by a CSI driver. Rotaseer cannot tell when it reads the value again.", tone: "blocked" };
  if ((kind === "Pod" || kind === "Job") && needsRestart) {
    return { text: "No controller to restart. Wait for it to finish, or delete it by hand.", tone: "blocked" };
  }
  if (rollout === "Auto" && needsRestart && ["Deployment", "StatefulSet", "DaemonSet"].includes(kind)) {
    return { text: "Rotaseer restarts it after the sync, because rollout is Auto. Verification confirms it.", tone: "ok" };
  }
  if (consumer.reloadHint === "reloader" && needsRestart) return { text: "If Reloader runs in this cluster, it restarts it after the Secret changes. Verification confirms it.", tone: "ok" };
  if (consumer.mode === "subPath") return { text: "The file never updates. It keeps the old value until you restart it.", tone: "act" };
  if (consumer.mode === "volume" && consumer.reloadHint === "hot") {
    return { text: "The file updates within the kubelet sync period and the app reloads it.", tone: "ok" };
  }
  if (consumer.mode === "volume") return { text: "The file updates, but the app may not reload it. Restart to be sure.", tone: "act" };
  return { text: "It keeps the old value until you restart it.", tone: "act" };
}

const stepKinds: Record<string, string> = {
  fix: "Fix first",
  rotate_remote: "Write the new value",
  force_sync: "Force sync",
  restart: "Restart",
  wait_propagation: "Wait for the file to update",
  verify: "Verify",
  retire: "Retire the old version",
};

export function stepLabel(kind: string): string {
  return stepKinds[kind] ?? kind;
}

const statuses: Record<string, string> = {
  adopted: "Adopted",
  pending_sync: "Waiting for sync",
  pending_restart: "Waiting for restart",
  pending_propagation: "Waiting for the file to update",
  propagated_reload_unproven: "File updated, reload unproven",
  failed_check: "App check failed",
  unknown: "No data",
  updated: "Updated",
};

export function statusLabel(status: string): string {
  return statuses[status] ?? status.replaceAll("_", " ");
}

const states: Record<string, string> = {
  PENDING_SYNC: "waiting for the sync",
  SYNCED: "synced",
  CONSUMERS_PENDING: "waiting for consumers",
  VERIFIED: "verified for every consumer",
  RETIRE_READY: "ready to retire the old version",
  STALLED: "stalled",
};

export function rotationState(state: string): string {
  return states[state] ?? state.toLowerCase().replaceAll("_", " ");
}

export const GRADES: Array<[string, string]> = [
  ["A", "The app check passed after the new value arrived."],
  ["B", "Every ready pod started after the update and the rollout is complete."],
  ["C", "The mounted file updated, but the app reload is unproven."],
  ["D", "No proof yet, or only a weak sync signal."],
];

function sameDay(a: Date, b: Date): boolean {
  return a.toDateString() === b.toDateString();
}

export function formatTime(iso: string | undefined, reference = new Date()): string {
  if (!iso) return "not observed";
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return "unknown";
  const clock = date.toLocaleTimeString("en-GB", { hour: "2-digit", minute: "2-digit" });
  if (sameDay(date, reference)) return clock;
  return `${date.toLocaleDateString("en-GB", { day: "numeric", month: "short" })}, ${clock}`;
}

export function formatDay(iso: string): string {
  return new Date(iso).toLocaleDateString("en-GB", { day: "numeric", month: "short", year: "numeric", timeZone: "UTC" });
}

// Replaces raw timestamps inside sentences with readable local times.
export function readableTimes(text: string, reference = new Date()): string {
  return text.replace(/\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?Z/g, (match) => formatTime(match, reference));
}
