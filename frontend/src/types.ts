export type CollectionStatus = {
  state: string;
  lastAttemptAt?: string;
  lastSuccessAt?: string;
  errorCategory?: string;
  namespaceCount: number;
  namespaces: string[];
};

export type ESOCapability = {
  state: string;
  groupVersion?: string;
  externalSecrets: boolean;
  secretStores: boolean;
  clusterSecretStores: boolean;
};

export type SecretReference = {
  secretName: string;
  mechanism: string;
  containerName?: string;
  volumeName?: string;
  subPath?: boolean;
};

export type ExternalSecret = {
  namespace: string;
  name: string;
  targetSecret: string;
  storeReference: { kind: string; name: string; namespace?: string };
  refreshPolicy?: string;
  refreshInterval?: string;
  syncState: string;
  conditions: Array<{ type: string; status: string; reason?: string; lastTransitionTime?: string }>;
  refreshTime?: string;
};

export type Workload = {
  kind: string;
  namespace: string;
  name: string;
  secretReferences: SecretReference[];
  lastObservedPodStart?: string;
};

export type Finding = {
  id: string;
  severity: string;
  resourceKind: string;
  resourceNamespace?: string;
  resourceName: string;
  title: string;
  description: string;
  evidence: string[];
  recommendation: string;
  confidence: string;
  observedAt: string;
};

export type RecentChange = {
  id: string;
  resourceKind: string;
  namespace?: string;
  name: string;
  changeType: string;
  summary: string;
  observedAt: string;
};

export type Overview = {
  externalSecretCount: number;
  workloadCount: number;
  healthySynchronizations: number;
  failedSynchronizations: number;
  unknownSynchronizations: number;
  workloadsWithRisks: number;
  findingsBySeverity: Record<string, number>;
  recentChanges: RecentChange[];
  collection: CollectionStatus;
};

export type Settings = {
  connectionStatus: string;
  eso: ESOCapability;
  namespaceCount: number;
  namespaces: string[];
  supportedResourceTypes: string[];
  permissions: { mode: string; secretObjectsRequested: boolean; mutationsEnabled: boolean };
  observedAt: string;
};

export type ListResponse<T> = {
  items: T[];
  count: number;
  total: number;
  observedAt: string;
};

export type DashboardData = {
  overview: Overview;
  externalSecrets: ListResponse<ExternalSecret>;
  workloads: ListResponse<Workload>;
  findings: ListResponse<Finding>;
  settings: Settings;
};
