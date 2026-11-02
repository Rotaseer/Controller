import { credentialHref } from "./route";
import type { StoryStep } from "./types";

interface Props {
  steps: StoryStep[];
  index: number;
  onChange: (index: number) => void;
  away?: boolean; // the page shown is not the story credential
}

export function StoryBar({ steps, index, onChange, away = false }: Props) {
  const step = steps[index];
  const atStart = index === 0;
  const atEnd = index === steps.length - 1;
  return (
    <section className="story" aria-label="Demo story">
      <div className="story-inner">
        <p className="story-count" aria-live="polite">Step {index + 1} of {steps.length}</p>
        <div className="story-text" aria-live="polite">
          <p><strong>{step.title}</strong> {step.summary}{away && <> <a className="story-open" href={credentialHref(step.credentialId)}>Open the credential</a></>}</p>
          {step.command && (
            <details className="story-command">
              <summary>Command the operator ran</summary>
              <pre tabIndex={0} aria-label="Command the operator ran"><code>{step.command}</code></pre>
            </details>
          )}
        </div>
        <div className="story-nav">
          <button className="button" aria-disabled={atStart} onClick={() => !atStart && onChange(index - 1)}>Back</button>
          <button className="button primary" aria-disabled={atEnd} onClick={() => !atEnd && onChange(index + 1)}>Next</button>
        </div>
      </div>
    </section>
  );
}
