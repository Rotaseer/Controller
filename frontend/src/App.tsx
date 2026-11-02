import { useEffect, useMemo, useState } from "react";
import { DEMO_MODE, loadDashboard } from "./api";
import { severityTone, timeAgo, titleCase } from "./format";
import type { DashboardData, ExternalSecret, Finding, Workload } from "./types";

type Page = "overview" | "secrets" | "workloads" | "findings" | "settings";
type Evidence = "observed" | "inferred" | "unverified";

const icons = {
  overview: "M3 10.5 12 3l9 7.5M5.5 9v11h13V9M9 20v-6h6v6",
  secrets: "M7 4h10l3 3v13H4V4h3Zm3 7h7m-7 4h7M7 8h.01",
  workloads: "M4 5h16v14H4zM8 9h8M8 13h5M8 16h8",
  findings: "M12 3 22 20H2L12 3Zm0 6v5m0 3h.01",
  settings: "M12 8a4 4 0 1 0 0 8 4 4 0 0 0 0-8Zm0-5v2m0 14v2m9-9h-2M5 12H3m15.36-6.36-1.42 1.42M7.06 16.94l-1.42 1.42m12.72 0-1.42-1.42M7.06 7.06 5.64 5.64",
  shield: "M12 3 20 7v6c0 4.5-3.2 7.2-8 9-4.8-1.8-8-4.5-8-9V7l8-4Zm0 5.5a2.5 2.5 0 1 0 0 5 2.5 2.5 0 0 0 0-5Zm0 5v3",
  alert: "M12 8v4m0 4h.01M4.5 19.5h15L12 4.5l-7.5 15Z",
  refresh: "M20 7v5h-5M4 17v-5h5m-3.2-3A7 7 0 0 1 18.5 7L20 12M4 12l1.5 5A7 7 0 0 0 18.2 15",
  search: "M20 20l-4.3-4.3m1.3-5.2a6.5 6.5 0 1 1-13 0 6.5 6.5 0 0 1 13 0Z",
};

const navigation: Array<{ id: Page; label: string }> = [
  { id: "overview", label: "Overview" },
  { id: "secrets", label: "ExternalSecrets" },
  { id: "workloads", label: "Workloads" },
  { id: "findings", label: "Findings" },
  { id: "settings", label: "Settings" },
];

const pageCopy: Record<Page, { title: string; intro: string }> = {
  overview: { title: "Will the next rotation reach your workloads?", intro: "Each step from the secret store to the running application, and how much of it Rotaseer can actually see." },
  secrets: { title: "ExternalSecrets", intro: "Sync state for every ExternalSecret in scope, and the workloads that read its target Secret." },
  workloads: { title: "Workloads", intro: "Workloads that reference a Secret, and how each one consumes it." },
  findings: { title: "Findings", intro: "Places where a rotation could stall, with the evidence behind each one." },
  settings: { title: "Settings", intro: "What the collector can see, and the access it uses to see it." },
};

const severityOrder = ["critical", "high", "medium", "low", "informational"];

function Icon({ path, size = 20 }: { path: string; size?: number }) {
  return (
    <svg aria-hidden="true" width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round">
      <path d={path} />
    </svg>
  );
}

function StatusPill({ value }: { value: string }) {
  const normalized = value.toLowerCase();
  const tone = normalized === "healthy" || normalized === "supported" || normalized === "read-only" ? "success" : normalized === "failed" || normalized === "degraded" || normalized === "unsupported" ? "danger" : "muted";
  return <span className={`status-pill ${tone}`}><span className="status-dot" aria-hidden="true" />{titleCase(value || "unknown")}</span>;
}

function SeverityBadge({ value }: { value: string }) {
  return <span className={`severity-badge ${severityTone(value)}`}>{titleCase(value)}</span>;
}

function EmptyState({ title, detail }: { title: string; detail: string }) {
  return <div className="empty-state"><Icon path={icons.alert} size={24} /><strong>{title}</strong><span>{detail}</span></div>;
}

function workloadsFor(secret: ExternalSecret, workloads: Workload[]) {
  return workloads.filter((workload) => workload.namespace === secret.namespace && workload.secretReferences.some((reference) => reference.secretName === secret.targetSecret));
}

function App() {
  const [page, setPage] = useState<Page>("overview");
  const [data, setData] = useState<DashboardData | null>(null);
  const [loading, setLoading] = useState(true);
  const [refreshing, setRefreshing] = useState(false);
  const [error, setError] = useState("");
  const [query, setQuery] = useState("");
  const [severity, setSeverity] = useState("all");
  const [selectedSecret, setSelectedSecret] = useState("");
  const [lastUpdated, setLastUpdated] = useState("");

  useEffect(() => {
    const controller = new AbortController();
    let firstLoad = true;
    const refresh = () => {
      if (firstLoad) setLoading(true);
      else setRefreshing(true);
      loadDashboard(controller.signal)
        .then((result) => {
          setData(result);
          setError("");
          setLastUpdated(new Date().toISOString());
        })
        .catch((reason: unknown) => {
          if (reason instanceof DOMException && reason.name === "AbortError") return;
          setError(reason instanceof Error ? reason.message : "The API could not be reached.");
        })
        .finally(() => {
          firstLoad = false;
          setLoading(false);
          setRefreshing(false);
        });
    };
    refresh();
    const interval = window.setInterval(refresh, 30_000);
    return () => {
      window.clearInterval(interval);
      controller.abort();
    };
  }, []);

  const selectedExternalSecret = useMemo(() => {
    if (!data) return undefined;
    return data.externalSecrets.items.find((item) => `${item.namespace}/${item.name}` === selectedSecret);
  }, [data, selectedSecret]);

  const filteredFindings = useMemo(() => {
    if (!data) return [];
    const normalizedQuery = query.trim().toLowerCase();
    return data.findings.items.filter((finding) => {
      const matchesSeverity = severity === "all" || finding.severity === severity;
      const haystack = `${finding.title} ${finding.description} ${finding.resourceName} ${finding.resourceNamespace ?? ""} ${finding.evidence.join(" ")}`.toLowerCase();
      return matchesSeverity && (!normalizedQuery || haystack.includes(normalizedQuery));
    });
  }, [data, query, severity]);

  useEffect(() => {
    document.querySelector('.nav-item[aria-current="page"]')?.scrollIntoView({ block: "nearest", inline: "nearest" });
  }, [page]);

  const urgent = data ? data.overview.findingsBySeverity.high + data.overview.findingsBySeverity.critical : 0;
  const copy = pageCopy[page];

  return (
    <div className="app-shell">
      <a className="skip-link" href="#content">Skip to content</a>
      <aside className="sidebar">
        <div className="brand">
          <span className="brand-mark"><Icon path={icons.shield} size={22} /></span>
          <span className="brand-name">Rotaseer</span>
        </div>
        <nav aria-label="Main navigation" className="main-nav">
          {navigation.map((item) => (
            <button className="nav-item" aria-current={page === item.id ? "page" : undefined} key={item.id} onClick={() => setPage(item.id)}>
              <Icon path={icons[item.id]} />
              <span className="nav-label">{item.label}</span>
              {item.id === "findings" && urgent > 0 && <span className="nav-count" aria-label={`${urgent} high or critical`}>{urgent}</span>}
            </button>
          ))}
        </nav>
        <div className="sidebar-foot">
          <div className="collector">
            <span className={`collector-dot ${data?.overview.collection.state.toLowerCase() === "healthy" ? "ok" : ""}`} aria-hidden="true" />
            <span>Collector <strong>{data ? titleCase(data.overview.collection.state).toLowerCase() : "connecting"}</strong></span>
          </div>
          <p>Read-only. Secret values are never read.</p>
        </div>
      </aside>

      <main className="main-area" id="content">
        <header className="topbar">
          <span className="scope">{data ? <>Watching <strong>{data.settings.namespaces.join(", ") || "no namespaces"}</strong></> : "Loading scope"}</span>
          <div className="topbar-actions">
            <span className="refreshed">{lastUpdated ? `Refreshed ${timeAgo(lastUpdated).toLowerCase()}` : ""}</span>
            <button className="button" onClick={() => window.location.reload()} disabled={refreshing}>
              <Icon path={icons.refresh} size={18} />Refresh
            </button>
          </div>
        </header>

        <div className="page-content">
          {DEMO_MODE && <div className="demo-banner" role="status"><strong>Public demo.</strong> Every record here is fictional. Nothing is read from a real cluster.</div>}
          <div className="page-heading">
            <h1>{copy.title}</h1>
            <p>{copy.intro}</p>
          </div>

          {error && <div className="error-banner" role="alert"><Icon path={icons.alert} /><div><strong>The dashboard could not load fresh data</strong><span>{error}</span></div><button className="button" onClick={() => window.location.reload()}>Retry</button></div>}
          {loading && !data ? <div className="loading" aria-label="Loading"><div className="skeleton tall" /><div className="skeleton" /></div> : null}
          {!loading && !data && <EmptyState title="No discovery snapshot yet" detail="Start the backend with a Kubernetes context and the namespaces to watch, then retry." />}
          {data && page === "overview" && <OverviewPage data={data} openFindings={() => setPage("findings")} />}
          {data && page === "secrets" && (
            <SecretsPage data={data} query={query} setQuery={setQuery} selected={selectedExternalSecret} setSelected={(item) => setSelectedSecret(item ? `${item.namespace}/${item.name}` : "")} />
          )}
          {data && page === "workloads" && <WorkloadsPage workloads={data.workloads.items} externalSecrets={data.externalSecrets.items} query={query} setQuery={setQuery} />}
          {data && page === "findings" && <FindingsPage findings={filteredFindings} query={query} setQuery={setQuery} severity={severity} setSeverity={setSeverity} />}
          {data && page === "settings" && <SettingsPage settings={data.settings} />}
        </div>
      </main>
    </div>
  );
}

function OverviewPage({ data, openFindings }: { data: DashboardData; openFindings: () => void }) {
  const { overview } = data;
  const totalFindings = Object.values(overview.findingsBySeverity).reduce((sum, count) => sum + count, 0);
  const healthPercent = overview.externalSecretCount === 0 ? 0 : Math.round((overview.healthySynchronizations / overview.externalSecretCount) * 100);
  const stores = new Set(data.externalSecrets.items.map((item) => `${item.storeReference.kind}/${item.storeReference.name}`)).size;
  const topFindings = [...data.findings.items].sort((a, b) => severityOrder.indexOf(a.severity) - severityOrder.indexOf(b.severity)).slice(0, 3);

  const chain: Array<{ title: string; value: string; note: string; evidence: Evidence; alert?: boolean }> = [
    { title: "Secret store", value: `${stores}`, note: stores === 1 ? "store referenced" : "stores referenced", evidence: "observed" },
    { title: "ESO sync", value: `${overview.healthySynchronizations}/${overview.externalSecretCount}`, note: overview.failedSynchronizations ? `${overview.failedSynchronizations} failing` : "in sync", evidence: "observed", alert: overview.failedSynchronizations > 0 },
    { title: "Kubernetes Secret", value: `${overview.healthySynchronizations}`, note: "written, from ESO status", evidence: "inferred" },
    { title: "Workload", value: `${overview.workloadCount}`, note: overview.workloadsWithRisks ? `${overview.workloadsWithRisks} at risk` : "referencing", evidence: "observed", alert: overview.workloadsWithRisks > 0 },
    { title: "App reload", value: "?", note: "not visible", evidence: "unverified" },
    { title: "Authentication", value: "?", note: "not visible", evidence: "unverified" },
  ];

  return (
    <>
      <section className="chain" aria-label="Rotation propagation chain">
        <ol className="chain-steps">
          {chain.map((step) => (
            <li className={`chain-step ${step.evidence}${step.alert ? " alert" : ""}`} key={step.title}>
              <span className="chain-link" aria-hidden="true" />
              <span className="chain-node" aria-hidden="true" />
              <span className="chain-title">{step.title}</span>
              <span className="chain-value">{step.value}</span>
              <span className="chain-note">{step.note}</span>
              <span className="sr-only">Evidence: {step.evidence}</span>
            </li>
          ))}
        </ol>
        <div className="chain-legend" aria-hidden="true">
          <span><i className="observed" />Observed in the cluster</span>
          <span><i className="inferred" />Inferred from ESO status</span>
          <span><i className="unverified" />Not verified</span>
        </div>
      </section>

      <div className="overview-grid">
        <section className="block">
          <div className="block-head">
            <h2>Needs attention</h2>
            <span className="severity-summary">{severityOrder.filter((level) => overview.findingsBySeverity[level]).map((level) => <span key={level}><SeverityBadge value={level} /> {overview.findingsBySeverity[level]}</span>)}</span>
          </div>
          {topFindings.length === 0 ? <EmptyInline text="No findings in the current ruleset." /> : (
            <ul className="attention-list">
              {topFindings.map((finding) => (
                <li key={finding.id}>
                  <SeverityBadge value={finding.severity} />
                  <div>
                    <strong>{finding.title}</strong>
                    <span><code>{finding.resourceNamespace ? `${finding.resourceNamespace}/` : ""}{finding.resourceName}</code> {finding.resourceKind}</span>
                  </div>
                </li>
              ))}
            </ul>
          )}
          {totalFindings > 0 && <button className="text-button" onClick={openFindings}>Review all {totalFindings} findings</button>}
        </section>

        <section className="block">
          <div className="block-head"><h2>Sync health</h2><span className="block-figure">{healthPercent}% in sync</span></div>
          <div className="meter" role="img" aria-label={`${overview.healthySynchronizations} healthy, ${overview.failedSynchronizations} failed, ${overview.unknownSynchronizations} unknown`}>
            {overview.externalSecretCount > 0 && <>
              <span className="meter-ok" style={{ flexGrow: overview.healthySynchronizations }} />
              <span className="meter-bad" style={{ flexGrow: overview.failedSynchronizations }} />
              <span className="meter-unknown" style={{ flexGrow: overview.unknownSynchronizations }} />
            </>}
          </div>
          <dl className="meter-legend">
            <div><dt><i className="meter-ok" />Healthy</dt><dd>{overview.healthySynchronizations}</dd></div>
            <div><dt><i className="meter-bad" />Failed</dt><dd>{overview.failedSynchronizations}</dd></div>
            <div><dt><i className="meter-unknown" />Unknown</dt><dd>{overview.unknownSynchronizations}</dd></div>
          </dl>
          <p className="caveat">ESO reporting Ready means the Secret was written. It does not show that the application reloaded it or can still authenticate.</p>

          <h2 className="sub-head">Recent changes</h2>
          {overview.recentChanges.length === 0 ? <EmptyInline text="No changes observed since the collector started." /> : (
            <ul className="change-list">
              {overview.recentChanges.slice(0, 5).map((change) => (
                <li key={change.id}>
                  <div><strong>{change.summary}</strong><span>{change.resourceKind} <code>{change.namespace ? `${change.namespace}/` : ""}{change.name}</code></span></div>
                  <time dateTime={change.observedAt}>{timeAgo(change.observedAt)}</time>
                </li>
              ))}
            </ul>
          )}
        </section>
      </div>
    </>
  );
}

function EmptyInline({ text }: { text: string }) { return <p className="empty-inline">{text}</p>; }

function SearchBox({ value, onChange, placeholder }: { value: string; onChange: (value: string) => void; placeholder: string }) {
  return <label className="search-box"><Icon path={icons.search} size={18} /><span className="sr-only">Search</span><input type="search" value={value} onChange={(event) => onChange(event.target.value)} placeholder={placeholder} /></label>;
}

function SecretsPage({ data, query, setQuery, selected, setSelected }: { data: DashboardData; query: string; setQuery: (value: string) => void; selected?: ExternalSecret; setSelected: (value?: ExternalSecret) => void }) {
  const secrets = data.externalSecrets.items.filter((item) => `${item.namespace} ${item.name} ${item.targetSecret} ${item.storeReference.name}`.toLowerCase().includes(query.toLowerCase()));
  const dependents = selected ? workloadsFor(selected, data.workloads.items) : [];
  const findings = selected ? data.findings.items.filter((finding) => (finding.resourceKind === "ExternalSecret" && finding.resourceNamespace === selected.namespace && finding.resourceName === selected.name) || dependents.some((workload) => workload.kind === finding.resourceKind && workload.namespace === finding.resourceNamespace && workload.name === finding.resourceName)) : [];
  return (
    <div className="page-stack">
      <div className="toolbar"><SearchBox value={query} onChange={setQuery} placeholder="Search name, namespace or target" /><span className="result-count">{secrets.length} {secrets.length === 1 ? "resource" : "resources"}</span></div>
      {secrets.length === 0 ? <EmptyState title="No ExternalSecrets match" detail="Clear the search, or check the namespaces and ESO API support in Settings." /> : (
        <div className="inventory-layout">
          <div className="table-wrap"><table><thead><tr><th>ExternalSecret</th><th>Target Secret</th><th>Store</th><th>Refresh</th><th>Sync</th><th>Used by</th></tr></thead><tbody>
            {secrets.map((item) => {
              const count = workloadsFor(item, data.workloads.items).length;
              const isSelected = selected?.name === item.name && selected.namespace === item.namespace;
              return <tr className={isSelected ? "selected" : ""} aria-selected={isSelected} key={`${item.namespace}/${item.name}`} onClick={() => setSelected(item)} tabIndex={0} onKeyDown={(event) => { if (event.key === "Enter" || event.key === " ") { event.preventDefault(); setSelected(item); } }}>
                <td><code className="strong">{item.name}</code><small>{item.namespace}</small></td><td><code>{item.targetSecret}</code></td><td>{item.storeReference.kind}<small>{item.storeReference.name || "No store reference"}</small></td><td>{item.refreshPolicy || "Unknown"}<small>{item.refreshInterval ? `every ${item.refreshInterval}` : "No interval"}</small></td><td><StatusPill value={item.syncState} /></td><td className="num">{count}</td>
              </tr>;
            })}
          </tbody></table></div>
          <SecretDetail selected={selected} dependents={dependents} findings={findings} />
        </div>
      )}
    </div>
  );
}

function SecretDetail({ selected, dependents, findings }: { selected?: ExternalSecret; dependents: Workload[]; findings: Finding[] }) {
  if (!selected) return <aside className="detail detail-empty"><strong>Select an ExternalSecret</strong><span>Its sync evidence, the workloads that use it and related findings show up here.</span></aside>;
  return <aside className="detail" aria-label={`Details for ${selected.name}`}>
    <div className="detail-head"><div><h2><code>{selected.name}</code></h2><span>in {selected.namespace}</span></div><StatusPill value={selected.syncState} /></div>
    <dl className="fields">
      <DetailField label="Target Secret" value={selected.targetSecret} mono />
      <DetailField label="Store" value={`${selected.storeReference.kind} ${selected.storeReference.name}`} />
      <DetailField label="Refresh policy" value={selected.refreshPolicy || "Unknown"} />
      <DetailField label="Refresh interval" value={selected.refreshInterval || "Not configured"} />
      <DetailField label="Last ESO refresh" value={selected.refreshTime ? new Date(selected.refreshTime).toLocaleString() : "Not observed"} />
    </dl>
    <div className="detail-lists"><div>
    <h3>Used by <span className="count">{dependents.length}</span></h3>
    {dependents.length === 0 ? <EmptyInline text="No workload in scope references this Secret." /> : <ul className="plain-list">{dependents.map((workload) => <li key={`${workload.kind}/${workload.namespace}/${workload.name}`}><code>{workload.name}</code><small>{workload.kind} in {workload.namespace}</small></li>)}</ul>}
    </div><div>
    <h3>Findings <span className="count">{findings.length}</span></h3>
    {findings.length === 0 ? <EmptyInline text="No findings for this ExternalSecret or its workloads." /> : <ul className="plain-list">{findings.slice(0, 3).map((finding) => <li key={finding.id}><SeverityBadge value={finding.severity} /><span>{finding.title}</span></li>)}</ul>}
    </div></div>
    <p className="caveat">A Ready status does not show that workloads reloaded the new value.</p>
  </aside>;
}

function DetailField({ label, value, mono = false }: { label: string; value: string; mono?: boolean }) {
  return <div className="field"><dt>{label}</dt><dd>{mono ? <code>{value}</code> : value}</dd></div>;
}

function WorkloadsPage({ workloads, externalSecrets, query, setQuery }: { workloads: Workload[]; externalSecrets: ExternalSecret[]; query: string; setQuery: (value: string) => void }) {
  const filtered = workloads.filter((item) => `${item.kind} ${item.namespace} ${item.name} ${item.secretReferences.map((reference) => reference.secretName).join(" ")}`.toLowerCase().includes(query.toLowerCase()));
  return <div className="page-stack"><div className="toolbar"><SearchBox value={query} onChange={setQuery} placeholder="Search workload or Secret name" /><span className="result-count">{filtered.length} {filtered.length === 1 ? "workload" : "workloads"}</span></div>
    {filtered.length === 0 ? <EmptyState title="No workloads match" detail="Deployments, StatefulSets, DaemonSets, Jobs and CronJobs that reference a Secret show up here." /> : <div className="table-wrap"><table><thead><tr><th>Workload</th><th>Namespace</th><th>Secrets</th><th>Consumed as</th><th>Last pod start</th></tr></thead><tbody>{filtered.map((workload) => {
      const mechanisms = [...new Set(workload.secretReferences.map((reference) => reference.mechanism))];
      const mapped = workload.secretReferences.filter((reference) => externalSecrets.some((secret) => secret.namespace === workload.namespace && secret.targetSecret === reference.secretName)).length;
      return <tr key={`${workload.kind}/${workload.namespace}/${workload.name}`}><td><code className="strong">{workload.name}</code><small>{workload.kind}</small></td><td>{workload.namespace}</td><td><div className="chips">{workload.secretReferences.length ? workload.secretReferences.map((reference, index) => <code className="chip" key={`${reference.secretName}-${reference.mechanism}-${index}`}>{reference.secretName}</code>) : <span className="muted">No Secret references</span>}</div><small>{mapped} of {workload.secretReferences.length} managed by ESO</small></td><td><div className="chips">{mechanisms.length ? mechanisms.map((mechanism) => <span key={mechanism}>{titleCase(mechanism)}{workload.secretReferences.some((ref) => ref.mechanism === mechanism && ref.subPath) && <b className="warn"> with subPath</b>}</span>) : <span className="muted">None</span>}</div></td><td>{timeAgo(workload.lastObservedPodStart)}</td></tr>;
    })}</tbody></table></div>}
  </div>;
}

function FindingsPage({ findings, query, setQuery, severity, setSeverity }: { findings: Finding[]; query: string; setQuery: (value: string) => void; severity: string; setSeverity: (value: string) => void }) {
  return <div className="page-stack"><div className="toolbar"><SearchBox value={query} onChange={setQuery} placeholder="Search title, resource or evidence" /><label className="filter-select"><span>Severity</span><select value={severity} onChange={(event) => setSeverity(event.target.value)}><option value="all">All</option><option value="critical">Critical</option><option value="high">High</option><option value="medium">Medium</option><option value="low">Low</option><option value="informational">Informational</option></select></label><span className="result-count">{findings.length} {findings.length === 1 ? "finding" : "findings"}</span></div>
    {findings.length === 0 ? <EmptyState title="No findings match" detail="Change the severity or the search, or wait for discovery to finish." /> : <div className="finding-list">{findings.map((finding) => <article className={`finding ${severityTone(finding.severity)}`} key={finding.id}>
      <div className="finding-head"><SeverityBadge value={finding.severity} /><h2>{finding.title}</h2></div>
      <p className="finding-resource">{finding.resourceKind} <code>{finding.resourceNamespace ? `${finding.resourceNamespace}/` : ""}{finding.resourceName}</code>, {finding.confidence.toLowerCase()} confidence</p>
      <p>{finding.description}</p>
      <div className="finding-body">
        <div><h3>Evidence</h3><ul>{finding.evidence.map((item, index) => <li key={`${finding.id}-${index}`}>{item}</li>)}</ul></div>
        <div className="recommendation"><h3>What to do</h3><p>{finding.recommendation}</p></div>
      </div>
    </article>)}</div>}
  </div>;
}

function SettingsPage({ settings }: { settings: DashboardData["settings"] }) {
  return <div className="settings-layout"><div className="settings-main">
    <section className="block"><div className="block-head"><h2>Kubernetes connection</h2><StatusPill value={settings.connectionStatus} /></div><p className="muted">Last observed {timeAgo(settings.observedAt).toLowerCase()}</p><dl className="fields">
      <DetailField label="ESO API" value={settings.eso.groupVersion || "Not detected"} mono />
      <DetailField label="ESO support" value={titleCase(settings.eso.state)} />
      <DetailField label="Namespaces" value={settings.namespaces.length ? settings.namespaces.join(", ") : "None"} />
    </dl></section>
    <section className="block"><h2>Resources it discovers</h2><div className="chips roomy">{settings.supportedResourceTypes.map((resource) => <span className="chip" key={resource}>{resource}</span>)}</div></section>
    <section className="block"><h2>Access</h2><dl className="fields">
      <div className="field"><dt>Mode</dt><dd><StatusPill value={settings.permissions.mode} /></dd></div>
      <div className="field"><dt>Reads Secret objects</dt><dd className={settings.permissions.secretObjectsRequested ? "text-danger" : "text-success"}>{settings.permissions.secretObjectsRequested ? "Yes" : "No"}</dd></div>
      <div className="field"><dt>Changes resources</dt><dd className={settings.permissions.mutationsEnabled ? "text-danger" : "text-success"}>{settings.permissions.mutationsEnabled ? "Yes" : "No"}</dd></div>
    </dl></section>
  </div>
  <aside className="note">
    <h2>What Rotaseer cannot see</h2>
    <p>It observes ESO sync and Kubernetes state. Whether an application reloaded a credential, or can still authenticate with it, stays unverified unless a test integration proves it.</p>
    <h3>One assumption to keep true</h3>
    <p>Kubernetes returns full workload objects to anyone allowed to list them. Keep credentials in Secret references, never in plain environment values or ESO templates.</p>
  </aside></div>;
}

export default App;
