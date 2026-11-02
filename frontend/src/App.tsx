import React, { useEffect, useMemo, useState } from "react";
import { DEMO_MODE, loadDashboard } from "./api";
import { severityTone, timeAgo, titleCase } from "./format";
import type { DashboardData, ExternalSecret, Finding, Workload } from "./types";

type Page = "overview" | "secrets" | "workloads" | "findings" | "settings";

const navigation: Array<{ id: Page; label: string; icon: string }> = [
  { id: "overview", label: "Overview", icon: "M3 10.5 12 3l9 7.5M5.5 9v11h13V9M9 20v-6h6v6" },
  { id: "secrets", label: "ExternalSecrets", icon: "M7 4h10l3 3v13H4V4h3Zm3 7h7m-7 4h7M7 8h.01" },
  { id: "workloads", label: "Workloads", icon: "M4 5h16v14H4zM8 9h8M8 13h5M8 16h8" },
  { id: "findings", label: "Findings", icon: "M12 3 22 20H2L12 3Zm0 6v5m0 3h.01" },
  { id: "settings", label: "Settings", icon: "M12 8a4 4 0 1 0 0 8 4 4 0 0 0 0-8Zm0-5v2m0 14v2m9-9h-2M5 12H3m15.36-6.36-1.42 1.42M7.06 16.94l-1.42 1.42m12.72 0-1.42-1.42M7.06 7.06 5.64 5.64" },
];

const pageTitles: Record<Page, string> = {
  overview: "Overview",
  secrets: "ExternalSecrets",
  workloads: "Workloads",
  findings: "Findings",
  settings: "Settings",
};

function Icon({ path, size = 18 }: { path: string; size?: number }) {
  return (
    <svg aria-hidden="true" width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" strokeLinejoin="round">
      <path d={path} />
    </svg>
  );
}

function StatusPill({ value }: { value: string }) {
  const normalized = value.toLowerCase();
  const tone = normalized === "healthy" || normalized === "supported" ? "success" : normalized === "failed" || normalized === "degraded" || normalized === "unsupported" ? "danger" : "muted";
  return <span className={`status-pill ${tone}`}><span className="status-dot" />{titleCase(value || "unknown")}</span>;
}

function SeverityBadge({ value }: { value: string }) {
  return <span className={`severity-badge ${severityTone(value)}`}>{titleCase(value)}</span>;
}

function EmptyState({ title, detail }: { title: string; detail: string }) {
  return <div className="empty-state"><span className="empty-mark"><Icon path="M12 8v4m0 4h.01M4.5 19.5h15L12 4.5l-7.5 15Z" /></span><strong>{title}</strong><span>{detail}</span></div>;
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

  const pageIcon = navigation.find((item) => item.id === page)?.icon ?? navigation[0].icon;

  return (
    <div className="app-shell">
      <aside className="sidebar">
        <div className="brand-lockup">
          <div className="brand-mark"><Icon path="M12 3 20 7v6c0 4.5-3.2 7.2-8 9-4.8-1.8-8-4.5-8-9V7l8-4Zm0 5.5a2.5 2.5 0 1 0 0 5 2.5 2.5 0 0 0 0-5Zm0 5v3" size={22} /></div>
          <div><strong>Rotaseer</strong><span>ROTATION READINESS</span></div>
        </div>
        <div className="workspace-label">WORKSPACE</div>
        <nav aria-label="Main navigation" className="main-nav">
          {navigation.map((item) => (
            <button className={`nav-item ${page === item.id ? "active" : ""}`} key={item.id} onClick={() => setPage(item.id)}>
              <Icon path={item.icon} />
              <span>{item.label}</span>
              {item.id === "findings" && data && data.overview.findingsBySeverity.high + data.overview.findingsBySeverity.critical > 0 && (
                <span className="nav-count">{data.overview.findingsBySeverity.high + data.overview.findingsBySeverity.critical}</span>
              )}
            </button>
          ))}
        </nav>
        <div className="sidebar-bottom">
          <div className="connection-card">
            <div className="connection-icon"><Icon path="M12 3a9 9 0 1 0 9 9" /><span /></div>
            <div><span className="connection-label">COLLECTOR</span><strong>{data ? titleCase(data.overview.collection.state) : "Connecting"}</strong></div>
          </div>
          <div className="sidebar-note">Read-only discovery<br />No Secret values accessed</div>
        </div>
      </aside>

      <main className="main-area">
        <header className="topbar">
          <div className="breadcrumb"><span>Workspace</span><Icon path="m9 18 6-6-6-6" size={14} /><strong>{pageTitles[page]}</strong></div>
          <div className="topbar-actions">
            <div className="cluster-chip"><span className="cluster-indicator" /><span>Configured namespaces</span><strong>{data?.settings.namespaceCount ?? "—"}</strong></div>
            <button className="icon-button" title="Refresh data" aria-label="Refresh data" onClick={() => window.location.reload()} disabled={refreshing}>
              <Icon path="M20 7v5h-5M4 17v-5h5m-3.2-3A7 7 0 0 1 18.5 7L20 12M4 12l1.5 5A7 7 0 0 0 18.2 15" />
            </button>
            <div className="avatar" aria-label={DEMO_MODE ? "Public demo" : "Workspace"}>RS</div>
          </div>
        </header>

        <div className="page-content">
          {DEMO_MODE && <div className="demo-banner" role="status"><strong>Public demo · synthetic data</strong><span>This showcase uses fictional records only. It is not connected to a Kubernetes cluster.</span></div>}
          <div className="page-heading">
            <div>
              <div className="eyebrow"><Icon path={pageIcon} size={15} /> READINESS INTELLIGENCE</div>
              <h1>{pageTitles[page]}</h1>
              <p className="page-subtitle">Evidence for credential updates across your Kubernetes workloads.</p>
            </div>
            <div className="heading-meta">
              <span className="observed-label">Last refreshed</span>
              <strong>{lastUpdated ? timeAgo(lastUpdated) : "—"}</strong>
            </div>
          </div>

          {error && <div className="error-banner" role="alert"><Icon path="M12 8v4m0 4h.01M4.5 19.5h15L12 4.5l-7.5 15Z" /><div><strong>Connection needs attention</strong><span>{error}</span></div><button onClick={() => window.location.reload()}>Retry</button></div>}
          {loading && !data ? <div className="loading-grid"><div className="skeleton large" /><div className="skeleton" /><div className="skeleton" /></div> : null}
          {!loading && !data && <EmptyState title="No discovery snapshot yet" detail="Start the backend with a Kubernetes context and configured namespaces, then retry." />}
          {data && page === "overview" && <OverviewPage data={data} />}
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

function OverviewPage({ data }: { data: DashboardData }) {
  const { overview } = data;
  const severityOrder = ["critical", "high", "medium", "low", "informational"];
  const totalFindings = Object.values(overview.findingsBySeverity).reduce((sum, count) => sum + count, 0);
  const healthPercent = overview.externalSecretCount === 0 ? 0 : Math.round((overview.healthySynchronizations / overview.externalSecretCount) * 100);
  return (
    <>
      <section className="hero-panel">
        <div className="hero-copy">
          <div className="hero-kicker"><span className="pulse-dot" /> {DEMO_MODE ? "SYNTHETIC DEMO SNAPSHOT" : "LIVE DISCOVERY SNAPSHOT"}</div>
          <h2>See the path from<br /><span>sync to workload.</span></h2>
          <p>Understand where credentials flow, what could block propagation, and which stages still need application-level verification.</p>
          <div className="hero-bottom"><StatusPill value={overview.collection.state} /><span>Observed {timeAgo(overview.collection.lastSuccessAt ?? overview.collection.lastAttemptAt)}</span></div>
        </div>
        <div className="hero-graphic" aria-label="ExternalSecret to workload dependency flow">
          <div className="flow-node source"><span className="node-icon"><Icon path="M7 4h10l3 3v13H4V4h3Zm3 7h7m-7 4h7" /></span><div><small>EXTERNALSECRET</small><strong>{overview.externalSecretCount || "No"} discovered</strong></div><span className="node-state"><i /></span></div>
          <div className="flow-line"><span /><span /></div>
          <div className="flow-node target"><span className="node-icon"><Icon path="M4 5h16v14H4zM8 9h8M8 13h5" /></span><div><small>WORKLOADS</small><strong>{overview.workloadCount} mapped</strong></div><span className="node-state"><i /></span></div>
          <div className="graphic-glow" />
          <div className="graphic-caption">Namespace-qualified dependency graph</div>
        </div>
      </section>

      <section className="stats-grid" aria-label="Readiness summary">
        <StatCard label="ExternalSecrets" value={overview.externalSecretCount} icon="M7 4h10l3 3v13H4V4h3Zm3 7h7m-7 4h7" detail="Discovered in scope" tone="purple" />
        <StatCard label="Workloads" value={overview.workloadCount} icon="M4 5h16v14H4zM8 9h8M8 13h5" detail="With supported controllers" tone="blue" />
        <StatCard label="Sync failures" value={overview.failedSynchronizations} icon="M12 8v4m0 4h.01M4.5 19.5h15L12 4.5l-7.5 15Z" detail={`${overview.unknownSynchronizations} state unknown`} tone="red" />
        <StatCard label="Workloads at risk" value={overview.workloadsWithRisks} icon="M12 3 20 7v6c0 4.5-3.2 7.2-8 9-4.8-1.8-8-4.5-8-9V7l8-4Z" detail={`${totalFindings} findings total`} tone="amber" />
      </section>

      <section className="content-grid overview-grid">
        <Panel title="Synchronization health" eyebrow="ESO STATUS" trailing={<span className="panel-value">{healthPercent}% ready</span>}>
          <div className="health-meter"><div className="health-meter-fill" style={{ width: `${healthPercent}%` }} /></div>
          <div className="sync-breakdown">
            <span><i className="legend-dot success-dot" /> Healthy <strong>{overview.healthySynchronizations}</strong></span>
            <span><i className="legend-dot danger-dot" /> Failed <strong>{overview.failedSynchronizations}</strong></span>
            <span><i className="legend-dot muted-dot" /> Unknown <strong>{overview.unknownSynchronizations}</strong></span>
          </div>
          <div className="evidence-note"><Icon path="M12 8v4m0 4h.01M4.5 19.5h15L12 4.5l-7.5 15Z" size={16} /><span>ESO Ready confirms synchronization only. It does not prove application reload or authentication.</span></div>
        </Panel>
        <Panel title="Findings by severity" eyebrow="RULES ENGINE" trailing={<span className="panel-value">{totalFindings} total</span>}>
          <div className="severity-bars">
            {severityOrder.map((level) => {
              const count = overview.findingsBySeverity[level] ?? 0;
              const width = totalFindings ? Math.max(count ? 4 : 0, (count / totalFindings) * 100) : 0;
              return <div className="severity-row" key={level}><span>{titleCase(level)}</span><div className="severity-track"><i className={`bar-${severityTone(level)}`} style={{ width: `${width}%` }} /></div><strong>{count}</strong></div>;
            })}
          </div>
        </Panel>
      </section>

      <section className="content-grid lower-grid">
        <Panel title="Recent changes" eyebrow="NORMALIZED EVENT HISTORY" trailing={<span className="subtle-count">{overview.recentChanges.length} / 50</span>}>
          {overview.recentChanges.length === 0 ? <EmptyInline text="No changes observed in this process yet." /> : (
            <div className="change-list">{overview.recentChanges.slice(0, 5).map((change) => <div className="change-item" key={change.id}><span className={`change-icon ${change.changeType}`}><Icon path={change.changeType === "removed" ? "M5 12h14" : "M12 5v14m-7-7h14"} size={15} /></span><div className="change-copy"><strong>{change.resourceKind} <span>{change.namespace ? `${change.namespace}/` : ""}{change.name}</span></strong><small>{change.summary}</small></div><time>{timeAgo(change.observedAt)}</time></div>)}</div>
          )}
        </Panel>
        <Panel title="Rotation evidence" eyebrow="WHAT THE SNAPSHOT CAN CONFIRM">
          <div className="evidence-stages">
            <EvidenceStage number="01" title="ESO synchronization" state={overview.failedSynchronizations > 0 ? "Review" : "Observed"} tone={overview.failedSynchronizations > 0 ? "warning" : "success"} />
            <EvidenceStage number="02" title="Kubernetes propagation" state="Inferred" tone="info" />
            <EvidenceStage number="03" title="Application reload" state="Unverified" tone="muted" />
            <EvidenceStage number="04" title="Authentication" state="Unverified" tone="muted" />
          </div>
        </Panel>
      </section>
    </>
  );
}

function StatCard({ label, value, icon, detail, tone }: { label: string; value: number; icon: string; detail: string; tone: string }) {
  return <article className="stat-card"><div className={`stat-icon ${tone}`}><Icon path={icon} /></div><div className="stat-label">{label}</div><div className="stat-value">{value}</div><div className="stat-detail">{detail}</div></article>;
}

function Panel({ title, eyebrow, trailing, children }: { title: string; eyebrow: string; trailing?: React.ReactNode; children: React.ReactNode }) {
  return <section className="panel"><div className="panel-heading"><div><span className="panel-eyebrow">{eyebrow}</span><h3>{title}</h3></div>{trailing}</div>{children}</section>;
}

function EvidenceStage({ number, title, state, tone }: { number: string; title: string; state: string; tone: string }) {
  return <div className="evidence-stage"><span className="stage-number">{number}</span><strong>{title}</strong><span className={`stage-state ${tone}`}>{state}</span></div>;
}

function EmptyInline({ text }: { text: string }) { return <div className="empty-inline">{text}</div>; }

function SearchBox({ value, onChange, placeholder }: { value: string; onChange: (value: string) => void; placeholder: string }) {
  return <label className="search-box"><Icon path="M20 20l-4.3-4.3m1.3-5.2a6.5 6.5 0 1 1-13 0 6.5 6.5 0 0 1 13 0Z" size={17} /><input value={value} onChange={(event) => onChange(event.target.value)} placeholder={placeholder} /></label>;
}

function SecretsPage({ data, query, setQuery, selected, setSelected }: { data: DashboardData; query: string; setQuery: (value: string) => void; selected?: ExternalSecret; setSelected: (value?: ExternalSecret) => void }) {
  const secrets = data.externalSecrets.items.filter((item) => `${item.namespace} ${item.name} ${item.targetSecret} ${item.storeReference.name}`.toLowerCase().includes(query.toLowerCase()));
  const dependents = selected ? data.workloads.items.filter((workload) => workload.namespace === selected.namespace && workload.secretReferences.some((reference) => reference.secretName === selected.targetSecret)) : [];
  const findings = selected ? data.findings.items.filter((finding) => (finding.resourceKind === "ExternalSecret" && finding.resourceNamespace === selected.namespace && finding.resourceName === selected.name) || dependents.some((workload) => workload.kind === finding.resourceKind && workload.namespace === finding.resourceNamespace && workload.name === finding.resourceName)) : [];
  return (
    <div className="page-stack">
      <div className="toolbar"><SearchBox value={query} onChange={setQuery} placeholder="Search name, namespace or target" /><span className="result-count">{secrets.length} resources</span></div>
      {secrets.length === 0 ? <EmptyState title="No ExternalSecrets discovered" detail="Check the configured namespaces and the ESO API capability in Settings." /> : (
        <div className="inventory-layout">
          <div className="table-card"><table><thead><tr><th>Resource</th><th>Target Secret</th><th>Store</th><th>Refresh</th><th>Sync</th><th>Dependents</th></tr></thead><tbody>
            {secrets.map((item) => {
              const count = data.workloads.items.filter((workload) => workload.namespace === item.namespace && workload.secretReferences.some((reference) => reference.secretName === item.targetSecret)).length;
              return <tr className={selected?.name === item.name && selected.namespace === item.namespace ? "selected" : ""} key={`${item.namespace}/${item.name}`} onClick={() => setSelected(item)} tabIndex={0} onKeyDown={(event) => { if (event.key === "Enter") setSelected(item); }}>
                <td><strong>{item.name}</strong><small>{item.namespace}</small></td><td><span className="mono-text">{item.targetSecret}</span></td><td><span>{item.storeReference.kind}</span><small>{item.storeReference.name || "No store reference"}</small></td><td><span>{item.refreshPolicy || "—"}</span><small>{item.refreshInterval || "No interval"}</small></td><td><StatusPill value={item.syncState} /></td><td><span className="count-chip">{count}</span></td>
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
  if (!selected) return <aside className="detail-card detail-placeholder"><span className="detail-icon"><Icon path="M7 4h10l3 3v13H4V4h3Zm3 7h7m-7 4h7" size={22} /></span><strong>Select an ExternalSecret</strong><span>View synchronization evidence, dependent workloads and readiness findings.</span></aside>;
  return <aside className="detail-card"><div className="detail-top"><div className="detail-icon"><Icon path="M7 4h10l3 3v13H4V4h3Zm3 7h7m-7 4h7" size={21} /></div><StatusPill value={selected.syncState} /></div><span className="panel-eyebrow">EXTERNALSECRET</span><h3>{selected.name}</h3><p className="detail-namespace">{selected.namespace} namespace</p><div className="detail-separator" />
    <DetailField label="Target Secret" value={selected.targetSecret} mono /><DetailField label="Store reference" value={`${selected.storeReference.kind} / ${selected.storeReference.name}`} /><DetailField label="Refresh policy" value={selected.refreshPolicy || "Unknown"} /><DetailField label="Refresh interval" value={selected.refreshInterval || "Not configured"} /><DetailField label="Last ESO refresh" value={selected.refreshTime ? new Date(selected.refreshTime).toLocaleString() : "Not observed"} />
    <div className="detail-section-title">DEPENDENT WORKLOADS <span>{dependents.length}</span></div>
    {dependents.length === 0 ? <EmptyInline text="No in-scope workload references this target." /> : <div className="dependent-list">{dependents.map((workload) => <div className="dependent-row" key={`${workload.kind}/${workload.namespace}/${workload.name}`}><span className="mini-resource-icon"><Icon path="M4 5h16v14H4zM8 9h8M8 13h5" size={15} /></span><div><strong>{workload.name}</strong><small>{workload.kind} · {workload.namespace}</small></div></div>)}</div>}
    <div className="detail-section-title">READINESS FINDINGS <span>{findings.length}</span></div>{findings.length === 0 ? <EmptyInline text="No findings for this resource in the current ruleset." /> : <div className="compact-findings">{findings.slice(0, 3).map((finding) => <div key={finding.id}><SeverityBadge value={finding.severity} /><span>{finding.title}</span></div>)}</div>}
    <div className="detail-caveat"><Icon path="M12 8v4m0 4h.01M4.5 19.5h15L12 4.5l-7.5 15Z" size={15} /><span>Ready state does not verify workload reload or authentication.</span></div>
  </aside>;
}

function DetailField({ label, value, mono = false }: { label: string; value: string; mono?: boolean }) {
  return <div className="detail-field"><span>{label}</span><strong className={mono ? "mono-text" : ""}>{value}</strong></div>;
}

function WorkloadsPage({ workloads, externalSecrets, query, setQuery }: { workloads: Workload[]; externalSecrets: ExternalSecret[]; query: string; setQuery: (value: string) => void }) {
  const filtered = workloads.filter((item) => `${item.kind} ${item.namespace} ${item.name} ${item.secretReferences.map((reference) => reference.secretName).join(" ")}`.toLowerCase().includes(query.toLowerCase()));
  return <div className="page-stack"><div className="toolbar"><SearchBox value={query} onChange={setQuery} placeholder="Search workload or Secret reference" /><span className="result-count">{filtered.length} workloads</span></div>
    {filtered.length === 0 ? <EmptyState title="No workloads discovered" detail="Supported Deployments, StatefulSets, DaemonSets, Jobs and CronJobs appear here." /> : <div className="table-card"><table><thead><tr><th>Workload</th><th>Namespace</th><th>Secret dependencies</th><th>Consumption</th><th>Pod start</th></tr></thead><tbody>{filtered.map((workload) => {
      const mechanisms = [...new Set(workload.secretReferences.map((reference) => reference.mechanism))];
      const mapped = workload.secretReferences.filter((reference) => externalSecrets.some((secret) => secret.namespace === workload.namespace && secret.targetSecret === reference.secretName)).length;
      return <tr key={`${workload.kind}/${workload.namespace}/${workload.name}`}><td><strong>{workload.name}</strong><small>{workload.kind}</small></td><td>{workload.namespace}</td><td><div className="reference-cell">{workload.secretReferences.length ? workload.secretReferences.map((reference, index) => <span className="mono-chip" key={`${reference.secretName}-${reference.mechanism}-${index}`}>{reference.secretName}</span>) : <span className="muted-text">No Secret references</span>}</div><small>{mapped} mapped to discovered ExternalSecret{mapped === 1 ? "" : "s"}</small></td><td><div className="mechanism-list">{mechanisms.length ? mechanisms.map((mechanism) => <span key={mechanism}>{titleCase(mechanism)}{workload.secretReferences.some((ref) => ref.mechanism === mechanism && ref.subPath) && <b> subPath</b>}</span>) : <span className="muted-text">—</span>}</div></td><td>{timeAgo(workload.lastObservedPodStart)}</td></tr>;
    })}</tbody></table></div>}
  </div>;
}

function FindingsPage({ findings, query, setQuery, severity, setSeverity }: { findings: Finding[]; query: string; setQuery: (value: string) => void; severity: string; setSeverity: (value: string) => void }) {
  return <div className="page-stack"><div className="toolbar"><SearchBox value={query} onChange={setQuery} placeholder="Search evidence, resource or recommendation" /><label className="filter-select"><span>Severity</span><select value={severity} onChange={(event) => setSeverity(event.target.value)}><option value="all">All severities</option><option value="critical">Critical</option><option value="high">High</option><option value="medium">Medium</option><option value="low">Low</option><option value="informational">Informational</option></select></label><span className="result-count">{findings.length} findings</span></div>
    {findings.length === 0 ? <EmptyState title="No findings match this view" detail="Adjust the severity filter or search term, or check whether discovery has completed." /> : <div className="finding-list">{findings.map((finding) => <article className="finding-card" key={finding.id}><div className={`finding-mark ${severityTone(finding.severity)}`}><Icon path="M12 8v4m0 4h.01M4.5 19.5h15L12 4.5l-7.5 15Z" /></div><div className="finding-main"><div className="finding-title-row"><h3>{finding.title}</h3><SeverityBadge value={finding.severity} /></div><p>{finding.description}</p><div className="finding-resource"><span>{finding.resourceKind}</span><strong>{finding.resourceNamespace ? `${finding.resourceNamespace}/` : ""}{finding.resourceName}</strong><span className="confidence-chip">{titleCase(finding.confidence)} confidence</span></div><div className="finding-evidence"><span className="panel-eyebrow">EVIDENCE</span><ul>{finding.evidence.map((item, index) => <li key={`${finding.id}-${index}`}>{item}</li>)}</ul></div><div className="recommendation"><span>Recommended action</span><p>{finding.recommendation}</p></div></div></article>)}</div>}
  </div>;
}

function SettingsPage({ settings }: { settings: DashboardData["settings"] }) {
  return <div className="settings-layout"><div className="settings-main"><Panel title="Connection status" eyebrow="KUBERNETES API"><div className="settings-status"><StatusPill value={settings.connectionStatus} /><span>Last observed {timeAgo(settings.observedAt)}</span></div><div className="settings-fields"><DetailField label="ESO API group/version" value={settings.eso.groupVersion || "Not detected"} /><DetailField label="ESO capability" value={settings.eso.state} /><DetailField label="Configured namespaces" value={settings.namespaces.length ? settings.namespaces.join(", ") : "None"} /></div></Panel><Panel title="Discovery capabilities" eyebrow="SUPPORTED RESOURCES"><div className="resource-grid">{settings.supportedResourceTypes.map((resource) => <span className="resource-chip" key={resource}><i />{resource}</span>)}</div></Panel><Panel title="Permissions posture" eyebrow="READ-ONLY ACCESS"><div className="permission-row"><span>Access mode</span><StatusPill value={settings.permissions.mode} /></div><div className="permission-row"><span>Kubernetes Secret objects requested</span><strong className={settings.permissions.secretObjectsRequested ? "text-danger" : "text-success"}>{settings.permissions.secretObjectsRequested ? "Yes" : "No"}</strong></div><div className="permission-row"><span>Resource mutations enabled</span><strong className={settings.permissions.mutationsEnabled ? "text-danger" : "text-success"}>{settings.permissions.mutationsEnabled ? "Yes" : "No"}</strong></div></Panel></div><aside className="settings-aside"><div className="security-callout"><span className="callout-icon"><Icon path="M12 3 20 7v6c0 4.5-3.2 7.2-8 9-4.8-1.8-8-4.5-8-9V7l8-4Z" /></span><h3>Evidence has boundaries</h3><p>ESO synchronization and Kubernetes state are observable. Application reload and authentication remain unverified unless an explicit test integration proves them.</p><div className="callout-divider" /><span className="panel-eyebrow">IMPORTANT SECURITY ASSUMPTION</span><p className="small-copy">Kubernetes returns complete authorized workload objects. Keep credentials in Secret references, not plain environment literals or ESO templates.</p></div><div className="version-card"><span className="panel-eyebrow">DISCOVERY SCOPE</span><strong>{settings.namespaceCount} namespaces</strong><span>{settings.namespaces.join(" · ") || "No scope configured"}</span></div></aside></div>;
}

export default App;
