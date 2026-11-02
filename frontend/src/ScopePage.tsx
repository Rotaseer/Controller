import type { Settings } from "./types";

type Watch = NonNullable<Settings["eventsWatch"]>;

export function watchState(watch: Watch): string {
  switch (watch.state) {
    case "watching": return "watching";
    case "polling": return "polling, the watch is down";
    case "unavailable": return "unavailable";
    case "off": return "off";
    default: return watch.enabled ? "on" : "off";
  }
}

function apiLine(name: string, state?: { state: string; groupVersion?: string }): string {
  if (!state || !state.groupVersion) return `${name}: not found in the cluster`;
  return `${name}: ${state.groupVersion}${state.state && state.state !== "supported" ? `, ${state.state}` : ""}`;
}

const CONTROLLER_RBAC: Array<[string, string]> = [
  ["Secrets", "get, create, update and patch, through a Role in each listed namespace. No list or watch, and nothing in other namespaces."],
  ["Auth Secrets", "get in its own namespace, for the auth Secrets that cluster scoped sources name."],
  ["Rotaseer resources", "Read SecretSources, ClusterSecretSources and SyncedSecrets, and write their status."],
  ["Events", "create and patch, for Synced, TargetNotOwned and RolloutDisabled."],
  ["Workloads", "list and patch on Deployments, StatefulSets and DaemonSets, only while the chart value controller.rollout.auto is true. It is true by default."],
  ["ServiceAccount tokens", "create short lived tokens for workload identity auth, while controller.serviceAccountTokens is true."],
];

export function ScopePage({ settings }: { settings: Settings }) {
  const notConnected = [
    settings.aws && !settings.aws.connected ? { name: "AWS metadata for ESO imports", text: settings.aws.message } : null,
    settings.persistence?.mode === "memory" ? { name: "Storage", text: "Data lives in memory and is gone after a restart." } : null,
  ].filter((item): item is { name: string; text: string } => item !== null);
  const readOnly = settings.permissions.mode.toLowerCase() === "read-only";

  return (
    <>
      <header className="page-head">
        <h1 tabIndex={-1}>Scope and access</h1>
        <p>Rotaseer runs as two parts from one image. The controller reads values and writes Secrets. The server behind this page reads only metadata.</p>
      </header>

      <div className="posture">
        <section className="panel" aria-labelledby="scope-server">
          <h2 id="scope-server">What this server can see</h2>
          <ul className="checks">
            <li className="check-yes">Names, namespaces, conditions and provider version ids of sources and SyncedSecrets.</li>
            <li className="check-yes">Workloads, pods and events, to find consumers and grade them.</li>
            <li className="check-yes">ESO objects, as a read-only import view.</li>
            <li className="check-no">{settings.permissions.secretObjectsRequested ? "It requests Secret objects." : "No Secret objects and no values. Its ServiceAccount has no access to Secrets."}</li>
            <li className="check-no">No auth material from sources, and no fake provider data.</li>
            <li className="check-no">{settings.permissions.mutationsEnabled ? "It can change resources." : "It changes nothing. Plans print commands for a human to run."}</li>
          </ul>
          <p className="sub">Mode: {readOnly ? "read-only" : settings.permissions.mode}.</p>
        </section>

        <section className="panel" aria-labelledby="scope-controller">
          <h2 id="scope-controller">Controller posture</h2>
          <p className="panel-sub">The only part that reads values, from the providers, and writes them into Kubernetes Secrets. It has its own ServiceAccount and Deployment.</p>
          <dl className="rbac">
            {CONTROLLER_RBAC.map(([resource, verbs]) => <div key={resource}><dt>{resource}</dt><dd>{verbs}</dd></div>)}
          </dl>
          <p className="sub">It never puts values, or hashes of values, in status, annotations, events or logs. A Secret it manages carries an owner reference to its SyncedSecret and the annotation rotaseer.io/synced-versions with version ids only.</p>
        </section>
      </div>

      <section aria-labelledby="scope-ns">
        <h2 id="scope-ns">Namespaces</h2>
        <p>{settings.namespaces.length ? settings.namespaces.map((ns) => <code key={ns} className="ns">{ns}</code>) : "No namespaces in scope."}</p>
        <ul className="plain sub-list">
          <li>{apiLine("Rotaseer API", settings.rotaseer)}</li>
          <li>{apiLine("ESO API, import only", settings.eso)}</li>
        </ul>
      </section>

      <section aria-labelledby="scope-types">
        <h2 id="scope-types">Resources it lists</h2>
        <p>{settings.supportedResourceTypes.map((type) => <code key={type} className="ns">{type}</code>)}</p>
      </section>

      {(settings.syncEventsWatch || settings.eventsWatch || settings.verification) && (
        <section aria-labelledby="scope-verify">
          <h2 id="scope-verify">Live verification</h2>
          <dl className="missing">
            {settings.syncEventsWatch && <div><dt>Rotaseer events: {watchState(settings.syncEventsWatch)}</dt><dd>{settings.syncEventsWatch.message}</dd></div>}
            {settings.eventsWatch && <div><dt>ESO events: {watchState(settings.eventsWatch)}</dt><dd>{settings.eventsWatch.message}</dd></div>}
            {settings.verification && <div><dt>Verification: {settings.verification.enabled ? "on" : "off"}{settings.verification.soak ? `, soak time ${settings.verification.soak}` : ""}</dt><dd>{settings.verification.message}</dd></div>}
          </dl>
        </section>
      )}

      {notConnected.length > 0 && (
        <section aria-labelledby="scope-missing">
          <h2 id="scope-missing">Not connected</h2>
          <dl className="missing">
            {notConnected.map((item) => <div key={item.name}><dt>{item.name}</dt><dd>{item.text}</dd></div>)}
          </dl>
        </section>
      )}
    </>
  );
}
