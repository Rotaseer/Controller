import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, describe, expect, it } from "vitest";
import { CredentialPage, retireCommandFor } from "./CredentialPage";
import { rotationTone } from "./CredentialList";
import { withStoryState } from "./demo";
import rawFixture from "./demo/fixture.json";
import type { Fixture, Rotation } from "./types";

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
const fixture = rawFixture as unknown as Fixture;
const credential = fixture.details["w77q3mmzypexfsqj"];
const now = new Date("2026-11-02T10:05:00Z");

describe("credential page", () => {
  let container: HTMLDivElement;
  let root: Root;
  afterEach(() => {
    act(() => root.unmount());
    container.remove();
  });

  function render(rotation: Rotation | null, demo = true) {
    container = document.createElement("div");
    document.body.append(container);
    root = createRoot(container);
    act(() => root.render(<CredentialPage credential={credential} rotation={rotation} settings={fixture.settings} demo={demo} now={now} />));
  }

  it("puts the resource map before the consumers and jumps to a consumer from a workload node", () => {
    render(fixture.story[2].rotation);
    const sections = [...container.querySelectorAll("section")].map((section) => section.id);
    expect(sections.slice(0, 2)).toEqual(["map", "consumers"]);
    const buttons = [...container.querySelectorAll<HTMLButtonElement>(".map-graph button.node")];
    expect(buttons).toHaveLength(2);
    expect(buttons[0].getAttribute("aria-label")).toBe("Deployment billing/invoice-worker. Grade D. Waiting for restart. Show this consumer.");
    act(() => buttons[0].click());
    expect(document.activeElement?.id).toBe("consumer-billing-orders-db-deployment-billing-invoice-worker");
    expect(container.querySelectorAll("#map .sr-only li")).toHaveLength(7);
    expect(container.querySelectorAll(".map-tree button.node")).toHaveLength(2);
  });

  it("handles a live rotation without provider versions", () => {
    const rotation = { ...fixture.story[4].rotation!, newVersion: "", oldVersion: "" };
    render(rotation, false);
    expect(container.textContent).toContain("The provider version is unknown without AWS metadata.");
    expect(container.textContent).not.toContain("Version  became");
    const command = container.querySelector("#retire pre")!.textContent!;
    expect(command).toContain("<old-version-id>");
    expect(container.textContent).toContain("Replace <old-version-id> with the previous version id");
  });

  it("explains a live page with no rotation seen yet", () => {
    render(null, false);
    expect(container.querySelector("#verification")!.textContent).toContain("No rotation seen yet.");
    expect(container.querySelector("#retire")).toBeNull();
  });

  it("labels the parent force-sync step and the Reloader fallback", () => {
    render(null);
    const steps = [...container.querySelectorAll(".step h3")].map((item) => item.textContent);
    expect(steps[1]).toContain("ClusterExternalSecret orders-db");
    expect(steps[3]).toContain("Automatic if Reloader runs");
  });
});

describe("rotation helpers", () => {
  it("fills the old version only when it is known", () => {
    expect(retireCommandFor("x --remove-from-version-id <old-version-id>", "abc")).toBe("x --remove-from-version-id abc");
    expect(retireCommandFor("x --remove-from-version-id <old-version-id>", "")).toBe("x --remove-from-version-id <old-version-id>");
  });

  it("shows the story rotation state in the demo list", () => {
    const items = withStoryState(fixture.credentials, "w77q3mmzypexfsqj", "CONSUMERS_PENDING");
    expect(items.find((item) => item.id === "w77q3mmzypexfsqj")?.rotationState).toBe("CONSUMERS_PENDING");
    expect(items.filter((item) => item.rotationState).length).toBe(1);
    expect(withStoryState(fixture.credentials, "w77q3mmzypexfsqj", undefined).every((item) => !item.rotationState)).toBe(true);
  });

  it("colors rotation states", () => {
    expect(rotationTone("RETIRE_READY")).toBe("ok");
    expect(rotationTone("CONSUMERS_PENDING")).toBe("pending");
    expect(rotationTone("STALLED")).toBe("failed");
  });
});
