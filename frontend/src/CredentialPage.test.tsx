import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, describe, expect, it } from "vitest";
import { CredentialPage, heldVersion, retireCommandFor } from "./CredentialPage";
import { rotationTone } from "./CredentialList";
import { withStoryState } from "./demo";
import rawFixture from "./demo/fixture.json";
import type { Credential, Fixture, Rotation } from "./types";

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
const fixture = rawFixture as unknown as Fixture;
const STORY = "jywg7ybosv6rcfhh";
const ESO = "o2kjqtlz7cfgpnf4";
const credential = fixture.details[STORY];
const now = new Date("2026-11-02T10:05:00Z");

describe("credential page", () => {
  let container: HTMLDivElement;
  let root: Root;
  afterEach(() => {
    act(() => root.unmount());
    container.remove();
  });

  function render(rotation: Rotation | null, demo = true, item: Credential = credential) {
    container = document.createElement("div");
    document.body.append(container);
    root = createRoot(container);
    act(() => root.render(<CredentialPage credential={item} rotation={rotation} settings={fixture.settings} demo={demo} now={now} />));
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
    expect(container.querySelectorAll("#map .sr-only li")).toHaveLength(6);
    expect(container.querySelectorAll(".map-tree button.node")).toHaveLength(2);
  });

  it("names the source, the SyncedSecrets and the version each one holds", () => {
    render(fixture.story[2].rotation);
    const facts = container.querySelector(".facts")!.textContent!;
    expect(facts).toContain("ClusterSecretSource/aws-prod");
    expect(facts).toContain("2 SyncedSecrets");
    expect(container.querySelector<HTMLAnchorElement>(".facts a")!.getAttribute("href")).toBe("#/sources/ClusterSecretSource/aws-prod");
    const consumers = container.querySelector("#consumers")!.textContent!;
    expect(consumers).toContain("Holds version 7f3c9a2e");
    expect(consumers).toContain("Rotaseer restarts it after the sync, because rollout is Auto.");
    expect(container.querySelector("#verification")!.textContent).toContain("replacing 2c81e5f0");
    expect(container.querySelector(".callout-migrate")).toBeNull();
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

  it("fills the retire command with the exact old version", () => {
    render(fixture.story[4].rotation, true);
    expect(container.querySelector("#retire pre")!.textContent).toContain("--remove-from-version-id 2c81e5f0-9a3b-4d27-8c64-1e0f7b9d2a55");
    expect(container.querySelector(".retire-yes")!.textContent).toContain("Version 2c81e5f0 can go.");
  });

  it("explains a live page with no rotation seen yet", () => {
    render(null, false);
    expect(container.querySelector("#verification")!.textContent).toContain("Tracking starts when a SyncedSecret syncs a new provider version.");
    expect(container.querySelector("#retire")).toBeNull();
  });

  it("offers rotaseer convert for a credential imported from ESO", () => {
    render(null, false, fixture.details[ESO]);
    expect(container.querySelector(".crumb")!.textContent).toContain("Imported from ESO");
    const panel = container.querySelector(".callout-migrate")!;
    expect(panel.querySelector("h2")!.textContent).toBe("Migrate with rotaseer convert");
    const commands = [...panel.querySelectorAll("pre")].map((item) => item.textContent);
    expect(commands).toEqual([
      "kubectl get externalsecret partner-webhook -n legacy -o yaml | rotaseer convert eso -",
      "kubectl get clustersecretstore aws-legacy -o yaml | rotaseer convert eso -",
    ]);
    expect(container.querySelector("#plan")!.textContent).not.toContain("Imported from External Secrets Operator");
    expect(container.querySelector("#verification")!.textContent).toContain("ESO reports an Updated event");
  });
});

describe("rotation helpers", () => {
  it("fills the old version only when it is known", () => {
    expect(retireCommandFor("x --remove-from-version-id <old-version-id>", "abc")).toBe("x --remove-from-version-id abc");
    expect(retireCommandFor("x --remove-from-version-id <old-version-id>", "")).toBe("x --remove-from-version-id <old-version-id>");
  });

  it("takes the held version from the rotation when there is one", () => {
    const [billing] = credential.bindings;
    expect(heldVersion(billing, null).version).toBe(billing.syncedVersion);
    expect(heldVersion(billing, fixture.story[1].rotation)).toEqual({ version: billing.syncedVersion, at: billing.syncedAt });
    expect(heldVersion(billing, fixture.story[2].rotation)).toEqual({ version: "7f3c9a2e-1b4d-4c8a-9e21-5d6f0a8b3c71", at: "2026-11-02T10:01:10Z" });
  });

  it("shows the story rotation state in the demo list", () => {
    const items = withStoryState(fixture.credentials, STORY, "CONSUMERS_PENDING");
    expect(items.find((item) => item.id === STORY)?.rotationState).toBe("CONSUMERS_PENDING");
    expect(items.filter((item) => item.rotationState).length).toBe(1);
    expect(withStoryState(fixture.credentials, STORY, undefined).every((item) => !item.rotationState)).toBe(true);
  });

  it("colors rotation states", () => {
    expect(rotationTone("RETIRE_READY")).toBe("ok");
    expect(rotationTone("CONSUMERS_PENDING")).toBe("pending");
    expect(rotationTone("STALLED")).toBe("failed");
  });
});
