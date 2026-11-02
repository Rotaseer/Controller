export type Verdict = "SAFE" | "NEEDS_STEPS" | "BLOCKED" | "UNKNOWN";

export interface ObjectRef {
  kind: string;
  namespace?: string;
  name: string;
}

export interface CredentialKey {
  provider: string;
  account?: string;
  region: string;
  key: string;
  storeRef: string;
}

export interface CredentialSummary {
  id: string;
  displayName: string;
  key: CredentialKey;
  resolution: string;
  verdict: Verdict;
  reason?: string;
  maxStaleWindow: string;
  namespaces: string[];
  bindingCount: number;
  consumerCount: number;
  producerCount: number;
  rotationState?: string; // empty when no rotation was seen
}

export interface Consumer {
  workload: ObjectRef;
  mode: string;
  container?: string;
  reloadHint: string;
  verifyUrl?: string;
  oldestReadyPodStart?: string;
  rolloutComplete: boolean;
  running?: boolean;
}

export interface Binding {
  externalSecret: ObjectRef;
  parent?: ObjectRef;
  targetSecret: string;
  source?: string;
  versionPin?: string;
  refreshPolicy: string;
  refreshInterval: string;
  syncState: string;
  storeState?: string;
  lastUpdatedEvent?: string;
  consumers: Consumer[];
}

export interface PlanStep {
  order: number;
  kind: string;
  target: ObjectRef;
  command: string;
  reason: string;
  automatic: boolean;
}

export interface RotationPlan {
  verdict: Verdict;
  reasons: string[];
  notes?: string[];
  steps: PlanStep[];
  maxStaleWindow: string;
}

export interface Credential {
  id: string;
  key: CredentialKey;
  displayName: string;
  properties: string[];
  bindings: Binding[];
  producers: ObjectRef[];
  plan: RotationPlan;
  resolution: string;
}

export interface ConsumerProof {
  workload: ObjectRef;
  mode: string;
  status: string;
  grade: "A" | "B" | "C" | "D";
  evidence: string[];
  adoptedAt?: string;
  observedAt: string;
}

export interface Rotation {
  id: string;
  credentialId: string;
  t0: string;
  newVersion: string;
  oldVersion: string;
  state: string;
  bindings: Array<{ externalSecret: ObjectRef; status: string; updatedAt?: string }>;
  consumers: ConsumerProof[];
  retire: { recommended: boolean; blockers: string[]; notes?: string[]; oldVersionLastAccessed?: string };
  summary: string;
  evaluatedAt: string;
}

export interface Settings {
  connectionStatus: string;
  eso: { state: string; groupVersion?: string; [resource: string]: unknown };
  namespaces: string[];
  supportedResourceTypes: string[];
  permissions: { mode: string; secretObjectsRequested: boolean; mutationsEnabled: boolean };
  aws?: { connected: boolean; message: string };
  eventsWatch?: { enabled: boolean; state?: string; message: string };
  verification?: { enabled: boolean; message: string; soak?: string };
  capabilities?: { credentialInventory?: boolean; rotationPlans?: boolean; liveVerification?: boolean };
  persistence?: { mode: string; path: string };
  observedAt?: string;
}

export interface StoryStep {
  id: string;
  title: string;
  summary: string;
  at: string;
  credentialId: string;
  rotation: Rotation | null;
}

export interface Fixture {
  credentials: CredentialSummary[];
  details: Record<string, Credential>;
  settings: Settings;
  story: StoryStep[];
}
