import { useMemo } from "react";
import { VERDICTS, formatTime, rotationState, verdictLabel, verdictTone } from "./format";
import { Id } from "./Id";
import { authLabel, buildOverview, readyBucket, sortSecrets, sortSources, sourceTitle } from "./inventory";
import { rotationTone } from "./CredentialList";
import { credentialHref, secretHref, secretsHref, sourceHref, sourceId } from "./route";
import type { CredentialSummary, SecretSummary, Settings, SourceSummary } from "./types";
import { PageHead, ProviderBadge, ReadyTag, plural } from "./ui";

interface Props {
  sources: SourceSummary[];
  secrets: SecretSummary[];
  credentials: CredentialSummary[];
  settings?: Settings;
  now: Date;
}

const bucketWords = { ready: "in sync", failing: "failing", unknown: "not reported yet" };

export function OverviewPage({ sources, secrets, credentials, settings, now }: Props) {
  const overview = useMemo(() => buildOverview(sources, secrets, credentials), [sources, secrets, credentials]);
  const byNamespace = useMemo(() => {
    const groups = new Map<string, SecretSummary[]>();
    for (const secret of sortSecrets(secrets).sort((a, b) => a.namespace.localeCompare(b.namespace) || a.name.localeCompare(b.name))) {
      groups.set(secret.namespace, [...(groups.get(secret.namespace) ?? []), secret]);
    }
    return [...groups];
  }, [secrets]);
  const { sync } = overview;
  const share = (count: number) => (sync.total ? `${(count / sync.total) * 100}%` : "0");
  const imported = credentials.filter((item) => item.origin === "eso");

  return (
    <>
      <PageHead title="Overview">
        {plural(sources.length, "source")} feed {plural(sync.total, "synced secret")} in {plural(overview.namespaces.length, "namespace")}.
        Rotaseer shows names, versions and times. It never shows values.
      </PageHead>

      <div className="ov-layout">
        <div className="ov-main">
        <section className="panel" aria-labelledby="ov-sources">
          <div className="panel-head">
            <h2 id="ov-sources">Sources</h2>
            <a href="#/sources">All sources</a>
          </div>
          <p className="panel-sub">
            {sources.length === 0 ? "No SecretSource or ClusterSecretSource in scope." : `${sources.filter((item) => item.ready === "True").length} of ${sources.length} ready, across ${overview.providers.length} ${overview.providers.length === 1 ? "provider" : "providers"}.`}
          </p>
          {sources.length > 0 && (
            <div className="table-wrap">
              <table className="grid-table sources-table">
                <thead>
                  <tr><th scope="col">Provider</th><th scope="col">Source</th><th scope="col">Location and auth</th><th scope="col">Status</th><th scope="col" className="num">Secrets</th></tr>
                </thead>
                <tbody>
                  {sortSources(sources).map((source) => (
                    <tr key={`${source.kind}/${sourceTitle(source)}`}>
                      <td data-label="Provider"><ProviderBadge provider={source.provider} /></td>
                      <td data-label="Source"><a className="key-link" href={sourceHref(source)}><Id text={sourceTitle(source)} /></a><span className="sub">{source.kind}</span></td>
                      <td data-label="Location"><Id text={source.location || "Not set"} /><span className="sub">{authLabel(source.authMethod)}{source.mount && <>, mount <code>{source.mount}</code></>}</span></td>
                      <td data-label="Status"><ReadyTag ready={source.ready} reason={source.reason} /></td>
                      <td data-label="Secrets" className="num"><a href={secretsHref({ source: sourceId(source) })} aria-label={`${plural(source.syncedSecretCount, "synced secret")} use ${source.name}`}>{source.syncedSecretCount}</a></td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </section>

        <section className="panel" aria-labelledby="ov-secrets">
          <div className="panel-head">
            <h2 id="ov-secrets">Synced secrets</h2>
            <a href="#/secrets">All {sync.total}</a>
          </div>
          <div className="sync-bar" role="img" aria-label={`${sync.ready} in sync, ${sync.failing} failing, ${sync.unknown} not reported yet`}>
            <span className="seg seg-ok" style={{ width: share(sync.ready) }} />
            <span className="seg seg-failed" style={{ width: share(sync.failing) }} />
            <span className="seg seg-idle" style={{ width: share(sync.unknown) }} />
          </div>
          <ul className="sync-legend">
            {(["ready", "failing", "unknown"] as const).map((bucket) => (
              <li key={bucket} className={`legend-${bucket}`}><a href={secretsHref({ ready: bucket })}><strong>{sync[bucket]}</strong> {bucketWords[bucket]}</a></li>
            ))}
          </ul>
          <table className="ns-table">
            <caption className="sr-only">Synced secrets by namespace</caption>
            <thead className="sr-only"><tr><th scope="col">Namespace</th><th scope="col">Synced secrets</th></tr></thead>
            <tbody>
              {byNamespace.map(([namespace, items]) => (
                <tr key={namespace}>
                  <th scope="row"><a href={secretsHref({ namespace })}><code>{namespace}</code></a></th>
                  <td>
                    <ul className="ns-secrets">
                      {items.map((secret) => (
                        <li key={secret.name}>
                          <a className={`dot-link dot-${readyBucket(secret.ready)}`} href={secretHref(secret.namespace, secret.name)}>
                            <span className="dot" aria-hidden="true" />
                            <code>{secret.name}</code>
                            <span className="sr-only">, {bucketWords[readyBucket(secret.ready)]}</span>
                          </a>
                          {secret.lastChangeTime && <span className="ns-time">changed {formatTime(secret.lastChangeTime, now)}</span>}
                        </li>
                      ))}
                    </ul>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </section>
        </div>
        <div className="ov-side">
        <aside className="panel attention" aria-labelledby="ov-attention">
          <div className="panel-head">
            <h2 id="ov-attention">Needs attention</h2>
            <span className="count-pill">{overview.attention.length}</span>
          </div>
          {overview.attention.length === 0 ? <p className="panel-sub">Nothing. Every source is ready and every SyncedSecret is in sync.</p> : (
            <ol className="attention-list">
              {overview.attention.map((item) => (
                <li key={item.href + item.title} className={`attention-${item.tone}`}>
                  <a href={item.href}>{item.title}</a>
                  <span className="sub">{item.detail}</span>
                </li>
              ))}
            </ol>
          )}
        </aside>

        <section className="panel" aria-labelledby="ov-rotations">
          <div className="panel-head">
            <h2 id="ov-rotations">Rotations</h2>
            <a href="#/credentials">All credentials</a>
          </div>
          {overview.rotations.length === 0 ? <p className="panel-sub">No rotation in progress.</p> : (
            <ul className="rotation-list">
              {overview.rotations.map((item) => (
                <li key={item.id}>
                  <a className="key-link" href={credentialHref(item.id)}><Id text={item.displayName} /></a>
                  <span className={`rotation-chip rotation-${rotationTone(item.rotationState!)}`}>{rotationState(item.rotationState!).replace(/^./, (c) => c.toUpperCase())}</span>
                  <span className="sub">{plural(item.consumerCount, "consumer")} in {item.namespaces.join(", ")}</span>
                </li>
              ))}
            </ul>
          )}

          <h3 className="panel-h3">Can each credential rotate now?</h3>
          <ul className="verdict-counts">
            {VERDICTS.map((verdict) => (
              <li key={verdict} className={`tone-${verdictTone(verdict)}`}>
                <span className="verdict-tag">{verdictLabel(verdict)}</span>
                <strong>{overview.verdicts[verdict] ?? 0}</strong>
              </li>
            ))}
          </ul>
          {imported.length > 0 && (
            <p className="import-line">
              {plural(imported.length, "credential")} still {imported.length === 1 ? "syncs" : "sync"} through External Secrets Operator:{" "}
              {imported.map((item, index) => <span key={item.id}>{index > 0 && ", "}<a href={credentialHref(item.id)}><code>{item.displayName}</code></a></span>)}.
              {" "}Migrate with <code>rotaseer convert</code>.
            </p>
          )}
          {settings?.observedAt && <p className="observed">Observed at {formatTime(settings.observedAt, now)}.</p>}
        </section>
        </div>
      </div>
    </>
  );
}
