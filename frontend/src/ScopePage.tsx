import type { Settings } from "./types";

export function ScopePage({ settings }: { settings: Settings }) {
  const notConnected = [
    settings.aws && !settings.aws.connected ? { name: "AWS Secrets Manager", text: settings.aws.message } : null,
    settings.eventsWatch && !settings.eventsWatch.enabled ? { name: "ESO event watcher", text: settings.eventsWatch.message } : null,
    settings.persistence?.mode === "memory" ? { name: "Storage", text: "Data lives in memory and is gone after a restart." } : null,
  ].filter((item): item is { name: string; text: string } => item !== null);

  return (
    <>
      <header className="page-head">
        <h1 tabIndex={-1}>Scope and access</h1>
        <p>What Rotaseer watches, what it is allowed to do, and what it cannot see yet.</p>
      </header>

      <section aria-labelledby="scope-ns">
        <h2 id="scope-ns">Namespaces</h2>
        <p>{settings.namespaces.length ? settings.namespaces.map((ns) => <code key={ns} className="ns">{ns}</code>) : "No namespaces in scope."}</p>
        <p className="sub">ESO API <code>{settings.eso.groupVersion || "not detected"}</code></p>
      </section>

      <section aria-labelledby="scope-types">
        <h2 id="scope-types">Resources it lists</h2>
        <p>{settings.supportedResourceTypes.map((type) => <code key={type} className="ns">{type}</code>)}</p>
      </section>

      <section aria-labelledby="scope-access">
        <h2 id="scope-access">Access</h2>
        <ul className="plain">
          <li>{settings.permissions.mode.toLowerCase() === "read-only" ? "Read-only. It only lists resources." : `Mode: ${settings.permissions.mode}.`}</li>
          <li>{settings.permissions.secretObjectsRequested ? "It requests Secret objects." : "It never requests Secret objects or secret values."}</li>
          <li>{settings.permissions.mutationsEnabled ? "It can change resources." : "It changes nothing in the cluster. Plans print commands for a human to run."}</li>
        </ul>
      </section>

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
