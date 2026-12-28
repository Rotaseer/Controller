package model

import "time"

type Snapshot struct {
	CollectedAt     time.Time        `json:"collectedAt"`
	Collection      CollectionStatus `json:"collection"`
	ESO             ESOCapability    `json:"eso"`
	ExternalSecrets []ExternalSecret `json:"externalSecrets"`
	Stores          []Store          `json:"stores"`
	Workloads       []Workload       `json:"workloads"`
	Dependencies    []Dependency     `json:"dependencies"`
	Findings        []Finding        `json:"findings"`
	RecentChanges   []RecentChange   `json:"recentChanges"`
	// Parents and producers are kept only to build credentials.
	ClusterExternalSecrets []ClusterExternalSecret `json:"-"`
	PushSecrets            []PushSecret            `json:"-"`
	Credentials            []Credential            `json:"credentials"`
	// Events says how ESO Updated events are seen. Rotations holds the live rotation per credential id.
	Events    EventsStatus        `json:"events"`
	Rotations map[string]Rotation `json:"-"`
	UID       string              `json:"-"`
	// Rotaseer holds the rotaseer.io resources. ESO objects above are the import view.
	Rotaseer      RotaseerCapability `json:"rotaseer"`
	Sources       []Source           `json:"sources"`
	SyncedSecrets []SyncedSecret     `json:"syncedSecrets"`
	// SyncEvents says how Rotaseer Synced events are seen.
	SyncEvents EventsStatus `json:"syncEvents"`
}

// Credential origins.
const (
	OriginRotaseer = "rotaseer"
	OriginESO      = "eso"
)

// RotaseerCapability reports which rotaseer.io resources the API server serves.
type RotaseerCapability struct {
	State                string `json:"state"` // supported | partial | unsupported | unavailable
	GroupVersion         string `json:"groupVersion,omitempty"`
	SecretSources        bool   `json:"secretSources"`
	ClusterSecretSources bool   `json:"clusterSecretSources"`
	SyncedSecrets        bool   `json:"syncedSecrets"`
}

// Source is a SecretSource or ClusterSecretSource. It keeps the provider
// type, its location and the auth method name, never auth material or data.
type Source struct {
	Kind       string      `json:"kind"`
	Namespace  string      `json:"namespace,omitempty"`
	Name       string      `json:"name"`
	Provider   string      `json:"provider"`           // aws | azure | vault | gcp | fake
	Location   string      `json:"location,omitempty"` // region, vault URL, server or project
	Mount      string      `json:"mount,omitempty"`    // Vault KV v2 mount
	AuthMethod string      `json:"authMethod,omitempty"`
	SyncState  string      `json:"syncState"`
	Conditions []Condition `json:"conditions"`
}

// SyncedSecret is the projection of a rotaseer.io SyncedSecret.
type SyncedSecret struct {
	Namespace          string          `json:"namespace"`
	Name               string          `json:"name"`
	TargetSecret       string          `json:"targetSecret"`
	SourceRef          StoreReference  `json:"sourceRef"`
	RefreshInterval    string          `json:"refreshInterval"`
	Rollout            string          `json:"rollout"` // Auto | Manual
	RemoteRefs         []RemoteRef     `json:"remoteRefs"`
	SyncState          string          `json:"syncState"`
	Conditions         []Condition     `json:"conditions"`
	SyncedVersions     []SyncedVersion `json:"syncedVersions"`
	LastSyncTime       *time.Time      `json:"lastSyncTime,omitempty"`
	LastChangeTime     *time.Time      `json:"lastChangeTime,omitempty"`
	Generation         int64           `json:"generation"`
	ObservedGeneration int64           `json:"observedGeneration"`
	ManagedBy          string          `json:"managedBy,omitempty"` // Argo CD | Flux | Helm, from the object labels and annotations
}

// SyncedVersion is the provider version id a SyncedSecret holds for one remote key.
type SyncedVersion struct {
	Key      string     `json:"key"`
	Version  string     `json:"version,omitempty"`
	SyncedAt *time.Time `json:"syncedAt,omitempty"`
}

// EventsStatus reports how Rotaseer reads ESO Updated events.
type EventsStatus struct {
	State   string `json:"state"`   // watching | polling | unavailable | off
	Tracked int    `json:"tracked"` // ExternalSecrets with a known Updated time
}

type CollectionStatus struct {
	State          string     `json:"state"`
	LastAttemptAt  time.Time  `json:"lastAttemptAt"`
	LastSuccessAt  *time.Time `json:"lastSuccessAt,omitempty"`
	ErrorCategory  string     `json:"errorCategory,omitempty"`
	NamespaceCount int        `json:"namespaceCount"`
	Namespaces     []string   `json:"namespaces"`
}

type ESOCapability struct {
	State               string `json:"state"`
	GroupVersion        string `json:"groupVersion,omitempty"`
	ExternalSecrets     bool   `json:"externalSecrets"`
	SecretStores        bool   `json:"secretStores"`
	ClusterSecretStores bool   `json:"clusterSecretStores"`
	// ClusterExternalSecrets and PushSecrets are optional. Missing them does not degrade collection.
	ClusterExternalSecrets bool `json:"clusterExternalSecrets"`
	PushSecrets            bool `json:"pushSecrets"`
}

type Condition struct {
	Type               string     `json:"type"`
	Status             string     `json:"status"`
	Reason             string     `json:"reason,omitempty"`
	LastTransitionTime *time.Time `json:"lastTransitionTime,omitempty"`
}

type StoreReference struct {
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Namespace string `json:"namespace,omitempty"`
}

type ExternalSecret struct {
	Namespace             string         `json:"namespace"`
	Name                  string         `json:"name"`
	TargetSecret          string         `json:"targetSecret"`
	StoreReference        StoreReference `json:"storeReference"`
	RefreshPolicy         string         `json:"refreshPolicy,omitempty"`
	RefreshInterval       string         `json:"refreshInterval,omitempty"`
	SyncState             string         `json:"syncState"`
	Conditions            []Condition    `json:"conditions"`
	RefreshTime           *time.Time     `json:"refreshTime,omitempty"`
	SyncedResourceVersion string         `json:"syncedResourceVersion,omitempty"`
	RemoteRefs            []RemoteRef    `json:"remoteRefs"`
	Parent                *ObjectRef     `json:"parent,omitempty"`
	ManagedBy             string         `json:"managedBy,omitempty"` // Argo CD | Flux | Helm
}

// RemoteRef is one remote key read by an ExternalSecret. It never holds a value.
type RemoteRef struct {
	Source    string          `json:"source"` // data | extract | find
	SecretKey string          `json:"secretKey,omitempty"`
	Key       string          `json:"key"`
	Property  string          `json:"property,omitempty"`
	Version   string          `json:"version,omitempty"`
	Store     *StoreReference `json:"store,omitempty"` // per-entry sourceRef.storeRef
}

type ClusterExternalSecret struct {
	Name                  string   `json:"name"`
	ExternalSecretName    string   `json:"externalSecretName"`
	ProvisionedNamespaces []string `json:"provisionedNamespaces"`
}

type PushSecret struct {
	Namespace    string           `json:"namespace"`
	Name         string           `json:"name"`
	SourceSecret string           `json:"sourceSecret,omitempty"`
	Stores       []StoreReference `json:"stores"`
	RemoteKeys   []string         `json:"remoteKeys"`
}

type Store struct {
	Kind         string      `json:"kind"`
	Namespace    string      `json:"namespace,omitempty"`
	Name         string      `json:"name"`
	SyncState    string      `json:"syncState"`
	Conditions   []Condition `json:"conditions"`
	Capabilities string      `json:"capabilities,omitempty"`
	Provider     string      `json:"provider,omitempty"` // e.g. aws-secretsmanager, vault, fake
	Region       string      `json:"region,omitempty"`
}

type Workload struct {
	Kind                 string            `json:"kind"`
	Namespace            string            `json:"namespace"`
	Name                 string            `json:"name"`
	SecretReferences     []SecretReference `json:"secretReferences"`
	LastObservedPodStart *time.Time        `json:"lastObservedPodStart,omitempty"`
	OldestReadyPodStart  *time.Time        `json:"oldestReadyPodStart,omitempty"`
	RolloutComplete      bool              `json:"rolloutComplete"`
	// Running is true for a Job that still has active pods, or a bare Pod that has not finished.
	Running bool `json:"running,omitempty"`
	// ParentKind is set when a controller owns this workload, for example CronJob for a Job.
	ParentKind      string     `json:"parentKind,omitempty"`
	ReloaderAuto    bool       `json:"reloaderAuto,omitempty"`
	ReloaderSecrets []string   `json:"reloaderSecrets,omitempty"`
	ReloadHint      string     `json:"reloadHint,omitempty"` // rotaseer.io/reload: hot | restart
	VerifyURL       string     `json:"verifyUrl,omitempty"`  // rotaseer.io/verify
	LastReloadedAt  *time.Time `json:"lastReloadedAt,omitempty"`
	// RestartedAt is the rotaseer.io/restarted-at pod template annotation set by the controller.
	RestartedAt *time.Time `json:"restartedAt,omitempty"`
	// Pods are the pods this workload owns, at most MaxPodsPerWorkload, sorted by name.
	Pods []Pod  `json:"pods,omitempty"`
	UID  string `json:"-"`
}

// MaxPodsPerWorkload caps the pods kept per workload so a large DaemonSet does not bloat the snapshot.
const MaxPodsPerWorkload = 50

// Pod is what the dashboard shows for one pod. Names and states only, never the spec or logs.
type Pod struct {
	Name      string     `json:"name"`
	Phase     string     `json:"phase"` // Pending | Running | Succeeded | Failed | Unknown
	Ready     bool       `json:"ready"`
	Reason    string     `json:"reason,omitempty"` // a waiting reason such as CrashLoopBackOff, or Terminating
	Restarts  int32      `json:"restarts"`
	StartedAt *time.Time `json:"startedAt,omitempty"`
}

type SecretReference struct {
	SecretName    string `json:"secretName"`
	Mechanism     string `json:"mechanism"`
	ContainerName string `json:"containerName,omitempty"`
	VolumeName    string `json:"volumeName,omitempty"`
	SubPath       bool   `json:"subPath,omitempty"`
}

type Dependency struct {
	Namespace             string         `json:"namespace"`
	ExternalSecretName    string         `json:"externalSecretName,omitempty"`
	TargetSecretName      string         `json:"targetSecretName"`
	Workloads             []WorkloadLink `json:"workloads"`
	MissingExternalSecret bool           `json:"missingExternalSecret"`
}

type WorkloadLink struct {
	Kind       string            `json:"kind"`
	Namespace  string            `json:"namespace"`
	Name       string            `json:"name"`
	References []SecretReference `json:"references"`
}

type Finding struct {
	ID                string    `json:"id"`
	Severity          string    `json:"severity"`
	ResourceKind      string    `json:"resourceKind"`
	ResourceNamespace string    `json:"resourceNamespace,omitempty"`
	ResourceName      string    `json:"resourceName"`
	Title             string    `json:"title"`
	Description       string    `json:"description"`
	Evidence          []string  `json:"evidence"`
	Recommendation    string    `json:"recommendation"`
	Confidence        string    `json:"confidence"`
	ObservedAt        time.Time `json:"observedAt"`
}

type RecentChange struct {
	ID           string    `json:"id"`
	ResourceKind string    `json:"resourceKind"`
	Namespace    string    `json:"namespace,omitempty"`
	Name         string    `json:"name"`
	ChangeType   string    `json:"changeType"`
	Summary      string    `json:"summary"`
	ObservedAt   time.Time `json:"observedAt"`
}

type Overview struct {
	ExternalSecretCount     int              `json:"externalSecretCount"`
	WorkloadCount           int              `json:"workloadCount"`
	HealthySynchronizations int              `json:"healthySynchronizations"`
	FailedSynchronizations  int              `json:"failedSynchronizations"`
	UnknownSynchronizations int              `json:"unknownSynchronizations"`
	WorkloadsWithRisks      int              `json:"workloadsWithRisks"`
	FindingsBySeverity      map[string]int   `json:"findingsBySeverity"`
	RecentChanges           []RecentChange   `json:"recentChanges"`
	Collection              CollectionStatus `json:"collection"`
}

type ObjectRef struct {
	Kind      string `json:"kind"`
	Namespace string `json:"namespace,omitempty"`
	Name      string `json:"name"`
}

// CredentialKey identifies one remote value in one store.
type CredentialKey struct {
	Provider string `json:"provider"`
	Account  string `json:"account,omitempty"` // filled once AWS is connected
	Region   string `json:"region"`
	// Location is the region, vault URL, Vault server or project of a rotaseer source.
	Location string `json:"location,omitempty"`
	Mount    string `json:"mount,omitempty"` // Vault KV v2 mount
	Key      string `json:"key"`
	StoreRef string `json:"storeRef"` // kind/namespace/name of the source or store
}

// A credential is one remote value in one store, not an ExternalSecret.
type Credential struct {
	ID          string          `json:"id"`
	Key         CredentialKey   `json:"key"`
	DisplayName string          `json:"displayName"`
	Properties  []string        `json:"properties"`
	Remote      *RemoteMetadata `json:"remote,omitempty"`
	Bindings    []Binding       `json:"bindings"`
	Producers   []ProducerRef   `json:"producers"`
	Plan        RotationPlan    `json:"plan"`
	Resolution  string          `json:"resolution"` // resolved | unresolved_find | missing_store
	Origin      string          `json:"origin"`     // rotaseer | eso
}

// RemoteMetadata comes from provider metadata calls, never from values. It stays nil until AWS is connected.
type RemoteMetadata struct {
	ARN              string          `json:"arn"`
	RotationEnabled  bool            `json:"rotationEnabled"`
	LastRotatedDate  *time.Time      `json:"lastRotatedDate,omitempty"`
	LastChangedDate  *time.Time      `json:"lastChangedDate,omitempty"`
	NextRotationDate *time.Time      `json:"nextRotationDate,omitempty"`
	Versions         []RemoteVersion `json:"versions"`
}

type RemoteVersion struct {
	VersionID        string     `json:"versionId"`
	Stages           []string   `json:"stages"`
	CreatedDate      *time.Time `json:"createdDate,omitempty"`
	LastAccessedDate *time.Time `json:"lastAccessedDate,omitempty"` // day resolution only
}

type ProducerRef struct {
	PushSecret   ObjectRef `json:"pushSecret"`
	SourceSecret string    `json:"sourceSecret,omitempty"`
}

// Binding links one SyncedSecret or ExternalSecret to a credential and to the
// workloads that read its target Secret. The externalSecret field holds either
// kind, for compatibility with the first API.
type Binding struct {
	ExternalSecret   ObjectRef  `json:"externalSecret"`
	Parent           *ObjectRef `json:"parent,omitempty"`
	TargetSecret     string     `json:"targetSecret"`
	Source           string     `json:"source"` // data | extract | find
	VersionPin       string     `json:"versionPin,omitempty"`
	RefreshPolicy    string     `json:"refreshPolicy"`
	RefreshInterval  string     `json:"refreshInterval"`
	SyncState        string     `json:"syncState"`
	StoreState       string     `json:"storeState"`
	LastUpdatedEvent *time.Time `json:"lastUpdatedEvent,omitempty"`
	Consumers        []Consumer `json:"consumers"`
	ManagedBy        string     `json:"managedBy,omitempty"` // Argo CD | Flux | Helm, when a GitOps tool owns the bound object
	// The fields below are set for SyncedSecrets only.
	SyncReason      string     `json:"syncReason,omitempty"`      // Ready reason, such as TargetNotOwned
	Rollout         string     `json:"rollout,omitempty"`         // Auto | Manual
	SyncedVersion   string     `json:"syncedVersion,omitempty"`   // provider version the Secret holds
	SyncedAt        *time.Time `json:"syncedAt,omitempty"`        // when that version was first synced
	PreviousVersion string     `json:"previousVersion,omitempty"` // the version before it, when seen
	LastSyncTime    *time.Time `json:"lastSyncTime,omitempty"`
}

type Consumer struct {
	Workload            ObjectRef  `json:"workload"`
	Mode                string     `json:"mode"` // env | envFrom | volume | subPath | imagePull | csi
	Container           string     `json:"container,omitempty"`
	ReloadHint          string     `json:"reloadHint"` // reloader | hot | restart | none
	VerifyURL           string     `json:"verifyUrl,omitempty"`
	OldestReadyPodStart *time.Time `json:"oldestReadyPodStart,omitempty"`
	RolloutComplete     bool       `json:"rolloutComplete"`
	Running             bool       `json:"running,omitempty"`
	Pods                []Pod      `json:"pods,omitempty"`
}

type RotationPlan struct {
	Verdict        string     `json:"verdict"` // SAFE | NEEDS_STEPS | BLOCKED | UNKNOWN
	Reasons        []string   `json:"reasons"`
	Notes          []string   `json:"notes"`
	Steps          []PlanStep `json:"steps"`
	MaxStaleWindow string     `json:"maxStaleWindow"`
}

type PlanStep struct {
	Order     int       `json:"order"`
	Kind      string    `json:"kind"` // fix | rotate_remote | force_sync | restart | wait_propagation | verify | retire
	Target    ObjectRef `json:"target"`
	Command   string    `json:"command"` // shown to a human, never executed
	Reason    string    `json:"reason"`
	Automatic bool      `json:"automatic"` // true when Reloader does it and the human only verifies
}

// Rotation is one observed rotation of a credential and the proof gathered for it.
type Rotation struct {
	ID           string          `json:"id"`
	CredentialID string          `json:"credentialId"`
	T0           time.Time       `json:"t0"`
	NewVersion   string          `json:"newVersion"`
	OldVersion   string          `json:"oldVersion"`
	State        string          `json:"state"` // PENDING_SYNC | SYNCED | CONSUMERS_PENDING | VERIFIED | RETIRE_READY | STALLED
	Bindings     []BindingProof  `json:"bindings"`
	Consumers    []ConsumerProof `json:"consumers"`
	Retire       RetireDecision  `json:"retire"`
	Summary      string          `json:"summary"`
	EvaluatedAt  time.Time       `json:"evaluatedAt"`
}

type BindingProof struct {
	ExternalSecret ObjectRef  `json:"externalSecret"`
	Status         string     `json:"status"` // updated | weak_sync | pending_sync
	UpdatedAt      *time.Time `json:"updatedAt,omitempty"`
	Version        string     `json:"version,omitempty"` // provider version it holds, SyncedSecrets only
}

type ConsumerProof struct {
	Workload   ObjectRef  `json:"workload"`
	Mode       string     `json:"mode"`
	Status     string     `json:"status"` // adopted | pending_sync | pending_restart | pending_propagation | propagated_reload_unproven | failed_check | unknown
	Grade      string     `json:"grade"`  // A | B | C | D
	Evidence   []string   `json:"evidence"`
	AdoptedAt  *time.Time `json:"adoptedAt,omitempty"` // when the consumer took the new value
	ObservedAt time.Time  `json:"observedAt"`          // when this state was seen
}

type RetireDecision struct {
	Recommended            bool       `json:"recommended"`
	Blockers               []string   `json:"blockers"`
	Notes                  []string   `json:"notes"`
	OldVersionLastAccessed *time.Time `json:"oldVersionLastAccessed,omitempty"`
}
