import type { StoryStep } from "./types";

interface Props {
  steps: StoryStep[];
  index: number;
  onChange: (index: number) => void;
}

export function StoryBar({ steps, index, onChange }: Props) {
  const step = steps[index];
  const atStart = index === 0;
  const atEnd = index === steps.length - 1;
  return (
    <section className="story" aria-label="Demo story">
      <div className="story-inner">
        <p className="story-count" aria-live="polite">Step {index + 1} of {steps.length}</p>
        <p className="story-text" aria-live="polite"><strong>{step.title}</strong> {step.summary}</p>
        <div className="story-nav">
          <button className="button" aria-disabled={atStart} onClick={() => !atStart && onChange(index - 1)}>Back</button>
          <button className="button primary" aria-disabled={atEnd} onClick={() => !atEnd && onChange(index + 1)}>Next</button>
        </div>
      </div>
    </section>
  );
}
