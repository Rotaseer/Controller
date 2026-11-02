package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

// Deep copy functions, written by hand. The tests check that copies share no memory.

func copyConditions(in []metav1.Condition) []metav1.Condition {
	if in == nil {
		return nil
	}
	out := make([]metav1.Condition, len(in))
	for i := range in {
		in[i].DeepCopyInto(&out[i])
	}
	return out
}

func ptrCopy[T any](in *T) *T {
	if in == nil {
		return nil
	}
	out := *in
	return &out
}

// DeepCopyInto copies the receiver into out.
func (in *ProviderSpec) DeepCopyInto(out *ProviderSpec) {
	*out = ProviderSpec{}
	if in.AWS != nil {
		out.AWS = &AWSProvider{Region: in.AWS.Region}
		in.AWS.Auth.DeepCopyInto(&out.AWS.Auth)
	}
	if in.Azure != nil {
		out.Azure = &AzureProvider{VaultURL: in.Azure.VaultURL}
		in.Azure.Auth.DeepCopyInto(&out.Azure.Auth)
	}
	if in.Vault != nil {
		out.Vault = &VaultProvider{Server: in.Vault.Server, Mount: in.Vault.Mount}
		in.Vault.Auth.DeepCopyInto(&out.Vault.Auth)
	}
	if in.GCP != nil {
		out.GCP = &GCPProvider{ProjectID: in.GCP.ProjectID}
		in.GCP.Auth.DeepCopyInto(&out.GCP.Auth)
	}
	if in.Fake != nil {
		out.Fake = &FakeProvider{}
		if in.Fake.Data != nil {
			out.Fake.Data = append([]FakeEntry(nil), in.Fake.Data...)
		}
	}
}

// DeepCopy returns a deep copy.
func (in *ProviderSpec) DeepCopy() *ProviderSpec {
	if in == nil {
		return nil
	}
	out := new(ProviderSpec)
	in.DeepCopyInto(out)
	return out
}

// DeepCopyInto copies the receiver into out.
func (in *AWSAuth) DeepCopyInto(out *AWSAuth) {
	out.ServiceAccount = ptrCopy(in.ServiceAccount)
	out.SecretRef = ptrCopy(in.SecretRef)
}

// DeepCopyInto copies the receiver into out.
func (in *AzureAuth) DeepCopyInto(out *AzureAuth) {
	out.WorkloadIdentity = ptrCopy(in.WorkloadIdentity)
	out.ClientSecretRef = ptrCopy(in.ClientSecretRef)
}

// DeepCopyInto copies the receiver into out.
func (in *VaultAuth) DeepCopyInto(out *VaultAuth) {
	out.Kubernetes = ptrCopy(in.Kubernetes)
	out.TokenSecretRef = ptrCopy(in.TokenSecretRef)
}

// DeepCopyInto copies the receiver into out.
func (in *GCPAuth) DeepCopyInto(out *GCPAuth) {
	out.WorkloadIdentity = ptrCopy(in.WorkloadIdentity)
	out.ServiceAccountKeyRef = ptrCopy(in.ServiceAccountKeyRef)
}

// DeepCopyInto copies the receiver into out.
func (in *SecretSourceSpec) DeepCopyInto(out *SecretSourceSpec) {
	in.Provider.DeepCopyInto(&out.Provider)
}

// DeepCopyInto copies the receiver into out.
func (in *SecretSourceStatus) DeepCopyInto(out *SecretSourceStatus) {
	out.Conditions = copyConditions(in.Conditions)
}

// DeepCopyInto copies the receiver into out.
func (in *SecretSource) DeepCopyInto(out *SecretSource) {
	out.TypeMeta = in.TypeMeta
	in.ObjectMeta.DeepCopyInto(&out.ObjectMeta)
	in.Spec.DeepCopyInto(&out.Spec)
	in.Status.DeepCopyInto(&out.Status)
}

// DeepCopy returns a deep copy.
func (in *SecretSource) DeepCopy() *SecretSource {
	if in == nil {
		return nil
	}
	out := new(SecretSource)
	in.DeepCopyInto(out)
	return out
}

// DeepCopyObject implements runtime.Object.
func (in *SecretSource) DeepCopyObject() runtime.Object { return in.DeepCopy() }

// DeepCopyInto copies the receiver into out.
func (in *SecretSourceList) DeepCopyInto(out *SecretSourceList) {
	out.TypeMeta = in.TypeMeta
	in.ListMeta.DeepCopyInto(&out.ListMeta)
	if in.Items == nil {
		out.Items = nil
		return
	}
	out.Items = make([]SecretSource, len(in.Items))
	for i := range in.Items {
		in.Items[i].DeepCopyInto(&out.Items[i])
	}
}

// DeepCopy returns a deep copy.
func (in *SecretSourceList) DeepCopy() *SecretSourceList {
	if in == nil {
		return nil
	}
	out := new(SecretSourceList)
	in.DeepCopyInto(out)
	return out
}

// DeepCopyObject implements runtime.Object.
func (in *SecretSourceList) DeepCopyObject() runtime.Object { return in.DeepCopy() }

// DeepCopyInto copies the receiver into out.
func (in *ClusterSecretSource) DeepCopyInto(out *ClusterSecretSource) {
	out.TypeMeta = in.TypeMeta
	in.ObjectMeta.DeepCopyInto(&out.ObjectMeta)
	in.Spec.DeepCopyInto(&out.Spec)
	in.Status.DeepCopyInto(&out.Status)
}

// DeepCopy returns a deep copy.
func (in *ClusterSecretSource) DeepCopy() *ClusterSecretSource {
	if in == nil {
		return nil
	}
	out := new(ClusterSecretSource)
	in.DeepCopyInto(out)
	return out
}

// DeepCopyObject implements runtime.Object.
func (in *ClusterSecretSource) DeepCopyObject() runtime.Object { return in.DeepCopy() }

// DeepCopyInto copies the receiver into out.
func (in *ClusterSecretSourceList) DeepCopyInto(out *ClusterSecretSourceList) {
	out.TypeMeta = in.TypeMeta
	in.ListMeta.DeepCopyInto(&out.ListMeta)
	if in.Items == nil {
		out.Items = nil
		return
	}
	out.Items = make([]ClusterSecretSource, len(in.Items))
	for i := range in.Items {
		in.Items[i].DeepCopyInto(&out.Items[i])
	}
}

// DeepCopy returns a deep copy.
func (in *ClusterSecretSourceList) DeepCopy() *ClusterSecretSourceList {
	if in == nil {
		return nil
	}
	out := new(ClusterSecretSourceList)
	in.DeepCopyInto(out)
	return out
}

// DeepCopyObject implements runtime.Object.
func (in *ClusterSecretSourceList) DeepCopyObject() runtime.Object { return in.DeepCopy() }

// DeepCopyInto copies the receiver into out.
func (in *SyncedSecretSpec) DeepCopyInto(out *SyncedSecretSpec) {
	*out = *in
	out.RefreshInterval = ptrCopy(in.RefreshInterval)
	if in.Data != nil {
		out.Data = append([]DataEntry(nil), in.Data...)
	}
	if in.DataFrom != nil {
		out.DataFrom = append([]DataFromEntry(nil), in.DataFrom...)
	}
}

// DeepCopyInto copies the receiver into out.
func (in *SyncedSecretStatus) DeepCopyInto(out *SyncedSecretStatus) {
	*out = *in
	out.Conditions = copyConditions(in.Conditions)
	if in.SyncedVersions != nil {
		out.SyncedVersions = make([]SyncedVersion, len(in.SyncedVersions))
		for i := range in.SyncedVersions {
			out.SyncedVersions[i] = in.SyncedVersions[i]
			in.SyncedVersions[i].SyncedAt.DeepCopyInto(&out.SyncedVersions[i].SyncedAt)
		}
	}
	if in.LastSyncTime != nil {
		out.LastSyncTime = in.LastSyncTime.DeepCopy()
	}
	if in.LastChangeTime != nil {
		out.LastChangeTime = in.LastChangeTime.DeepCopy()
	}
}

// DeepCopyInto copies the receiver into out.
func (in *SyncedSecret) DeepCopyInto(out *SyncedSecret) {
	out.TypeMeta = in.TypeMeta
	in.ObjectMeta.DeepCopyInto(&out.ObjectMeta)
	in.Spec.DeepCopyInto(&out.Spec)
	in.Status.DeepCopyInto(&out.Status)
}

// DeepCopy returns a deep copy.
func (in *SyncedSecret) DeepCopy() *SyncedSecret {
	if in == nil {
		return nil
	}
	out := new(SyncedSecret)
	in.DeepCopyInto(out)
	return out
}

// DeepCopyObject implements runtime.Object.
func (in *SyncedSecret) DeepCopyObject() runtime.Object { return in.DeepCopy() }

// DeepCopyInto copies the receiver into out.
func (in *SyncedSecretList) DeepCopyInto(out *SyncedSecretList) {
	out.TypeMeta = in.TypeMeta
	in.ListMeta.DeepCopyInto(&out.ListMeta)
	if in.Items == nil {
		out.Items = nil
		return
	}
	out.Items = make([]SyncedSecret, len(in.Items))
	for i := range in.Items {
		in.Items[i].DeepCopyInto(&out.Items[i])
	}
}

// DeepCopy returns a deep copy.
func (in *SyncedSecretList) DeepCopy() *SyncedSecretList {
	if in == nil {
		return nil
	}
	out := new(SyncedSecretList)
	in.DeepCopyInto(out)
	return out
}

// DeepCopyObject implements runtime.Object.
func (in *SyncedSecretList) DeepCopyObject() runtime.Object { return in.DeepCopy() }
