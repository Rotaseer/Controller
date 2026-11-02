// Package v1alpha1 holds the rotaseer.io/v1alpha1 API types.
package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

// Group is the API group of every Rotaseer resource.
const Group = "rotaseer.io"

// GroupVersion is the group and version used to register these types.
var GroupVersion = schema.GroupVersion{Group: Group, Version: "v1alpha1"}

var (
	// SchemeBuilder registers the types with a scheme.
	SchemeBuilder = runtime.NewSchemeBuilder(addKnownTypes)
	// AddToScheme adds the types in this group and version to a scheme.
	AddToScheme = SchemeBuilder.AddToScheme
)

func addKnownTypes(scheme *runtime.Scheme) error {
	scheme.AddKnownTypes(GroupVersion,
		&SecretSource{}, &SecretSourceList{},
		&ClusterSecretSource{}, &ClusterSecretSourceList{},
		&SyncedSecret{}, &SyncedSecretList{},
	)
	metav1.AddToGroupVersion(scheme, GroupVersion)
	return nil
}
