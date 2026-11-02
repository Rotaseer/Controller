import { act } from "react";
import { createRoot } from "react-dom/client";
import { describe, expect, it } from "vitest";
import { CLI_DOCS_URL, CliPage, outputLines, wrapCommand } from "./CliPage";
import rawFixture from "./demo/fixture.json";
import type { Fixture } from "./types";

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
const { cli } = rawFixture as unknown as Fixture;

describe("cli helpers", () => {
  it("splits output and marks comments", () => {
    expect(outputLines("# note\nkey: 1\n")).toEqual([{ kind: "comment", text: "# note" }, { kind: "output", text: "key: 1" }]);
  });

  it("wraps long commands at flags only", () => {
    expect(wrapCommand("rotaseer decrypt -i k f")).toBe("rotaseer decrypt -i k f");
    const wrapped = wrapCommand(cli.encryptCommand);
    expect(wrapped.split("\n").length).toBeGreaterThan(1);
    expect(wrapped.replace(/ \\\n {2}/g, " ")).toBe(cli.encryptCommand);
  });
});

describe("cli page", () => {
  it("shows the real sample, the commands and the docs link", () => {
    const container = document.createElement("div");
    document.body.append(container);
    const root = createRoot(container);
    act(() => root.render(<CliPage sample={cli} />));
    const text = container.textContent!;
    expect(text).toContain("ENC[AES256_GCM");
    expect(text).toContain(cli.recipient);
    expect(text).toContain(cli.decryptCommand);
    expect(text).toContain("kind: SyncedSecret");
    expect(container.querySelector<HTMLAnchorElement>(".doc-link a")!.href).toBe(CLI_DOCS_URL);
    expect(cli.decrypted).toBe(cli.plain);
    act(() => root.unmount());
    container.remove();
  });
});
