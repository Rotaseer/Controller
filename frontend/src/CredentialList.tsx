import { useMemo, useState } from "react";
import { VERDICTS, rotationState, verdictLabel, verdictTone } from "./format";
import { Id } from "./Id";
import { credentialHref } from "./route";
import type { CredentialSummary } from "./types";

export function filterCredentials(items: CredentialSummary[], verdict: string, query: string): CredentialSummary[] {
  const needle = query.trim().toLowerCase();
  return items.filter((item) => {
    if (verdict !== "all" && item.verdict !== verdict) return false;
    if (!needle) return true;
    return [item.displayName, item.key.storeRef, item.key.region, ...item.namespaces].join(" ").toLowerCase().includes(needle);
  });
}

const sentence = (text: string) => text.charAt(0).toUpperCase() + text.slice(1);

export function rotationTone(state: string): string {
  if (state === "RETIRE_READY" || state === "VERIFIED") return "ok";
  if (state === "STALLED") return "failed";
  return "pending";
}

export function CredentialList({ items }: { items: CredentialSummary[] }) {
  const [verdict, setVerdict] = useState("all");
  const [query, setQuery] = useState("");
  const shown = useMemo(() => filterCredentials(items, verdict, query), [items, verdict, query]);
  const count = (value: string) => (value === "all" ? items.length : items.filter((item) => item.verdict === value).length);

  return (
    <>
      <header className="page-head">
        <h1 tabIndex={-1}>Credentials</h1>
        <p>Each row is one value in a secret store, grouped across namespaces. Open one to see if you can rotate it now.</p>
      </header>

      <div className="filters">
        <fieldset className="verdict-filter">
          <legend className="sr-only">Verdict</legend>
          {["all", ...VERDICTS].map((value) => (
            <label key={value} className={value === "all" ? "" : `tone-${verdictTone(value)}`}>
              <input type="radio" name="verdict" value={value} checked={verdict === value} onChange={() => setVerdict(value)} />
              <span>{value === "all" ? "All" : verdictLabel(value)} <span className="count">{count(value)}</span></span>
            </label>
          ))}
        </fieldset>
        <label className="search">
          <span className="sr-only">Search credentials</span>
          <input type="search" value={query} onChange={(event) => setQuery(event.target.value)} placeholder="Search key, store or namespace" />
        </label>
      </div>

      {shown.length === 0 ? (
        <p className="empty">{items.length === 0 ? "No credentials found. Rotaseer lists values that ExternalSecrets read in the watched namespaces." : "No credentials match. Clear the search or pick another verdict."}</p>
      ) : (
        <div className="table-wrap">
          <table className="credentials">
            <thead>
              <tr><th scope="col">Remote key</th><th scope="col">Store</th><th scope="col">Namespaces</th><th scope="col" className="num">Consumers</th><th scope="col">Rotation</th><th scope="col">Verdict</th></tr>
            </thead>
            <tbody>
              {shown.map((item) => (
                <tr key={item.id}>
                  <td data-label="Remote key"><a className="key-link" href={credentialHref(item.id)}><Id text={item.displayName} /></a></td>
                  <td data-label="Store"><Id text={item.key.storeRef} /><span className="sub"><code>{item.key.region}</code></span></td>
                  <td data-label="Namespaces">{item.namespaces.length ? item.namespaces.map((ns) => <code key={ns} className="ns">{ns}</code>) : "None"}</td>
                  <td data-label="Consumers" className="num">{item.consumerCount}<span className="unit"> {item.consumerCount === 1 ? "consumer" : "consumers"}</span></td>
                  <td data-label="Rotation" className="rotation-cell">
                    {item.rotationState
                      ? <span className={`rotation-chip rotation-${rotationTone(item.rotationState)}`}><span className="sr-only">Rotation </span>{sentence(rotationState(item.rotationState))}</span>
                      : <span className="quiet">None seen</span>}
                  </td>
                  <td data-label="Verdict" className="verdict-cell">
                    <span className={`verdict-tag tone-${verdictTone(item.verdict)}`}>{verdictLabel(item.verdict)}</span>
                    {item.reason && <span className="reason">{item.reason}</span>}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      <p className="result-count">{shown.length} of {items.length} credentials</p>
    </>
  );
}
