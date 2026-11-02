import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { DEMO_MODE, fetchCredential, fetchCredentials, fetchSettings, type CredentialDetail } from "./api";
import { CredentialList } from "./CredentialList";
import { CredentialPage } from "./CredentialPage";
import { clampStep, loadFixture, withStoryState } from "./demo";
import { LogoMark } from "./Logo";
import { credentialHref, parseRoute, type Route } from "./route";
import { ScopePage } from "./ScopePage";
import { StoryBar } from "./StoryBar";
import type { CredentialSummary, Fixture, Settings } from "./types";

function useRoute(): Route {
  const [hash, setHash] = useState(window.location.hash);
  useEffect(() => {
    const update = () => setHash(window.location.hash);
    window.addEventListener("hashchange", update);
    return () => window.removeEventListener("hashchange", update);
  }, []);
  return parseRoute(hash);
}

const REFRESH_MS = 30_000;

// Loads data for a key and reloads it on an interval, keeping the last good data meanwhile.
function useLive<T>(load: ((signal: AbortSignal) => Promise<T>) | null, key: string) {
  const [state, setState] = useState<{ key: string; data?: T; error?: string }>({ key });
  const [tick, setTick] = useState(0);
  useEffect(() => {
    if (!load) return;
    const timer = window.setInterval(() => setTick((value) => value + 1), REFRESH_MS);
    return () => window.clearInterval(timer);
  }, [load === null]);
  useEffect(() => {
    if (!load) return;
    const controller = new AbortController();
    load(controller.signal)
      .then((data) => setState({ key, data }))
      .catch((reason: unknown) => {
        if (reason instanceof DOMException && reason.name === "AbortError") return;
        const error = reason instanceof Error ? reason.message : "The API could not be reached.";
        setState((previous) => (previous.key === key && previous.data !== undefined ? previous : { key, error }));
      });
    return () => controller.abort();
  }, [key, tick, load === null]);
  return state.key === key ? state : { key };
}


export default function App() {
  const route = useRoute();
  const fixture = useMemo<Fixture | null>(() => (DEMO_MODE ? loadFixture() : null), []);
  const [step, setStep] = useState(0);
  const fromStory = useRef(false);

  // The demo opens on the story credential.
  useEffect(() => {
    if (fixture && !window.location.hash) window.location.replace(credentialHref(fixture.story[0].credentialId));
  }, [fixture]);

  const routeKey = route.page === "credential" ? route.id : route.page;
  useEffect(() => {
    if (fromStory.current) {
      fromStory.current = false;
      return;
    }
    window.scrollTo(0, 0);
    document.querySelector<HTMLElement>("main h1")?.focus({ preventScroll: true });
  }, [routeKey]);

  const changeStep = (index: number) => {
    if (!fixture) return;
    const next = clampStep(index, fixture.story.length);
    setStep(next);
    const target = credentialHref(fixture.story[next].credentialId);
    if (window.location.hash !== target) {
      fromStory.current = true;
      window.location.hash = target;
    }
  };

  const list = useLive<CredentialSummary[]>(fixture || route.page !== "list" ? null : fetchCredentials, "list");
  const settings = useLive<Settings>(fixture ? null : fetchSettings, "settings");
  const detail = useLive<CredentialDetail>(fixture || route.page !== "credential" ? null : (signal) => fetchCredential(route.id, signal), routeKey);

  const story = fixture?.story[step];
  const now = story ? new Date(story.at) : new Date();
  const currentSettings = fixture?.settings ?? settings.data;

  let content: ReactNode;
  if (route.page === "list") {
    const items = fixture ? withStoryState(fixture.credentials, story?.credentialId, story?.rotation?.state) : list.data;
    content = items ? <CredentialList items={items} /> : <Status error={list.error} />;
  } else if (route.page === "scope") {
    content = currentSettings ? <ScopePage settings={currentSettings} /> : <Status error={settings.error} />;
  } else {
    const credential = fixture ? fixture.details[route.id] : detail.data?.credential;
    const rotation = fixture ? (story && story.credentialId === route.id ? story.rotation : null) : detail.data?.rotation ?? null;
    content = credential
      ? <CredentialPage credential={credential} rotation={rotation} settings={currentSettings} demo={DEMO_MODE} now={now} />
      : <Status error={fixture ? "This credential is not in the demo data." : detail.error} />;
  }

  return (
    <div className="shell">
      <a className="skip-link" href="#content" onClick={(event) => { event.preventDefault(); document.getElementById("content")?.focus(); }}>Skip to content</a>
      <header className="topbar">
        <div className="topbar-inner">
          <a className="brand" href="#/"><LogoMark size={26} /><span>Rotaseer</span></a>
          <nav aria-label="Main">
            <a href="#/" aria-current={route.page !== "scope" ? "page" : undefined}>Credentials</a>
            <a href="#/scope" aria-current={route.page === "scope" ? "page" : undefined}>Scope and access</a>
          </nav>
          <ScopeChip settings={currentSettings} demo={DEMO_MODE} error={settings.error} />
        </div>
      </header>
      {fixture && <StoryBar steps={fixture.story} index={step} onChange={changeStep} />}
      <main id="content" tabIndex={-1}>{content}</main>
    </div>
  );
}

function ScopeChip({ settings, demo, error }: { settings?: Settings; demo: boolean; error?: string }) {
  const state = settings?.connectionStatus ?? "";
  const tone = error ? "failed" : state === "healthy" ? "ok" : state ? "pending" : "idle";
  const label = error ? "Not connected" : !settings ? "Connecting" : state === "healthy" ? "Connected" : state === "degraded" ? "Partial data" : state;
  const count = settings?.namespaces.length ?? 0;
  return (
    <a className="scope-chip" href="#/scope" aria-label={`Cluster scope: ${label}, ${count} ${count === 1 ? "namespace" : "namespaces"}, read-only${demo ? ", demo data" : ""}. Open scope and access.`}>
      <span className={`scope-dot scope-${tone}`} aria-hidden="true" />
      <span className="scope-state">{label}</span>
      {settings && <span className="scope-part">{count} {count === 1 ? "namespace" : "namespaces"}</span>}
      <span className="scope-part">Read-only</span>
      {demo && <span className="scope-demo">Demo data</span>}
    </a>
  );
}

function Status({ error }: { error?: string }) {
  if (error) return <div className="error" role="alert"><p><strong>Could not load data.</strong> {error}</p><button className="button" onClick={() => window.location.reload()}>Retry</button></div>;
  return <p className="loading" role="status">Loading</p>;
}
