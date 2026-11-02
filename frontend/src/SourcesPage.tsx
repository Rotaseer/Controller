import { formatTime, verdictLabel, verdictTone } from "./format";
import { Id } from "./Id";
import { authLabel, locationLabel, providerName, readyBucket, scopeLabel, secretsOfSource, sortSources, sourceTitle } from "./inventory";
import { credentialHref, secretHref, secretsHref, sourceHref, sourceId } from "./route";
import type { CredentialSummary, ObjectRef, SecretSummary, SourceSummary } from "./types";
import { Command, PageHead, ProviderBadge, ReadyTag, plural } from "./ui";

export function SourcesPage({ sources }: { sources: SourceSummary[] }) {
  const sorted = sortSources(sources);
  const ready = sources.filter((source) => source.ready === "True").length;
  return (
    <>
      <PageHead title="Sources">
        Each SecretSource or ClusterSecretSource tells the controller where to read secrets and how to log in. {ready} of {sources.length} are ready.
      </PageHead>
      {sorted.length === 0 ? <p className="empty">No sources found in the watched namespaces. Create a SecretSource or ClusterSecretSource to start syncing.</p> : (
        <div className="table-wrap">
          <table className="grid-table sources-table">
            <thead>
              <tr><th scope="col">Provider</th><th scope="col">Source</th><th scope="col">Scope</th><th scope="col">Location</th><th scope="col">Auth</th><th scope="col">Status</th><th scope="col" className="num">Secrets</th></tr>
            </thead>
            <tbody>
              {sorted.map((source) => (
                <tr key={sourceId(source)}>
                  <td data-label="Provider"><ProviderBadge provider={source.provider} /></td>
                  <td data-label="Source"><a className="key-link" href={sourceHref(source)}><Id text={sourceTitle(source)} /></a><span className="sub">{source.kind}</span></td>
                  <td data-label="Scope">{source.namespace ? <>Namespace <code>{source.namespace}</code></> : "Cluster"}</td>
                  <td data-label="Location"><Id text={source.location || "Not set"} />{source.mount && <span className="sub">mount <code>{source.mount}</code></span>}</td>
                  <td data-label="Auth">{authLabel(source.authMethod)}</td>
                  <td data-label="Status"><ReadyTag ready={source.ready} reason={source.reason} /></td>
                  <td data-label="Secrets" className="num"><a href={secretsHref({ source: sourceId(source) })}>{source.syncedSecretCount}</a></td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      <p className="result-count">{plural(sources.length, "source")}</p>
    </>
  );
}

interface DetailProps {
  source: SourceSummary;
  secrets: SecretSummary[];
  credentials: CredentialSummary[];
  now: Date;
}

// The command that shows why a source is not ready.
export function describeCommand(source: ObjectRef): string {
  return source.kind === "ClusterSecretSource"
    ? `kubectl describe clustersecretsource ${source.name}`
    : `kubectl describe secretsource ${source.name} -n ${source.namespace}`;
}

export function credentialsOfSource(credentials: CredentialSummary[], source: ObjectRef): CredentialSummary[] {
  const id = sourceId(source);
  return credentials.filter((credential) => credential.key.storeRef === id);
}

export function SourceDetail({ source, secrets, credentials, now }: DetailProps) {
  const using = secretsOfSource(secrets, source);
  const linked = credentialsOfSource(credentials, source);
  const failing = using.filter((secret) => readyBucket(secret.ready) === "failing").length;
  return (
    <article>
      <PageHead crumb={<a href="#/sources">Sources</a>} title={<code>{sourceTitle(source)}</code>}>
        {source.kind} for {providerName(source.provider)}. {source.namespace ? `Only SyncedSecrets in ${source.namespace} can use it.` : "SyncedSecrets in any watched namespace can use it."}
      </PageHead>

      <dl className="facts">
        <div><dt>Provider</dt><dd><ProviderBadge provider={source.provider} full /></dd></div>
        <div><dt>{locationLabel(source.provider)}</dt><dd><Id text={source.location || "Not set"} /></dd></div>
        {source.mount && <div><dt>KV v2 mount</dt><dd><code>{source.mount}</code></dd></div>}
        <div><dt>Auth</dt><dd>{authLabel(source.authMethod)}</dd></div>
        <div><dt>Scope</dt><dd>{scopeLabel(source.kind)}{source.namespace && <> <code>{source.namespace}</code></>}</dd></div>
        <div><dt>Status</dt><dd><ReadyTag ready={source.ready} reason={source.reason} /></dd></div>
      </dl>

      {source.ready !== "True" && (
        <div className="callout callout-failed">
          <p><strong>{source.ready === "False" ? "The controller cannot read from this source." : "The controller has not checked this source yet."}</strong> {using.length > 0 && `${plural(using.length, "SyncedSecret")} keep their last value until it is ready.`}</p>
          <p className="sub">The server does not read the auth Secret or condition messages. Describe the source to see the message from the controller.</p>
          <Command text={describeCommand(source)} />
        </div>
      )}

      <section aria-labelledby="source-secrets">
        <h2 id="source-secrets">Synced secrets using it</h2>
        <p className="lede">{using.length === 0 ? "No SyncedSecret uses this source yet." : `${plural(using.length, "SyncedSecret")}${failing ? `, ${failing} failing` : ""}.`}</p>
        {using.length > 0 && (
          <div className="table-wrap">
            <table className="grid-table compact-table">
              <thead><tr><th scope="col">SyncedSecret</th><th scope="col">Remote keys</th><th scope="col">Rollout</th><th scope="col">Last change</th><th scope="col">Status</th></tr></thead>
              <tbody>
                {using.map((secret) => (
                  <tr key={`${secret.namespace}/${secret.name}`}>
                    <td data-label="SyncedSecret"><a className="key-link" href={secretHref(secret.namespace, secret.name)}><Id text={`${secret.namespace}/${secret.name}`} /></a></td>
                    <td data-label="Remote keys">{secret.remoteKeys.map((key) => <code key={key} className="ns">{key}</code>)}</td>
                    <td data-label="Rollout">{secret.rollout}</td>
                    <td data-label="Last change">{secret.lastChangeTime ? formatTime(secret.lastChangeTime, now) : "Not seen"}</td>
                    <td data-label="Status"><ReadyTag ready={secret.ready} reason={secret.reason} /></td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>

      {linked.length > 0 && (
        <section aria-labelledby="source-credentials">
          <h2 id="source-credentials">Credentials</h2>
          <p className="lede">Remote keys read through this source, grouped across namespaces.</p>
          <ul className="link-list">
            {linked.map((credential) => (
              <li key={credential.id}>
                <a className="key-link" href={credentialHref(credential.id)}><Id text={credential.displayName} /></a>
                <span className={`verdict-tag tone-${verdictTone(credential.verdict)}`}>{verdictLabel(credential.verdict)}</span>
              </li>
            ))}
          </ul>
        </section>
      )}
    </article>
  );
}
