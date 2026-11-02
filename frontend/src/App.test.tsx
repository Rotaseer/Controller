import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, describe, expect, it, vi } from "vitest";
import App from "./App";
import { fetchAll, fetchCredential, fetchSecretDetail } from "./api";
import rawFixture from "./demo/fixture.json";
import type { Fixture } from "./types";

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
const fixture = rawFixture as unknown as Fixture;
const id = "jywg7ybosv6rcfhh";
const credential = fixture.details[id];
const rotation = fixture.story[4].rotation;

function reply(status: number, body?: unknown): Response {
  return new Response(body === undefined ? "" : JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

const list = (items: unknown[]) => reply(200, { items, count: items.length, total: items.length, observedAt: "2026-11-02T10:00:00Z" });

function mockAPI(rotationStatus: () => number = () => 200) {
  return vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
    const url = String(input);
    const detail = url.match(/\/credentials\/([a-z2-7]{16})/);
    if (url.endsWith("/rotation")) return rotationStatus() === 200 ? reply(200, { rotation }) : reply(rotationStatus());
    if (url.endsWith("/plan")) return reply(200, { plan: fixture.details[detail![1]].plan });
    if (detail) return reply(200, { credential: fixture.details[detail[1]] });
    if (url.startsWith("/api/v1/credentials")) return list(fixture.credentials);
    if (url.startsWith("/api/v1/sources")) return list(fixture.sources);
    if (url.startsWith("/api/v1/secrets")) return list(fixture.secrets);
    if (url.endsWith("/settings")) return reply(200, fixture.settings);
    return reply(404);
  });
}

describe("live app", () => {
  let container: HTMLDivElement | undefined;
  let root: Root | undefined;
  afterEach(() => {
    if (root) act(() => root!.unmount());
    container?.remove();
    container = root = undefined;
    vi.useRealTimers();
    window.location.hash = "";
  });

  async function open(hash: string) {
    window.scrollTo = () => {};
    window.location.hash = hash;
    container = document.createElement("div");
    document.body.append(container);
    root = createRoot(container);
    await act(async () => root!.render(<App />));
    await act(async () => {});
    return container;
  }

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
    const page = await open(`#/credentials/${id}`);
    expect(page.querySelector("#receipt")).not.toBeNull();

    status = 500;
    await act(async () => vi.advanceTimersByTime(30_000));
    await act(async () => {});
    expect(page.querySelector("#receipt")).not.toBeNull();
    expect(page.textContent).not.toContain("No rotation seen yet");
  });

  it("opens on the overview and marks the current nav item", async () => {
    mockAPI();
    const page = await open("");
    expect(page.querySelector("h1")!.textContent).toBe("Overview");
    expect(page.querySelector("nav [aria-current=page]")!.textContent).toBe("Overview");
    expect(page.querySelectorAll(".sources-table tbody tr")).toHaveLength(4);
    expect(page.querySelector(".story")).toBeNull();
  });

  it("routes to filtered secrets, a source and a SyncedSecret", async () => {
    mockAPI();
    const page = await open("#/secrets?namespace=checkout");
    expect(page.querySelector("nav [aria-current=page]")!.textContent).toBe("Secrets");
    expect([...page.querySelectorAll(".secrets-table tbody tr")].map((row) => row.querySelector("a")!.textContent)).toEqual(["checkout/orders-db"]);

    await act(async () => { window.location.hash = "#/sources/SecretSource/ledger/ledger-keyvault"; window.dispatchEvent(new HashChangeEvent("hashchange")); });
    await act(async () => {});
    expect(page.querySelector("nav [aria-current=page]")!.textContent).toBe("Sources");
    expect(page.querySelector(".callout-failed")!.textContent).toContain("kubectl describe secretsource ledger-keyvault -n ledger");

    await act(async () => { window.location.hash = "#/secrets/checkout/orders-db"; window.dispatchEvent(new HashChangeEvent("hashchange")); });
    await act(async () => {});
    await act(async () => {});
    expect(page.querySelector("h1")!.textContent).toBe("checkout/orders-db");
    expect(page.querySelector("[aria-labelledby=secret-consumers]")!.textContent).toContain("checkout/checkout-api");
    expect(page.querySelector<HTMLAnchorElement>("[aria-labelledby=secret-credentials] a")!.getAttribute("href")).toBe(`#/credentials/${id}`);
  });

  it("shows the CLI page without any API call", async () => {
    const fetch = mockAPI();
    const page = await open("#/cli");
    expect(page.querySelector("h1")!.textContent).toBe("CLI");
    expect(fetch.mock.calls.map(([url]) => String(url))).toEqual(["/api/v1/settings"]);
  });

  it("never renders a demo value outside the CLI sample", async () => {
    mockAPI();
    for (const hash of ["#/", "#/sources", "#/secrets", "#/credentials", `#/credentials/${id}`, "#/secrets/billing/orders-db", "#/scope"]) {
      const page = await open(hash);
      expect(page.textContent).not.toContain("demo-password-not-real");
      act(() => root!.unmount());
      page.remove();
      root = container = undefined;
    }
  });
});

describe("api", () => {
  it("reads every page of a list", async () => {
    const items = Array.from({ length: 450 }, (_, index) => ({ index }));
    const spy = vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const offset = Number(new URL(String(input), "http://x").searchParams.get("offset"));
      return reply(200, { items: items.slice(offset, offset + 200), total: items.length });
    });
    expect(await fetchAll("/api/v1/secrets")).toHaveLength(450);
    expect(spy).toHaveBeenCalledTimes(3);
    expect(String(spy.mock.calls[1][0])).toBe("/api/v1/secrets?limit=200&offset=200");
  });

  it("joins a SyncedSecret with the credential details it needs", async () => {
    const spy = mockAPI();
    const detail = await fetchSecretDetail("billing", "orders-db");
    expect(detail.found.map(({ binding }) => binding.consumers[0].workload.name)).toEqual(["invoice-worker"]);
    expect(spy.mock.calls.filter(([url]) => String(url).includes("/credentials/"))).toHaveLength(1);
    await expect(fetchSecretDetail("billing", "missing")).rejects.toThrow("not in the current snapshot");
  });
});

it("uses the story credential id", () => {
  expect(credential.displayName).toBe("prod/orders-db");
});
