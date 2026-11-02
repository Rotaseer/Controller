import { useState, type ReactNode } from "react";
import { providerMark, providerName, readyState } from "./inventory";

export function CopyButton({ text, label = "Copy" }: { text: string; label?: string }) {
  const [state, setState] = useState("");
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(text);
      setState("Copied");
    } catch {
      setState("Copy failed");
    }
    window.setTimeout(() => setState(""), 2000);
  };
  return <button className="button small" onClick={copy}><span aria-live="polite">{state || label}</span></button>;
}

export function Command({ text, label = "Command" }: { text: string; label?: string }) {
  return (
    <div className="command">
      <pre tabIndex={0} aria-label={label}><code>{text}</code></pre>
      <CopyButton text={text} />
    </div>
  );
}

// A provider drawn as a short text mark, never a vendor logo.
export function ProviderBadge({ provider, full = false }: { provider: string; full?: boolean }) {
  return (
    <span className="provider">
      <span className={`provider-mark provider-${provider || "none"}`} title={providerName(provider)}>{providerMark(provider)}</span>
      {full ? <span className="provider-name">{providerName(provider)}</span> : <span className="sr-only">{providerName(provider)}</span>}
    </span>
  );
}

export function ReadyTag({ ready, reason }: { ready: string; reason?: string }) {
  const state = readyState(ready, reason);
  return <span className={`ready ready-${state.tone}`}>{state.label}</span>;
}

export interface TermLine {
  kind: "command" | "output" | "comment";
  text: string;
}

// A plain monospace block that reads like a terminal session.
export function Terminal({ lines, label, copy }: { lines: TermLine[]; label: string; copy?: string }) {
  return (
    <figure className="term">
      <figcaption className="term-head">
        <span>{label}</span>
        {copy && <CopyButton text={copy} label={copy.includes("\n") ? "Copy commands" : "Copy"} />}
      </figcaption>
      <pre tabIndex={0} aria-label={label}>
        {lines.map((line, index) => (
          <span key={index} className={`term-${line.kind}`}>{line.kind === "command" && <span className="term-prompt" aria-hidden="true">$ </span>}{line.text}{"\n"}</span>
        ))}
      </pre>
    </figure>
  );
}

export function PageHead({ title, children, crumb }: { title: ReactNode; children?: ReactNode; crumb?: ReactNode }) {
  return (
    <header className="page-head">
      {crumb && <p className="crumb">{crumb}</p>}
      <h1 tabIndex={-1}>{title}</h1>
      {children && <p>{children}</p>}
    </header>
  );
}

export function plural(count: number, one: string, many = `${one}s`): string {
  return `${count} ${count === 1 ? one : many}`;
}
