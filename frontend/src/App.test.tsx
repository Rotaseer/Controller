import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, describe, expect, it, vi } from "vitest";
import App from "./App";
import { fetchCredential } from "./api";
import rawFixture from "./demo/fixture.json";
import type { Fixture } from "./types";

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
const fixture = rawFixture as unknown as Fixture;
const id = "w77q3mmzypexfsqj";
const credential = fixture.details[id];
const rotation = fixture.story[4].rotation;

function reply(status: number, body?: unknown): Response {
  return new Response(body === undefined ? "" : JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function mockAPI(rotationStatus: () => number) {
  return vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
    const url = String(input);
    if (url.endsWith("/rotation")) return rotationStatus() === 200 ? reply(200, { rotation }) : reply(rotationStatus());
    if (url.endsWith("/plan")) return reply(200, { plan: credential.plan });
    if (url.includes("/credentials/")) return reply(200, { credential });
    if (url.endsWith("/settings")) return reply(200, fixture.settings);
    return reply(404);
  });
}

describe("rotation loading", () => {
  let container: HTMLDivElement | undefined;
  let root: Root | undefined;
  afterEach(() => {
    if (root) act(() => root!.unmount());
    container?.remove();
    container = root = undefined;
    vi.useRealTimers();
    window.location.hash = "";
  });

  it("treats only a 404 on the rotation route as no rotation", async () => {
    let status = 404;
    mockAPI(() => status);
    expect((await fetchCredential(id)).rotation).toBeNull();
    status = 500;
    await expect(fetchCredential(id)).rejects.toThrow("The API returned 500.");
  });

  it("keeps the last rotation when a reload fails", async () => {
    vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });
    let status = 200;
    mockAPI(() => status);
    window.location.hash = `#/credentials/${id}`;
    container = document.createElement("div");
    document.body.append(container);
    root = createRoot(container);
    await act(async () => root!.render(<App />));
    await act(async () => {});
    expect(container.querySelector("#receipt")).not.toBeNull();

    status = 500;
    await act(async () => vi.advanceTimersByTime(30_000));
    await act(async () => {});
    expect(container.querySelector("#receipt")).not.toBeNull();
    expect(container.textContent).not.toContain("No rotation seen yet");
  });
});
