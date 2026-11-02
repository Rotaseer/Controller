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
	UID             string           `json:"-"`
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
}

type Store struct {
	Kind         string      `json:"kind"`
	Namespace    string      `json:"namespace,omitempty"`
	Name         string      `json:"name"`
	SyncState    string      `json:"syncState"`
	Conditions   []Condition `json:"conditions"`
	Capabilities string      `json:"capabilities,omitempty"`
}

type Workload struct {
	Kind                 string            `json:"kind"`
	Namespace            string            `json:"namespace"`
	Name                 string            `json:"name"`
	SecretReferences     []SecretReference `json:"secretReferences"`
	LastObservedPodStart *time.Time        `json:"lastObservedPodStart,omitempty"`
	UID                  string            `json:"-"`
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
