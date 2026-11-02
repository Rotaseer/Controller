import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import {
  DEMO_MODE, fetchCredential, fetchInventory, fetchSecretDetail, fetchSettings,
  type CredentialDetail, type Inventory, type SecretDetail as SecretDetailData,
} from "./api";
import { CliPage } from "./CliPage";
import { CredentialList } from "./CredentialList";
import { CredentialPage } from "./CredentialPage";
import { clampStep, loadFixture, withStorySecrets, withStoryState } from "./demo";
import rawFixture from "./demo/fixture.json";
import { bindingsOfSecret, findSource } from "./inventory";
import { LogoMark } from "./Logo";
import { OverviewPage } from "./OverviewPage";
import { credentialHref, parseRoute, routeKey, section, type Page, type Route } from "./route";
import { ScopePage } from "./ScopePage";
import { SecretDetail, SecretsPage } from "./SecretsPage";
import { SourceDetail, SourcesPage } from "./SourcesPage";
import { StoryBar } from "./StoryBar";
import type { CliSample, Fixture, Settings } from "./types";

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

const INVENTORY_PAGES: Page[] = ["overview", "sources", "source", "secrets", "credentials"];

export const NAV: Array<{ page: Page; href: string; label: string }> = [
  { page: "overview", href: "#/", label: "Overview" },
  { page: "sources", href: "#/sources", label: "Sources" },
  { page: "secrets", href: "#/secrets", label: "Secrets" },
  { page: "credentials", href: "#/credentials", label: "Credentials" },
  { page: "cli", href: "#/cli", label: "CLI" },
  { page: "scope", href: "#/scope", label: "Scope and access" },
];

// The CLI sample is static, so the live dashboard shows it too.
const CLI_SAMPLE = (rawFixture as unknown as Fixture).cli as CliSample;

export default function App() {
  const route = useRoute();
  const fixture = useMemo<Fixture | null>(() => (DEMO_MODE ? loadFixture() : null), []);
  const [step, setStep] = useState(0);
  const fromStory = useRef(false);

  const key = routeKey(route);
  useEffect(() => {
    if (fromStory.current) {
      fromStory.current = false;
      return;
    }
    window.scrollTo(0, 0);
    document.querySelector<HTMLElement>("main h1")?.focus({ preventScroll: true });
  }, [key]);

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

  const needsInventory = !fixture && INVENTORY_PAGES.includes(route.page);
  const inventory = useLive<Inventory>(needsInventory ? fetchInventory : null, "inventory");
  const settings = useLive<Settings>(fixture ? null : fetchSettings, "settings");
  const detail = useLive<CredentialDetail>(fixture || route.page !== "credential" ? null : (signal) => fetchCredential(route.id, signal), key);
  const secretDetail = useLive<SecretDetailData>(fixture || route.page !== "secret" ? null : (signal) => fetchSecretDetail(route.namespace, route.name, signal), key);

  const story = fixture?.story[step];
  const now = story ? new Date(story.at) : new Date();
  const currentSettings = fixture?.settings ?? settings.data;

  const data: Inventory | undefined = fixture
    ? {
      sources: fixture.sources,
      secrets: withStorySecrets(fixture.secrets, story?.secrets),
      credentials: withStoryState(fixture.credentials, story?.credentialId, story?.rotation?.state),
    }
    : inventory.data;
  const waiting = <Status error={inventory.error} />;

  let content: ReactNode;
  switch (route.page) {
    case "overview":
      content = data ? <OverviewPage {...data} settings={currentSettings} now={now} /> : waiting;
      break;
    case "sources":
      content = data ? <SourcesPage sources={data.sources} /> : waiting;
      break;
    case "source": {
      const source = data && findSource(data.sources, route);
      content = !data ? waiting : source
        ? <SourceDetail source={source} secrets={data.secrets} credentials={data.credentials} now={now} />
        : <Status error="This source is not in the current snapshot." />;
      break;
    }
    case "secrets":
      content = data ? <SecretsPage secrets={data.secrets} filters={route.filters} now={now} /> : waiting;
      break;
    case "secret": {
      let shown: SecretDetailData | undefined;
      if (fixture && data) {
        const secret = data.secrets.find((item) => item.namespace === route.namespace && item.name === route.name);
        if (secret) shown = { secret, sources: data.sources, credentials: data.credentials, found: bindingsOfSecret(Object.values(fixture.details), secret) };
      } else shown = secretDetail.data;
      content = shown
        ? <SecretDetail {...shown} now={now} />
        : <Status error={fixture ? "This SyncedSecret is not in the demo data." : secretDetail.error} />;
      break;
    }
    case "credentials":
      content = data ? <CredentialList items={data.credentials} /> : waiting;
      break;
    case "credential": {
      const credential = fixture ? fixture.details[route.id] : detail.data?.credential;
      const rotation = fixture ? (story && story.credentialId === route.id ? story.rotation : null) : detail.data?.rotation ?? null;
      content = credential
        ? <CredentialPage credential={credential} rotation={rotation} settings={currentSettings} demo={DEMO_MODE} now={now} />
        : <Status error={fixture ? "This credential is not in the demo data." : detail.error} />;
      break;
    }
    case "cli":
      content = <CliPage sample={CLI_SAMPLE} />;
      break;
    case "scope":
      content = currentSettings ? <ScopePage settings={currentSettings} /> : <Status error={settings.error} />;
      break;
  }

  const current = section(route.page);
  const away = !(route.page === "credential" && story && route.id === story.credentialId);
  return (
    <div className="shell">
      <a className="skip-link" href="#content" onClick={(event) => { event.preventDefault(); document.getElementById("content")?.focus(); }}>Skip to content</a>
      <header className="topbar">
        <div className="topbar-inner">
          <a className="brand" href="#/"><LogoMark size={26} /><span>Rotaseer</span></a>
          <nav aria-label="Main">
            {NAV.map((item) => <a key={item.page} href={item.href} aria-current={current === item.page ? "page" : undefined}>{item.label}</a>)}
          </nav>
          <ScopeChip settings={currentSettings} demo={DEMO_MODE} error={settings.error} />
        </div>
      </header>
      {fixture && <StoryBar steps={fixture.story} index={step} onChange={changeStep} away={away} />}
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
    <a className="scope-chip" href="#/scope" aria-label={`Cluster scope: ${label}, ${count} ${count === 1 ? "namespace" : "namespaces"}, no secret values${demo ? ", demo data" : ""}. Open scope and access.`}>
      <span className={`scope-dot scope-${tone}`} aria-hidden="true" />
      <span className="scope-state">{label}</span>
      {settings && <span className="scope-part">{count} {count === 1 ? "namespace" : "namespaces"}</span>}
      <span className="scope-part">No values</span>
      {demo && <span className="scope-demo">Demo data</span>}
    </a>
  );
}

function Status({ error }: { error?: string }) {
  if (error) return <div className="error" role="alert"><p><strong>Could not load data.</strong> {error}</p><button className="button" onClick={() => window.location.reload()}>Retry</button></div>;
  return <p className="loading" role="status">Loading</p>;
}
