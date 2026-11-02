import { describe, expect, it } from "vitest";
import { onRotation, readableTimes, verdictAnswer, verdictLabel, verdictTone } from "./format";
import { parseRoute } from "./route";
import type { Consumer, RotationPlan } from "./types";

const plan = (verdict: RotationPlan["verdict"], reasons: string[] = []): RotationPlan => ({
  verdict,
  reasons,
  maxStaleWindow: "",
  steps: [
    { order: 1, kind: "rotate_remote", target: { kind: "Credential", name: "k" }, command: "", reason: "", automatic: false },
    { order: 2, kind: "restart", target: { kind: "Deployment", name: "a" }, command: "", reason: "", automatic: true },
    { order: 3, kind: "retire", target: { kind: "Credential", name: "k" }, command: "", reason: "", automatic: false },
  ],
});

describe("verdict mapping", () => {
  it("uses sentence case labels and one tone per verdict", () => {
    expect(verdictLabel("SAFE")).toBe("Safe");
    expect(verdictLabel("NEEDS_STEPS")).toBe("Needs steps");
    expect(verdictLabel("BLOCKED")).toBe("Blocked");
    expect(verdictLabel("UNKNOWN")).toBe("Unknown");
    expect(verdictLabel("SOMETHING_NEW")).toBe("Unknown");
    expect(new Set(["SAFE", "NEEDS_STEPS", "BLOCKED", "UNKNOWN"].map(verdictTone)).size).toBe(4);
  });

  it("answers the question in plain words", () => {
    expect(verdictAnswer(plan("NEEDS_STEPS"))).toBe("Yes, if you follow the plan below. 1 of its 3 steps is yours to run.");
    expect(verdictAnswer(plan("BLOCKED", ["Sync is failing."]))).toBe("No, not yet. Sync is failing.");
    expect(verdictAnswer(plan("UNKNOWN"))).toBe("Rotaseer cannot tell yet.");
  });
});

describe("consumer behaviour", () => {
  const consumer = (patch: Partial<Consumer>): Consumer => ({ workload: { kind: "Deployment", namespace: "n", name: "w" }, mode: "env", reloadHint: "none", rolloutComplete: true, ...patch });

  it("tells what happens on rotation", () => {
    expect(onRotation(consumer({ mode: "subPath" })).tone).toBe("act");
    expect(onRotation(consumer({ reloadHint: "reloader" })).tone).toBe("ok");
    expect(onRotation(consumer({ workload: { kind: "Pod", name: "p" }, running: true })).tone).toBe("blocked");
    expect(onRotation(consumer({ workload: { kind: "Pod", name: "p" } })).text).toContain("has finished");
    expect(onRotation(consumer({ workload: { kind: "Job", name: "j" } })).tone).toBe("ok");
    expect(onRotation(consumer({ mode: "volume", reloadHint: "reloader" })).text).toContain("Reloader restarts it");
    expect(onRotation(consumer({ mode: "imagePull" })).tone).toBe("ok");
    expect(onRotation(consumer({ mode: "csi" })).tone).toBe("blocked");
    expect(onRotation(consumer({ workload: { kind: "CronJob", name: "c" } })).text).toContain("next run");
  });
});

describe("helpers", () => {
  it("parses routes", () => {
    expect(parseRoute("#/credentials/w77q3mmzypexfsqj")).toEqual({ page: "credential", id: "w77q3mmzypexfsqj" });
    expect(parseRoute("#/scope")).toEqual({ page: "scope" });
    expect(parseRoute("#/credentials/NOT-AN-ID")).toEqual({ page: "list" });
    expect(parseRoute("")).toEqual({ page: "list" });
  });

  it("removes raw timestamps from sentences", () => {
    expect(readableTimes("Updated at 2026-11-02T10:02:00Z.")).not.toContain("T10:02");
  });
});
