import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { DEMO_MODE, fetchCredential, fetchCredentials, fetchSettings } from "./api";
import { CredentialList } from "./CredentialList";
import { CredentialPage } from "./CredentialPage";
import { clampStep, loadFixture } from "./demo";
import { credentialHref, parseRoute, type Route } from "./route";
import { ScopePage } from "./ScopePage";
import { StoryBar } from "./StoryBar";
import type { Credential, CredentialSummary, Fixture, Settings } from "./types";

function useRoute(): Route {
  const [hash, setHash] = useState(window.location.hash);
  useEffect(() => {
    const update = () => setHash(window.location.hash);
    window.addEventListener("hashchange", update);
    return () => window.removeEventListener("hashchange", update);
  }, []);
  return parseRoute(hash);
}

function useLive<T>(load: ((signal: AbortSignal) => Promise<T>) | null, key: string) {
  const [state, setState] = useState<{ key: string; data?: T; error?: string }>({ key });
  useEffect(() => {
    if (!load) return;
    const controller = new AbortController();
    load(controller.signal)
      .then((data) => setState({ key, data }))
      .catch((reason: unknown) => {
        if (reason instanceof DOMException && reason.name === "AbortError") return;
        setState({ key, error: reason instanceof Error ? reason.message : "The API could not be reached." });
      });
    return () => controller.abort();
  }, [key, load === null]);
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
  const detail = useLive<Credential>(fixture || route.page !== "credential" ? null : (signal) => fetchCredential(route.id, signal), routeKey);

  const story = fixture?.story[step];
  const now = story ? new Date(story.at) : new Date();
  const currentSettings = fixture?.settings ?? settings.data;

  let content: ReactNode;
  if (route.page === "list") {
    const items = fixture?.credentials ?? list.data;
    content = items ? <CredentialList items={items} /> : <Status error={list.error} />;
  } else if (route.page === "scope") {
    content = currentSettings ? <ScopePage settings={currentSettings} /> : <Status error={settings.error} />;
  } else {
    const credential = fixture ? fixture.details[route.id] : detail.data;
    const rotation = story && story.credentialId === route.id ? story.rotation : null;
    content = credential
      ? <CredentialPage credential={credential} rotation={rotation} settings={currentSettings} demo={DEMO_MODE} now={now} />
      : <Status error={fixture ? "This credential is not in the demo data." : detail.error} />;
  }

  return (
    <div className="shell">
      <a className="skip-link" href="#content" onClick={(event) => { event.preventDefault(); document.getElementById("content")?.focus(); }}>Skip to content</a>
      <header className="topbar">
        <div className="topbar-inner">
          <a className="brand" href="#/">Rotaseer</a>
          <nav aria-label="Main">
            <a href="#/" aria-current={route.page !== "scope" ? "page" : undefined}>Credentials</a>
            <a href="#/scope" aria-current={route.page === "scope" ? "page" : undefined}>Scope and access</a>
          </nav>
          <p className="posture">{DEMO_MODE ? "Public demo with fictional data" : "Read-only. Never reads secret values."}</p>
        </div>
      </header>
      {fixture && <StoryBar steps={fixture.story} index={step} onChange={changeStep} />}
      <main id="content" tabIndex={-1}>{content}</main>
    </div>
  );
}

function Status({ error }: { error?: string }) {
  if (error) return <div className="error" role="alert"><p><strong>Could not load data.</strong> {error}</p><button className="button" onClick={() => window.location.reload()}>Retry</button></div>;
  return <p className="loading" role="status">Loading</p>;
}
