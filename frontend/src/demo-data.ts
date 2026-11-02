import type { DashboardData } from "./types";

// Synthetic showcase records only. Do not put credentials or customer data here.
// Relative to page load so the demo never looks stale.
const observedAt = new Date(Date.now() - 20 * 60 * 1000).toISOString();

export const demoDashboard: DashboardData = {
  overview: {
    externalSecretCount: 3,
    workloadCount: 3,
    healthySynchronizations: 2,
    failedSynchronizations: 1,
    unknownSynchronizations: 0,
    workloadsWithRisks: 2,
    findingsBySeverity: { critical: 0, high: 1, medium: 1, low: 1, informational: 0 },
    recentChanges: [
      { id: "change-1", resourceKind: "ExternalSecret", namespace: "payments", name: "postgres-auth", changeType: "Updated", summary: "Synchronization observed", observedAt },
      { id: "change-2", resourceKind: "Deployment", namespace: "checkout", name: "checkout-api", changeType: "Observed", summary: "Secret reference discovered", observedAt },
    ],
    collection: { state: "Healthy", lastAttemptAt: observedAt, lastSuccessAt: observedAt, namespaceCount: 3, namespaces: ["payments", "checkout", "billing"] },
  },
  externalSecrets: {
    count: 3,
    total: 3,
    observedAt,
    items: [
      { namespace: "payments", name: "postgres-auth", targetSecret: "postgres-auth", storeReference: { kind: "ClusterSecretStore", name: "example-vault" }, refreshPolicy: "Periodic", refreshInterval: "1h", syncState: "Healthy", conditions: [{ type: "Ready", status: "True", reason: "SecretSynced" }], refreshTime: observedAt },
      { namespace: "checkout", name: "api-credentials", targetSecret: "api-credentials", storeReference: { kind: "SecretStore", name: "team-store" }, refreshPolicy: "Periodic", refreshInterval: "30m", syncState: "Healthy", conditions: [{ type: "Ready", status: "True", reason: "SecretSynced" }], refreshTime: observedAt },
      { namespace: "billing", name: "partner-credentials", targetSecret: "partner-credentials", storeReference: { kind: "ClusterSecretStore", name: "example-vault" }, refreshPolicy: "Periodic", refreshInterval: "1h", syncState: "Failed", conditions: [{ type: "Ready", status: "False", reason: "SecretSyncedError" }], refreshTime: observedAt },
    ],
  },
  workloads: {
    count: 3,
    total: 3,
    observedAt,
    items: [
      { kind: "Deployment", namespace: "checkout", name: "checkout-api", secretReferences: [{ secretName: "api-credentials", mechanism: "envFrom", containerName: "api" }], lastObservedPodStart: observedAt },
      { kind: "Deployment", namespace: "payments", name: "payments-worker", secretReferences: [{ secretName: "postgres-auth", mechanism: "env", containerName: "worker" }], lastObservedPodStart: observedAt },
      { kind: "StatefulSet", namespace: "billing", name: "invoice-service", secretReferences: [{ secretName: "legacy-billing-auth", mechanism: "volume", volumeName: "partner-config", subPath: true }], lastObservedPodStart: observedAt },
    ],
  },
  findings: {
    count: 3,
    total: 3,
    observedAt,
    items: [
      { id: "demo-finding-1", severity: "high", resourceKind: "ExternalSecret", resourceNamespace: "billing", resourceName: "partner-credentials", title: "ExternalSecret synchronization is failing", description: "The latest observed status reports a failed synchronization. Downstream readiness cannot be inferred from this state.", evidence: ["Ready condition is False", "Reason reported as SecretSyncedError"], recommendation: "Inspect the ExternalSecret status and provider configuration, then confirm the next synchronization succeeds.", confidence: "high", observedAt },
      { id: "demo-finding-2", severity: "medium", resourceKind: "StatefulSet", resourceNamespace: "billing", resourceName: "invoice-service", title: "Workload reference has no matching ExternalSecret", description: "A workload references a Secret name that was not mapped to a discovered ExternalSecret in this namespace.", evidence: ["Reference: legacy-billing-auth", "No matching target found in the demo snapshot"], recommendation: "Confirm whether the Secret is managed outside External Secrets Operator or add the missing ExternalSecret mapping.", confidence: "medium", observedAt },
      { id: "demo-finding-3", severity: "low", resourceKind: "Deployment", resourceNamespace: "payments", resourceName: "payments-worker", title: "Restart behavior needs application-level verification", description: "The workload references a synchronized Secret, but this discovery snapshot cannot prove that the application reloads credential changes.", evidence: ["Secret reference found in a container environment variable", "Application reload behavior is not observable"], recommendation: "Validate the credential refresh path with an application-level health or authentication check.", confidence: "low", observedAt },
    ],
  },
  settings: {
    connectionStatus: "Demo",
    eso: { state: "Supported", groupVersion: "external-secrets.io/v1", externalSecrets: true, secretStores: true, clusterSecretStores: true },
    namespaceCount: 3,
    namespaces: ["payments", "checkout", "billing"],
    supportedResourceTypes: ["ExternalSecrets", "SecretStores", "ClusterSecretStores", "Deployments", "StatefulSets", "DaemonSets", "Jobs", "CronJobs"],
    permissions: { mode: "Read-only", secretObjectsRequested: false, mutationsEnabled: false },
    observedAt,
  },
};
