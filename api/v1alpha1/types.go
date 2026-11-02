package v1alpha1

import (
	"errors"
	"fmt"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Well known labels, annotations and condition values.
const (
	// ManagedByLabel marks a Secret written by the controller.
	ManagedByLabel = "rotaseer.io/managed-by"
	// ManagedByValue is the value of ManagedByLabel.
	ManagedByValue = "rotaseer"
	// SyncedVersionsAnnotation holds the provider version ids written to a Secret, as JSON.
	SyncedVersionsAnnotation = "rotaseer.io/synced-versions"
	// ForceSyncAnnotation on a SyncedSecret asks for a sync now. Any new value works.
	ForceSyncAnnotation = "rotaseer.io/force-sync"
	// RestartedAtAnnotation is set on a pod template to restart a workload.
	RestartedAtAnnotation = "rotaseer.io/restarted-at"
	// PendingChangeAnnotation on a managed Secret marks a data change whose
	// status, event or rollout is not done yet. It holds "created" or the
	// RFC3339 time of the change, never a value.
	PendingChangeAnnotation = "rotaseer.io/pending-change"
	// PendingCreated is the PendingChangeAnnotation value for a new Secret.
	PendingCreated = "created"

	// ConditionReady is the only condition type the controller sets.
	ConditionReady = "Ready"

	// SecretSourceKind and ClusterSecretSourceKind are the valid sourceRef kinds.
	SecretSourceKind        = "SecretSource"
	ClusterSecretSourceKind = "ClusterSecretSource"
	SyncedSecretKind        = "SyncedSecret"

	// DefaultRefreshInterval applies when refreshInterval is empty.
	DefaultRefreshInterval = time.Hour
	// MinRefreshInterval is the shortest refresh the controller accepts.
	MinRefreshInterval = 10 * time.Second
	// DefaultVaultMount is the KV v2 mount used when mount is empty.
	DefaultVaultMount = "secret"
	// DefaultVaultAudience is the ServiceAccount token audience for Vault
	// Kubernetes auth. The controller sets it, never the source, so a source
	// author cannot ask for a token the Kubernetes API accepts.
	DefaultVaultAudience = "vault"
)

// ProviderSpec selects exactly one secret store.
type ProviderSpec struct {
	AWS   *AWSProvider   `json:"aws,omitempty"`
	Azure *AzureProvider `json:"azure,omitempty"`
	Vault *VaultProvider `json:"vault,omitempty"`
	GCP   *GCPProvider   `json:"gcp,omitempty"`
	Fake  *FakeProvider  `json:"fake,omitempty"`
}

// AWSProvider reads from AWS Secrets Manager.
type AWSProvider struct {
	Region string  `json:"region"`
	Auth   AWSAuth `json:"auth"`
}

// AWSAuth sets one way to authenticate to AWS.
type AWSAuth struct {
	ServiceAccount *ServiceAccountRef `json:"serviceAccount,omitempty"`
	SecretRef      *AWSSecretRef      `json:"secretRef,omitempty"`
}

// ServiceAccountRef names a Kubernetes ServiceAccount.
type ServiceAccountRef struct {
	Name string `json:"name"`
}

// AWSSecretRef points to a Secret that holds an access key pair.
type AWSSecretRef struct {
	Name               string `json:"name"`
	AccessKeyIDKey     string `json:"accessKeyIDKey"`
	SecretAccessKeyKey string `json:"secretAccessKeyKey"`
}

// AzureProvider reads from Azure Key Vault.
type AzureProvider struct {
	VaultURL string    `json:"vaultURL"`
	Auth     AzureAuth `json:"auth"`
}

// AzureAuth sets one way to authenticate to Azure.
type AzureAuth struct {
	WorkloadIdentity *WorkloadIdentity     `json:"workloadIdentity,omitempty"`
	ClientSecretRef  *AzureClientSecretRef `json:"clientSecretRef,omitempty"`
}

// WorkloadIdentity names the ServiceAccount whose token is exchanged.
type WorkloadIdentity struct {
	ServiceAccount string `json:"serviceAccount"`
}

// AzureClientSecretRef points to a Secret that holds an app registration.
type AzureClientSecretRef struct {
	Name            string `json:"name"`
	TenantIDKey     string `json:"tenantIDKey"`
	ClientIDKey     string `json:"clientIDKey"`
	ClientSecretKey string `json:"clientSecretKey"`
}

// VaultProvider reads from a HashiCorp Vault KV v2 mount.
type VaultProvider struct {
	Server string    `json:"server"`
	Mount  string    `json:"mount,omitempty"`
	Auth   VaultAuth `json:"auth"`
}

// VaultAuth sets one way to authenticate to Vault.
type VaultAuth struct {
	Kubernetes     *VaultKubernetesAuth `json:"kubernetes,omitempty"`
	TokenSecretRef *SecretKeyRef        `json:"tokenSecretRef,omitempty"`
}

// VaultKubernetesAuth uses the Vault Kubernetes auth method.
type VaultKubernetesAuth struct {
	Role           string `json:"role"`
	MountPath      string `json:"mountPath,omitempty"`
	ServiceAccount string `json:"serviceAccount"`
}

// SecretKeyRef points to one key in a Secret.
type SecretKeyRef struct {
	Name string `json:"name"`
	Key  string `json:"key"`
}

// GCPProvider reads from Google Secret Manager.
type GCPProvider struct {
	ProjectID string  `json:"projectID"`
	Auth      GCPAuth `json:"auth"`
}

// GCPAuth sets one way to authenticate to Google Cloud.
type GCPAuth struct {
	WorkloadIdentity     *WorkloadIdentity `json:"workloadIdentity,omitempty"`
	ServiceAccountKeyRef *SecretKeyRef     `json:"serviceAccountKeyRef,omitempty"`
}

// FakeProvider serves fixed data. It is for demos and tests.
type FakeProvider struct {
	Data []FakeEntry `json:"data,omitempty"`
}

// FakeEntry is one version of one key. Several entries with the same key are
// several versions, and the last one is current.
type FakeEntry struct {
	Key     string `json:"key"`
	Value   string `json:"value"`
	Version string `json:"version,omitempty"`
}

// SecretSourceSpec says where secrets come from.
type SecretSourceSpec struct {
	Provider ProviderSpec `json:"provider"`
}

// SecretSourceStatus reports if the provider can be reached.
type SecretSourceStatus struct {
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// SecretSource is a secret store that SyncedSecrets in the same namespace can use.
type SecretSource struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   SecretSourceSpec   `json:"spec"`
	Status SecretSourceStatus `json:"status,omitempty"`
}

// SecretSourceList is a list of SecretSources.
type SecretSourceList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []SecretSource `json:"items"`
}

// ClusterSecretSource is a secret store that SyncedSecrets in any watched
// namespace can use. Its auth Secrets and ServiceAccounts live in the
// controller namespace.
type ClusterSecretSource struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   SecretSourceSpec   `json:"spec"`
	Status SecretSourceStatus `json:"status,omitempty"`
}

// ClusterSecretSourceList is a list of ClusterSecretSources.
type ClusterSecretSourceList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []ClusterSecretSource `json:"items"`
}

// RolloutStrategy says what happens to consumers after a value changes.
type RolloutStrategy string

const (
	// RolloutManual leaves workloads alone.
	RolloutManual RolloutStrategy = "Manual"
	// RolloutAuto restarts workloads in the namespace that read the target Secret.
	RolloutAuto RolloutStrategy = "Auto"
)

// SourceRef points to a SecretSource or a ClusterSecretSource.
type SourceRef struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
}

// TargetSpec names the Kubernetes Secret to write.
type TargetSpec struct {
	Name string `json:"name,omitempty"`
}

// RemoteRef points to one remote value.
type RemoteRef struct {
	Key      string `json:"key"`
	Property string `json:"property,omitempty"`
	Version  string `json:"version,omitempty"`
}

// DataEntry copies one remote value into one Secret key.
type DataEntry struct {
	SecretKey string    `json:"secretKey"`
	RemoteRef RemoteRef `json:"remoteRef"`
}

// DataFromEntry copies every field of a remote JSON object into the Secret.
type DataFromEntry struct {
	Key string `json:"key"`
}

// RolloutSpec sets the rollout strategy.
type RolloutSpec struct {
	Strategy RolloutStrategy `json:"strategy,omitempty"`
}

// SyncedSecretSpec describes the Secret to build.
type SyncedSecretSpec struct {
	SourceRef       SourceRef        `json:"sourceRef"`
	RefreshInterval *metav1.Duration `json:"refreshInterval,omitempty"`
	Target          TargetSpec       `json:"target,omitempty"`
	Data            []DataEntry      `json:"data,omitempty"`
	DataFrom        []DataFromEntry  `json:"dataFrom,omitempty"`
	Rollout         RolloutSpec      `json:"rollout,omitempty"`
}

// SyncedVersion is the provider version id of one remote key. It never holds a value.
type SyncedVersion struct {
	Key      string      `json:"key"`
	Version  string      `json:"version,omitempty"`
	SyncedAt metav1.Time `json:"syncedAt"`
}

// SyncedSecretStatus reports the last sync.
type SyncedSecretStatus struct {
	Conditions         []metav1.Condition `json:"conditions,omitempty"`
	SyncedVersions     []SyncedVersion    `json:"syncedVersions,omitempty"`
	LastSyncTime       *metav1.Time       `json:"lastSyncTime,omitempty"`
	ObservedGeneration int64              `json:"observedGeneration,omitempty"`
	LastChangeTime     *metav1.Time       `json:"lastChangeTime,omitempty"`
	// LastForceSync is the force-sync annotation value that was last handled.
	LastForceSync string `json:"lastForceSync,omitempty"`
}

// SyncedSecret keeps one Kubernetes Secret in sync with remote values.
type SyncedSecret struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   SyncedSecretSpec   `json:"spec"`
	Status SyncedSecretStatus `json:"status,omitempty"`
}

// SyncedSecretList is a list of SyncedSecrets.
type SyncedSecretList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []SyncedSecret `json:"items"`
}

// ProviderName returns the name of the one provider that is set.
func (p ProviderSpec) ProviderName() (string, error) {
	var names []string
	if p.AWS != nil {
		names = append(names, "aws")
	}
	if p.Azure != nil {
		names = append(names, "azure")
	}
	if p.Vault != nil {
		names = append(names, "vault")
	}
	if p.GCP != nil {
		names = append(names, "gcp")
	}
	if p.Fake != nil {
		names = append(names, "fake")
	}
	switch len(names) {
	case 0:
		return "", errors.New("spec.provider must set one provider")
	case 1:
		return names[0], nil
	default:
		return "", fmt.Errorf("spec.provider must set one provider, found %d", len(names))
	}
}

// MountOrDefault returns the KV v2 mount, or "secret" when empty.
func (v VaultProvider) MountOrDefault() string {
	if v.Mount == "" {
		return DefaultVaultMount
	}
	return v.Mount
}

// RefreshIntervalOrDefault returns the refresh interval, with the default for
// an empty value and the minimum for a value that is too small.
func (s SyncedSecretSpec) RefreshIntervalOrDefault() time.Duration {
	if s.RefreshInterval == nil || s.RefreshInterval.Duration == 0 {
		return DefaultRefreshInterval
	}
	if s.RefreshInterval.Duration < MinRefreshInterval {
		return MinRefreshInterval
	}
	return s.RefreshInterval.Duration
}

// StrategyOrDefault returns the rollout strategy, Manual when empty.
func (s SyncedSecretSpec) StrategyOrDefault() RolloutStrategy {
	if s.Rollout.Strategy == "" {
		return RolloutManual
	}
	return s.Rollout.Strategy
}

// TargetName returns the Secret name, the SyncedSecret name when empty.
func (s *SyncedSecret) TargetName() string {
	if s.Spec.Target.Name != "" {
		return s.Spec.Target.Name
	}
	return s.Name
}

// Validate checks what the CRD schema cannot fully check.
func (s SyncedSecretSpec) Validate() error {
	switch s.SourceRef.Kind {
	case SecretSourceKind, ClusterSecretSourceKind:
	default:
		return fmt.Errorf("sourceRef.kind must be %s or %s", SecretSourceKind, ClusterSecretSourceKind)
	}
	if s.SourceRef.Name == "" {
		return errors.New("sourceRef.name is required")
	}
	if len(s.Data) == 0 && len(s.DataFrom) == 0 {
		return errors.New("set data or dataFrom")
	}
	seen := map[string]bool{}
	for i, entry := range s.Data {
		if entry.SecretKey == "" || entry.RemoteRef.Key == "" {
			return fmt.Errorf("data[%d] needs secretKey and remoteRef.key", i)
		}
		if seen[entry.SecretKey] {
			return fmt.Errorf("data[%d] repeats secretKey %q", i, entry.SecretKey)
		}
		seen[entry.SecretKey] = true
	}
	for i, entry := range s.DataFrom {
		if entry.Key == "" {
			return fmt.Errorf("dataFrom[%d] needs key", i)
		}
	}
	if s.RefreshInterval != nil && s.RefreshInterval.Duration != 0 && s.RefreshInterval.Duration < MinRefreshInterval {
		return fmt.Errorf("refreshInterval must be at least %s", MinRefreshInterval)
	}
	switch s.Rollout.Strategy {
	case "", RolloutManual, RolloutAuto:
	default:
		return errors.New("rollout.strategy must be Auto or Manual")
	}
	return nil
}
