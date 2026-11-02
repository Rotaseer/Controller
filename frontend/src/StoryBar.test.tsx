import { act, useState } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, describe, expect, it } from "vitest";
import rawFixture from "./demo/fixture.json";
import { StoryBar } from "./StoryBar";
import type { Fixture } from "./types";

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;
const { story } = rawFixture as unknown as Fixture;

function Harness() {
  const [index, setIndex] = useState(0);
  return <StoryBar steps={story} index={index} onChange={setIndex} />;
}

describe("story bar", () => {
  let container: HTMLDivElement;
  afterEach(() => container.remove());

  it("moves with Back and Next and stops at both ends", () => {
    container = document.createElement("div");
    document.body.append(container);
    const root = createRoot(container);
    act(() => root.render(<Harness />));
    const button = (name: string) => [...container.querySelectorAll("button")].find((item) => item.textContent === name)!;
    const count = () => container.querySelector(".story-count")!.textContent;

    expect(count()).toBe("Step 1 of 5");
    expect(button("Back").getAttribute("aria-disabled")).toBe("true");
    act(() => button("Back").click());
    expect(count()).toBe("Step 1 of 5");

    for (let i = 0; i < 6; i += 1) act(() => button("Next").click());
    expect(count()).toBe("Step 5 of 5");
    expect(button("Next").getAttribute("aria-disabled")).toBe("true");
    expect(container.textContent).toContain(story[4].title);

    act(() => button("Back").click());
    expect(count()).toBe("Step 4 of 5");
    expect(container.querySelector(".story-command pre")!.textContent).toBe(story[3].command);
    expect(container.querySelector(".story-open")).toBeNull();
    act(() => root.unmount());
  });
});

describe("story bar away from the credential", () => {
  it("links back to the story credential", () => {
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    act(() => root.render(<StoryBar steps={story} index={0} onChange={() => {}} away />));
    expect(host.querySelector<HTMLAnchorElement>(".story-open")!.getAttribute("href")).toBe(`#/credentials/${story[0].credentialId}`);
    expect(host.querySelector(".story-command")).toBeNull();
    act(() => root.unmount());
    host.remove();
  });
});
