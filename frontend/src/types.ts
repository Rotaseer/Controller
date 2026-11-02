export type Verdict = "SAFE" | "NEEDS_STEPS" | "BLOCKED" | "UNKNOWN";
export type Origin = "rotaseer" | "eso";
export type Ready = "True" | "False" | "Unknown";

export interface ObjectRef {
  kind: string;
  namespace?: string;
  name: string;
}

export interface CredentialKey {
  provider: string;
  account?: string;
  region: string;
  location?: string;
  mount?: string;
  key: string;
  storeRef: string;
}

export interface CredentialSummary {
  id: string;
  displayName: string;
  origin?: Origin;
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

// One SyncedSecret, or one ExternalSecret imported from ESO, that reads the credential.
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
  syncReason?: string;
  rollout?: string;
  syncedVersion?: string;
  syncedAt?: string;
  previousVersion?: string;
  lastSyncTime?: string;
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
  origin?: Origin;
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
  bindings: Array<{ externalSecret: ObjectRef; status: string; updatedAt?: string; version?: string }>;
  consumers: ConsumerProof[];
  retire: { recommended: boolean; blockers: string[]; notes?: string[]; oldVersionLastAccessed?: string };
  summary: string;
  evaluatedAt: string;
}

export interface SourceSummary {
  kind: string; // SecretSource | ClusterSecretSource
  namespace?: string;
  name: string;
  provider: string; // aws | azure | vault | gcp | fake
  location?: string;
  mount?: string;
  authMethod?: string;
  ready: Ready | string;
  reason?: string;
  syncedSecretCount: number;
}

export interface SyncedVersion {
  key: string;
  version: string;
  syncedAt?: string;
}

export interface SecretSummary {
  namespace: string;
  name: string;
  source: ObjectRef;
  sourceProvider: string;
  target: string;
  keyCount: number;
  dataFromCount: number;
  remoteKeys: string[];
  refreshInterval: string;
  rollout: string; // Auto | Manual
  ready: Ready | string;
  reason?: string;
  lastSyncTime?: string;
  lastChangeTime?: string;
  syncedVersions: SyncedVersion[];
}

interface WatchStatus {
  enabled: boolean;
  state?: string;
  message: string;
}

export interface Settings {
  connectionStatus: string;
  eso: { state: string; groupVersion?: string; [resource: string]: unknown };
  rotaseer?: { state: string; groupVersion?: string; [resource: string]: unknown };
  namespaces: string[];
  supportedResourceTypes: string[];
  permissions: { mode: string; secretObjectsRequested: boolean; mutationsEnabled: boolean };
  aws?: { connected: boolean; message: string };
  eventsWatch?: WatchStatus;
  syncEventsWatch?: WatchStatus;
  verification?: { enabled: boolean; message: string; soak?: string };
  capabilities?: Record<string, boolean | undefined>;
  persistence?: { mode: string; path: string };
  observedAt?: string;
}

export interface StoryStep {
  id: string;
  title: string;
  summary: string;
  at: string;
  credentialId: string;
  command?: string;
  rotation: Rotation | null;
  secrets?: SecretSummary[];
}

export interface CliSample {
  identity: string;
  recipient: string;
  file: string;
  plain: string;
  encryptCommand: string;
  encrypted: string;
  decryptCommand: string;
  decrypted: string;
  convert: { command: string; input: string; output: string; issues: string[] };
}

export interface Fixture {
  credentials: CredentialSummary[];
  details: Record<string, Credential>;
  sources: SourceSummary[];
  secrets: SecretSummary[];
  settings: Settings;
  story: StoryStep[];
  cli: CliSample;
}
