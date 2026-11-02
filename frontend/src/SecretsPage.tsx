import { useMemo } from "react";
import { formatTime, onRotation, readsAs, refName, verdictLabel, verdictTone } from "./format";
import { Id } from "./Id";
import { consumersOf, filterSecrets, findSource, readyBucket, secretFacets, shortVersion, sortSecrets, sourceRefOf, sourceTitle } from "./inventory";
import { credentialHref, secretHref, secretsHref, sourceHref, type SecretFilters } from "./route";
import type { Binding, Credential, CredentialSummary, SecretSummary, SourceSummary } from "./types";
import { PageHead, ProviderBadge, ReadyTag, plural } from "./ui";

interface ListProps {
  secrets: SecretSummary[];
  filters: SecretFilters;
  now: Date;
}

function setFilters(filters: SecretFilters) {
  window.location.replace(secretsHref(filters));
}

export function SecretsPage({ secrets, filters, now }: ListProps) {
  const facets = useMemo(() => secretFacets(secrets), [secrets]);
  const shown = useMemo(() => sortSecrets(filterSecrets(secrets, filters)), [secrets, filters]);
  const change = (patch: Partial<SecretFilters>) => setFilters({ ...filters, ...patch });
  const active = Boolean(filters.source || filters.namespace || filters.ready || filters.rollout || filters.query);

  return (
    <>
      <PageHead title="Secrets">
        Every SyncedSecret in the watched namespaces, with the source it reads, the Kubernetes Secret it writes and the provider versions it holds.
      </PageHead>

      <div className="filter-bar" role="search">
        <label className="search">
          <span className="field-label">Search</span>
          <input type="search" value={filters.query} onChange={(event) => change({ query: event.target.value })} placeholder="Name, namespace or remote key" />
        </label>
        <label className="select">
          <span className="field-label">Source</span>
          <select value={filters.source} onChange={(event) => change({ source: event.target.value })}>
            <option value="">All sources</option>
            {facets.sources.map((source) => <option key={source.id} value={source.id}>{source.label}</option>)}
          </select>
        </label>
        <label className="select">
          <span className="field-label">Namespace</span>
          <select value={filters.namespace} onChange={(event) => change({ namespace: event.target.value })}>
            <option value="">All namespaces</option>
            {facets.namespaces.map((namespace) => <option key={namespace} value={namespace}>{namespace}</option>)}
          </select>
        </label>
        <label className="select">
          <span className="field-label">Status</span>
          <select value={filters.ready} onChange={(event) => change({ ready: event.target.value })}>
            <option value="">Any status</option>
            <option value="ready">In sync</option>
            <option value="failing">Failing</option>
            <option value="unknown">Not reported yet</option>
          </select>
        </label>
        <label className="select">
          <span className="field-label">Rollout</span>
          <select value={filters.rollout} onChange={(event) => change({ rollout: event.target.value })}>
            <option value="">Auto or Manual</option>
            <option value="Auto">Auto</option>
            <option value="Manual">Manual</option>
          </select>
        </label>
        {active && <button className="button small clear" onClick={() => setFilters({ query: "", source: "", namespace: "", ready: "", rollout: "" })}>Clear filters</button>}
      </div>

      {shown.length === 0 ? (
        <p className="empty">{secrets.length === 0 ? "No SyncedSecrets found in the watched namespaces." : "No SyncedSecrets match. Clear the filters or try another search."}</p>
      ) : (
        <div className="table-wrap">
          <table className="grid-table secrets-table">
            <thead>
              <tr><th scope="col">SyncedSecret</th><th scope="col">Source</th><th scope="col">Remote keys</th><th scope="col">Rollout</th><th scope="col">Version and change</th><th scope="col">Status</th></tr>
            </thead>
            <tbody>
              {shown.map((secret) => {
                const source = sourceRefOf(secret);
                const version = secret.syncedVersions[0];
                return (
                  <tr key={`${secret.namespace}/${secret.name}`}>
                    <td data-label="SyncedSecret"><a className="key-link" href={secretHref(secret.namespace, secret.name)}><Id text={`${secret.namespace}/${secret.name}`} /></a><span className="sub">writes Secret <code>{secret.target}</code></span></td>
                    <td data-label="Source"><span className="source-cell"><ProviderBadge provider={secret.sourceProvider} /><a href={sourceHref(source)}><Id text={sourceTitle(source)} /></a></span></td>
                    <td data-label="Remote keys">{secret.remoteKeys.map((key) => <code key={key} className="ns">{key}</code>)}{secret.dataFromCount > 0 && <span className="sub">whole object</span>}</td>
                    <td data-label="Rollout">{secret.rollout}</td>
                    <td data-label="Version">
                      {version ? <><code title={version.version}>{shortVersion(version.version)}</code>{secret.syncedVersions.length > 1 && <span className="quiet"> and {secret.syncedVersions.length - 1} more</span>}</> : <span className="quiet">None yet</span>}
                      {secret.lastChangeTime && <span className="sub">changed {formatTime(secret.lastChangeTime, now)}</span>}
                    </td>
                    <td data-label="Status"><ReadyTag ready={secret.ready} reason={secret.reason} /></td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
      <p className="result-count">{shown.length} of {plural(secrets.length, "SyncedSecret")}</p>
    </>
  );
}

interface DetailProps {
  secret: SecretSummary;
  sources: SourceSummary[];
  credentials: CredentialSummary[];
  found: Array<{ credential: Credential; binding: Binding }>;
  now: Date;
}

export function rolloutText(rollout: string): string {
  return rollout === "Auto"
    ? "Auto. After a new version lands, the controller restarts Deployments, StatefulSets and DaemonSets in this namespace that read the Secret."
    : "Manual. The controller updates the Secret and restarts nothing. Workloads that read it at start need a restart.";
}

export function SecretDetail({ secret, sources, credentials, found, now }: DetailProps) {
  const sourceRef = sourceRefOf(secret);
  const source = findSource(sources, sourceRef);
  const consumers = consumersOf(found);
  const linked = [...new Map(found.map(({ credential }) => [credential.id, credential])).values()];
  const summary = (id: string) => credentials.find((item) => item.id === id);
  const bucket = readyBucket(secret.ready);

  return (
    <article>
      <PageHead crumb={<a href="#/secrets">Secrets</a>} title={<code>{secret.namespace}/{secret.name}</code>}>
        Writes Secret <code>{secret.target}</code> in <code>{secret.namespace}</code> from {plural(secret.remoteKeys.length, "remote key")}, every <code>{secret.refreshInterval || "1h"}</code>.
      </PageHead>

      <dl className="facts">
        <div><dt>Status</dt><dd><ReadyTag ready={secret.ready} reason={secret.reason} /></dd></div>
        <div><dt>Source</dt><dd className="source-cell"><ProviderBadge provider={secret.sourceProvider} /><a href={sourceHref(sourceRef)}><Id text={sourceTitle(sourceRef)} /></a>{source && source.ready !== "True" && <span className="problem">Source not ready</span>}{!source && <span className="problem">Source not found</span>}</dd></div>
        <div><dt>Target Secret</dt><dd><code>{secret.target}</code></dd></div>
        <div><dt>Last sync</dt><dd>{secret.lastSyncTime ? formatTime(secret.lastSyncTime, now) : "Not yet"}</dd></div>
        <div><dt>Last change</dt><dd>{secret.lastChangeTime ? formatTime(secret.lastChangeTime, now) : "Not yet"}</dd></div>
        <div><dt>Refresh</dt><dd>Every <code>{secret.refreshInterval || "1h"}</code></dd></div>
      </dl>

      {bucket !== "ready" && (
        <div className={`callout callout-${bucket === "failing" ? "failed" : "idle"}`}>
          <p><strong>{bucket === "failing" ? "The last sync failed." : "The controller has not reported on it yet."}</strong> {bucket === "failing" ? "The Secret keeps the last value it had. A new version will not reach it." : "Check that the controller runs and watches this namespace."}</p>
          <pre className="inline-command"><code>kubectl describe syncedsecret {secret.name} -n {secret.namespace}</code></pre>
        </div>
      )}

      <section aria-labelledby="secret-keys">
        <h2 id="secret-keys">Keys and versions</h2>
        <p className="lede">Remote key names and the provider version ids the Secret holds. Rotaseer never shows values.</p>
        <div className="table-wrap">
          <table className="grid-table compact-table">
            <thead><tr><th scope="col">Remote key</th><th scope="col">Synced version</th><th scope="col">Synced at</th></tr></thead>
            <tbody>
              {secret.remoteKeys.map((key) => {
                const version = secret.syncedVersions.find((item) => item.key === key);
                return (
                  <tr key={key}>
                    <td data-label="Remote key"><code>{key}</code></td>
                    <td data-label="Version">{version ? <code className="version">{version.version}</code> : <span className="quiet">Not synced</span>}</td>
                    <td data-label="Synced at">{version?.syncedAt ? formatTime(version.syncedAt, now) : <span className="quiet">Not seen</span>}</td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
        <p className="notes">{plural(secret.keyCount, "data entry", "data entries")}{secret.dataFromCount > 0 && `, ${plural(secret.dataFromCount, "whole object")} split into keys`}.</p>
      </section>

      <section aria-labelledby="secret-rollout">
        <h2 id="secret-rollout">Rollout</h2>
        <p className="lede">{rolloutText(secret.rollout)}</p>
      </section>

      <section aria-labelledby="secret-consumers">
        <h2 id="secret-consumers">Consumers</h2>
        <p className="lede">{consumers.length === 0 ? "No workload in scope reads this Secret." : `${plural(consumers.length, "workload reads", "workloads read")} Secret ${secret.target}.`}</p>
        {consumers.length > 0 && (
          <ul className="consumers">
            {consumers.map(({ consumer, binding }) => {
              const effect = onRotation(consumer, binding.rollout);
              return (
                <li key={`${refName(consumer.workload)}:${consumer.container ?? ""}:${consumer.mode}`}>
                  <div className="who"><Id strong text={refName(consumer.workload)} /><span className="sub">{consumer.workload.kind}</span></div>
                  <div className="how"><p>{readsAs(consumer)}.</p>{consumer.oldestReadyPodStart && <p className="sub">Oldest ready pod started {formatTime(consumer.oldestReadyPodStart, now)}.</p>}</div>
                  <div className={`effect effect-${effect.tone}`}><p>{effect.text}</p></div>
                </li>
              );
            })}
          </ul>
        )}
      </section>

      <section aria-labelledby="secret-credentials">
        <h2 id="secret-credentials">Credential</h2>
        {linked.length === 0 ? <p className="lede">No credential page for it yet. It appears once the server groups its remote keys.</p> : (
          <>
            <p className="lede">The rotation plan, the resource map and verification live on the credential page.</p>
            <ul className="link-list">
              {linked.map((credential) => {
                const item = summary(credential.id);
                const verdict = item?.verdict ?? credential.plan?.verdict ?? "UNKNOWN";
                return (
                  <li key={credential.id}>
                    <a className="key-link" href={credentialHref(credential.id)}><Id text={credential.displayName} /></a>
                    <span className={`verdict-tag tone-${verdictTone(verdict)}`}>{verdictLabel(verdict)}</span>
                    {item?.reason && <span className="sub">{item.reason}</span>}
                  </li>
                );
              })}
            </ul>
          </>
        )}
      </section>
    </article>
  );
}
