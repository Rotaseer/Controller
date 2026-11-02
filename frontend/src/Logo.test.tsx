import { act, type ReactNode } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, describe, expect, it } from "vitest";
import { LogoMark } from "./Logo";

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

describe("logo mark", () => {
  let container: HTMLDivElement;
  afterEach(() => container.remove());

  function render(node: ReactNode) {
    container = document.createElement("div");
    document.body.append(container);
    act(() => createRoot(container).render(node));
    return container.querySelector("svg")!;
  }

  it("is hidden from screen readers by default", () => {
    const svg = render(<LogoMark size={20} />);
    expect(svg.getAttribute("aria-hidden")).toBe("true");
    expect(svg.getAttribute("width")).toBe("20");
    expect(svg.querySelector("title")).toBeNull();
  });

  it("becomes an image with a name when given a title", () => {
    const svg = render(<LogoMark title="Rotaseer" />);
    expect(svg.getAttribute("aria-hidden")).toBeNull();
    expect(svg.getAttribute("role")).toBe("img");
    expect(svg.querySelector("title")!.textContent).toBe("Rotaseer");
  });
});
