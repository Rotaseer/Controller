import { useMemo, useState } from "react";
import {
  GRADES, formatDay, formatTime, onRotation, readableTimes, readsAs, refName, rotationState,
  statusLabel, stepLabel, verdictAnswer, verdictLabel, verdictTone,
} from "./format";
import { Id } from "./Id";
import { ResourceMap } from "./ResourceMap";
import { buildResourceMap, consumerAnchor } from "./mapData";
import type { Binding, Credential, Rotation, Settings } from "./types";

interface Props {
  credential: Credential;
  rotation: Rotation | null;
  settings?: Settings;
  demo: boolean;
  now: Date;
}

function CopyButton({ text, label = "Copy" }: { text: string; label?: string }) {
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

function Command({ text }: { text: string }) {
  return (
    <div className="command">
      <pre tabIndex={0} aria-label="Command"><code>{text}</code></pre>
      <CopyButton text={text} />
    </div>
  );
}

export function buildReceipt(credential: Credential, rotation: Rotation) {
  return {
    credential: { id: credential.id, displayName: credential.displayName, key: credential.key },
    rotation: { id: rotation.id, t0: rotation.t0, newVersion: rotation.newVersion, oldVersion: rotation.oldVersion, state: rotation.state },
    externalSecrets: rotation.bindings,
    consumers: rotation.consumers,
    retire: rotation.retire,
    summary: rotation.summary,
    evaluatedAt: rotation.evaluatedAt,
    signed: false,
  };
}

function download(name: string, body: string) {
  const url = URL.createObjectURL(new Blob([body], { type: "application/json" }));
  const link = document.createElement("a");
  link.href = url;
  link.download = name;
  link.click();
  URL.revokeObjectURL(url);
}

function scrollTo(id: string, focus = false) {
  const target = document.getElementById(id);
  if (!target) return;
  target.scrollIntoView?.({ block: "start" });
  if (focus) target.focus({ preventScroll: true });
}

export const OLD_VERSION_PLACEHOLDER = "<old-version-id>";

// Without AWS metadata the old version is unknown, so the placeholder stays for the human to fill in.
export function retireCommandFor(command: string, oldVersion: string): string {
  return oldVersion ? command.replace(OLD_VERSION_PLACEHOLDER, oldVersion) : command;
}

export function CredentialPage({ credential, rotation, settings, demo, now }: Props) {
  const { plan } = credential;
  const tone = verdictTone(plan.verdict);
  const consumers = credential.bindings.flatMap((binding) => binding.consumers.map((consumer) => ({ consumer, binding })));
  const namespaces = new Set(credential.bindings.map((binding) => binding.externalSecret.namespace));
  const parents = [...new Set(credential.bindings.flatMap((binding) => (binding.parent ? [binding.parent.name] : [])))];
  const adopted = rotation?.consumers.filter((proof) => proof.status === "adopted").length ?? 0;
  const retireStep = plan.steps.find((step) => step.kind === "retire");
  const retireCommand = retireStep && rotation ? retireCommandFor(retireStep.command, rotation.oldVersion) : "";
  const map = useMemo(() => buildResourceMap(credential, rotation), [credential, rotation]);
  const anchored = new Set<string>();
  const receipt = rotation ? JSON.stringify(buildReceipt(credential, rotation), null, 2) : "";

  const steps = (
    <>
      <ol className="steps">
      {plan.steps.map((step) => (
        <li key={step.order} className={`step step-${step.kind}`}>
          <span className="step-num" aria-hidden="true">{step.order}</span>
          <div className="step-body">
            <h3>
              <span className="sr-only">Step {step.order}. </span>{stepLabel(step.kind)}
              {step.target.kind !== "Credential" && <span className="step-target"><span className="step-target-kind">{step.target.kind}</span> <code>{refName(step.target)}</code></span>}
              {step.automatic && <span className="step-auto">Automatic if Reloader runs</span>}
            </h3>
            <p>{step.reason}</p>
            {step.automatic && <p className="auto-note">Run the command only if verification shows it did not restart.</p>}
            {step.command ? <Command text={step.command} /> : <p className="sub">No exact command for this step. Use your provider tools.</p>}
          </div>
        </li>
      ))}
      </ol>
      {plan.notes && plan.notes.length > 0 && <ul className="notes">{plan.notes.map((note) => <li key={note}>{note}</li>)}</ul>}
    </>
  );

  return (
    <article className="credential">
      <header className="answer" id="answer">
        <p className="crumb"><a href="#/">Credentials</a></p>
        <h1 tabIndex={-1}>Can I rotate <code>{credential.displayName}</code> now?</h1>
        <p className={`verdict-line tone-${tone}`}>
          <span className="verdict-tag">{verdictLabel(plan.verdict)}</span>
          <span>{verdictAnswer(plan)}</span>
        </p>
        <dl className="facts">
          <div><dt>Stale window</dt><dd>{plan.maxStaleWindow || "Not known"}</dd></div>
          <div><dt>Store</dt><dd><Id text={credential.key.storeRef} />{credential.key.region && <> in <code>{credential.key.region}</code></>}</dd></div>
          <div><dt>Synced by</dt><dd>{credential.bindings.length} {credential.bindings.length === 1 ? "ExternalSecret" : "ExternalSecrets"}{parents.length > 0 && <> from ClusterExternalSecret <code>{parents.join(", ")}</code></>}</dd></div>
          {credential.properties.length > 0 && <div><dt>Properties</dt><dd>{credential.properties.map((property) => <code key={property} className="ns">{property}</code>)}</dd></div>}
        </dl>
        {rotation && (
          <p className="rotation-line">
            A rotation started at {formatTime(rotation.t0, now)} and is {rotationState(rotation.state)}. {adopted} of {rotation.consumers.length} consumers adopted the new value.{" "}
            <button className="link-button" onClick={() => scrollTo(rotation.retire.recommended ? "retire" : "verification")}>
              {rotation.retire.recommended ? "See the retire decision" : "See verification"}
            </button>
          </p>
        )}
      </header>

      <section id="map" aria-labelledby="map-title">
        <h2 id="map-title">Resource map</h2>
        <p className="lede">How the value flows from the store to each workload. Select a workload for details.</p>
        <ResourceMap map={map} now={now} onSelect={(anchor) => scrollTo(anchor, true)} />
      </section>

      <section id="consumers" aria-labelledby="consumers-title">
        <h2 id="consumers-title">Consumers</h2>
        <p className="lede">{consumers.length} {consumers.length === 1 ? "workload reads" : "workloads read"} this value in {namespaces.size} {namespaces.size === 1 ? "namespace" : "namespaces"}.</p>
        {consumers.length === 0 ? <p className="empty">No workload in scope reads this value.</p> : (
          <ul className="consumers">
            {consumers.map(({ consumer, binding }) => {
              const effect = onRotation(consumer);
              const problems = bindingProblems(binding);
              const anchor = consumerAnchor(binding, consumer.workload);
              const first = !anchored.has(anchor);
              anchored.add(anchor);
              return (
                <li key={`${refName(binding.externalSecret)}:${refName(consumer.workload)}:${consumer.container ?? ""}`} id={first ? anchor : undefined} tabIndex={first ? -1 : undefined}>
                  <div className="who">
                    <Id strong text={refName(consumer.workload)} />
                    <span className="sub">{consumer.workload.kind}</span>
                  </div>
                  <div className="how">
                    <p>{readsAs(consumer)}, from Secret <code>{binding.targetSecret}</code>.</p>
                    <p className="sub">Synced by <code>{refName(binding.externalSecret)}</code>, {binding.refreshPolicy === "OnChange" ? "refreshes only when the ExternalSecret changes" : binding.refreshPolicy === "CreatedOnce" ? "never refreshes after creation" : <>refreshes every <code>{binding.refreshInterval || "?"}</code></>}.</p>
                  </div>
                  <div className={`effect effect-${problems.length ? "blocked" : effect.tone}`}>
                    <p>{effect.text}</p>
                    {consumer.verifyUrl && <p className="sub">App check at <Id text={consumer.verifyUrl} /></p>}
                    {problems.map((problem) => <p key={problem} className="problem">{problem}</p>)}
                  </div>
                </li>
              );
            })}
          </ul>
        )}
        {credential.producers.length > 0 && (
          <p className="warning-line">Written by {credential.producers.map((producer) => <code key={refName(producer)}>{refName(producer)}</code>)}. A manual change in the store will be overwritten.</p>
        )}
      </section>

      <section id="plan" aria-labelledby="plan-title">
        <h2 id="plan-title">Rotation plan</h2>
        {rotation ? <details className="plan-fold"><summary>Show the {plan.steps.length} steps</summary>{steps}</details> : <>
          <p className="lede">Run these by hand, in order. Rotaseer prints the commands and never runs them.</p>
          {steps}
        </>}
      </section>

      {rotation ? (
        <>
          <section id="verification" aria-labelledby="verification-title">
            <h2 id="verification-title">Verification</h2>
            <p className="lede">
              {rotation.newVersion
                ? <>Version <code>{rotation.newVersion.slice(0, 8)}</code> became current at {formatTime(rotation.t0, now)}.</>
                : <>ESO reported the new value at {formatTime(rotation.t0, now)}. The provider version is unknown without AWS metadata.</>}{" "}
              Checked at {formatTime(rotation.evaluatedAt, now)}.
            </p>
            <ul className="sync-list">
              {rotation.bindings.map((binding) => (
                <li key={refName(binding.externalSecret)}>
                  <code>{refName(binding.externalSecret)}</code>{" "}
                  <span className={binding.status === "updated" ? "ok" : "pending"}>
                    {binding.status === "updated" && binding.updatedAt ? `updated at ${formatTime(binding.updatedAt, now)}` : statusLabel(binding.status).toLowerCase()}
                  </span>
                </li>
              ))}
            </ul>
            <ul className="proofs">
              {rotation.consumers.map((proof) => (
                <li key={refName(proof.workload)}>
                  <span className={`grade grade-${proof.grade.toLowerCase()}`} aria-label={`Grade ${proof.grade}`}>{proof.grade}</span>
                  <div>
                    <p><Id strong text={refName(proof.workload)} /> <span className="status">{statusLabel(proof.status)}</span></p>
                    <ul className="evidence">{proof.evidence.map((line) => <li key={line}>{readableTimes(line, now)}</li>)}</ul>
                  </div>
                </li>
              ))}
            </ul>
            <dl className="legend">
              {GRADES.map(([grade, meaning]) => <div key={grade}><dt className={`grade grade-${grade.toLowerCase()}`}>{grade}</dt><dd>{meaning}</dd></div>)}
            </dl>
          </section>

          <section id="retire" aria-labelledby="retire-title">
            <h2 id="retire-title">Retire</h2>
            {rotation.retire.recommended ? (
              <>
                <p className="retire-yes"><strong>Retire recommended.</strong> Every consumer adopted with grade B or better, the soak time passed, and the old version shows no access after adoption.</p>
                {retireCommand && <Command text={retireCommand} />}
                {retireCommand.includes(OLD_VERSION_PLACEHOLDER) && <p className="sub">Replace {OLD_VERSION_PLACEHOLDER} with the previous version id from the provider.</p>}
              </>
            ) : (
              <>
                <p className="retire-no">Not yet. Keep the old version until these are cleared:</p>
                <ul className="blockers">{rotation.retire.blockers.map((blocker) => <li key={blocker}>{blocker}</li>)}</ul>
              </>
            )}
            <ul className="notes">
              {rotation.retire.oldVersionLastAccessed && <li>Old version last accessed on {formatDay(rotation.retire.oldVersionLastAccessed)}.</li>}
              {rotation.retire.notes?.map((note) => <li key={note}>{note}</li>)}
            </ul>
          </section>

          <section id="receipt" aria-labelledby="receipt-title">
            <h2 id="receipt-title">Receipt</h2>
            <p className="receipt-summary">{readableTimes(rotation.summary, now)}</p>
            <div className="receipt-actions">
              <button className="button" onClick={() => download(`rotaseer-receipt-${rotation.id}.json`, receipt)}>Download JSON</button>
              <CopyButton text={receipt} label="Copy JSON" />
              <span className="sub">Not signed in this version.</span>
            </div>
            <pre className="receipt" tabIndex={0} aria-label="Receipt JSON"><code>{receipt}</code></pre>
          </section>
        </>
      ) : !demo ? (
        <section id="verification" aria-labelledby="verification-title">
          <h2 id="verification-title">Verification</h2>
          <p className="lede">No rotation seen yet. Tracking starts when ESO reports an Updated event for one of these ExternalSecrets.</p>
          {settings?.verification?.message && <p className="notes">{settings.verification.message}</p>}
        </section>
      ) : null}
    </article>
  );
}

function bindingProblems(binding: Binding): string[] {
  const problems: string[] = [];
  if (binding.syncState && !["healthy", "synced"].includes(binding.syncState.toLowerCase())) problems.push(`Sync is ${binding.syncState.toLowerCase() === "failed" ? "failing" : binding.syncState.toLowerCase()} for ${refName(binding.externalSecret)}.`);
  if (binding.versionPin) problems.push(`Pinned to version ${binding.versionPin}, so it will not pick up a new value.`);
  if (binding.refreshPolicy === "CreatedOnce") problems.push("Refresh policy CreatedOnce never syncs again.");
  return problems;
}
