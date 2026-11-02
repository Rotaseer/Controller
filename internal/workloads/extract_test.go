package workloads

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/riseagain-digital/rotaseer/internal/model"
	corev1 "k8s.io/api/core/v1"
)

func TestExtractSecretReferenceMechanismsAndIgnoresLiteralValues(t *testing.T) {
	const sensitiveMarker = "never-return-this-inline-value"
	spec := corev1.PodSpec{
		Containers: []corev1.Container{{
			Name: "app",
			Env: []corev1.EnvVar{
				{Name: "TOKEN", Value: sensitiveMarker},
				{Name: "PASSWORD", ValueFrom: &corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: "db-auth"}, Key: "password"}}},
			},
			EnvFrom:      []corev1.EnvFromSource{{SecretRef: &corev1.SecretEnvSource{LocalObjectReference: corev1.LocalObjectReference{Name: "feature-flags"}}}},
			VolumeMounts: []corev1.VolumeMount{{Name: "credentials", MountPath: "/run/credentials", SubPathExpr: "current"}},
		}},
		InitContainers: []corev1.Container{{
			Name: "init",
			Env:  []corev1.EnvVar{{Name: "BOOTSTRAP", ValueFrom: &corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: "bootstrap"}, Key: "token"}}}},
		}},
		ImagePullSecrets: []corev1.LocalObjectReference{{Name: "registry-auth"}},
		Volumes: []corev1.Volume{
			{Name: "credentials", VolumeSource: corev1.VolumeSource{Secret: &corev1.SecretVolumeSource{SecretName: "db-auth"}}},
			{Name: "projected", VolumeSource: corev1.VolumeSource{Projected: &corev1.ProjectedVolumeSource{Sources: []corev1.VolumeProjection{{Secret: &corev1.SecretProjection{LocalObjectReference: corev1.LocalObjectReference{Name: "tls-cert"}}}}}}},
			{Name: "csi", VolumeSource: corev1.VolumeSource{CSI: &corev1.CSIVolumeSource{NodePublishSecretRef: &corev1.LocalObjectReference{Name: "csi-auth"}}}},
		},
	}
	workload := Extract("Deployment", "payments", "checkout", "", spec)

	expected := map[string]bool{
		"db-auth|environment|false":              false,
		"feature-flags|environment-from|false":   false,
		"bootstrap|environment|false":            false,
		"db-auth|secret-volume|true":             false,
		"tls-cert|projected-secret-volume|false": false,
		"csi-auth|csi-node-publish-secret|false": false,
		"registry-auth|image-pull|false":         false,
	}
	for _, reference := range workload.SecretReferences {
		key := reference.SecretName + "|" + reference.Mechanism + "|" + map[bool]string{true: "true", false: "false"}[reference.SubPath]
		if _, ok := expected[key]; ok {
			expected[key] = true
		}
	}
	for key, found := range expected {
		if !found {
			t.Errorf("missing expected reference %q in %#v", key, workload.SecretReferences)
		}
	}
	encoded, err := json.Marshal(workload)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), sensitiveMarker) {
		t.Fatal("inline environment value was copied into the normalized workload")
	}
}

func TestExtractDeduplicatesDuplicateReferences(t *testing.T) {
	spec := corev1.PodSpec{Containers: []corev1.Container{
		{Name: "a", EnvFrom: []corev1.EnvFromSource{{SecretRef: &corev1.SecretEnvSource{LocalObjectReference: corev1.LocalObjectReference{Name: "shared"}}}}},
		{Name: "b", EnvFrom: []corev1.EnvFromSource{{SecretRef: &corev1.SecretEnvSource{LocalObjectReference: corev1.LocalObjectReference{Name: "shared"}}}}},
	}}
	workload := Extract("Job", "default", "task", "", spec)
	if len(workload.SecretReferences) != 2 {
		t.Fatalf("expected one reference per container, got %d", len(workload.SecretReferences))
	}
}

func TestExtractVolumeSubPathOnlyAppliesToMountedVolume(t *testing.T) {
	spec := corev1.PodSpec{
		Containers: []corev1.Container{{Name: "app", VolumeMounts: []corev1.VolumeMount{{Name: "mounted", MountPath: "/key", SubPath: "key"}}}},
		Volumes: []corev1.Volume{
			{Name: "mounted", VolumeSource: corev1.VolumeSource{Secret: &corev1.SecretVolumeSource{SecretName: "mounted-secret"}}},
			{Name: "unmounted", VolumeSource: corev1.VolumeSource{Secret: &corev1.SecretVolumeSource{SecretName: "unmounted-secret"}}},
		},
	}
	workload := Extract("StatefulSet", "default", "db", "", spec)
	for _, reference := range workload.SecretReferences {
		if reference.SecretName == "mounted-secret" && !reference.SubPath {
			t.Fatal("expected subPath evidence for mounted volume")
		}
		if reference.SecretName == "unmounted-secret" && reference.SubPath {
			t.Fatal("unmounted volume must not be marked subPath")
		}
	}
}

func TestApplyAnnotationsReadsTheRotaseerRestartTime(t *testing.T) {
	var workload model.Workload
	ApplyAnnotations(&workload, nil, map[string]string{"rotaseer.io/restarted-at": "2026-11-02T10:00:41Z"})
	if workload.RestartedAt == nil || !workload.RestartedAt.Equal(time.Date(2026, 11, 2, 10, 0, 41, 0, time.UTC)) {
		t.Fatalf("restart time not read: %v", workload.RestartedAt)
	}
	ApplyAnnotations(&workload, nil, map[string]string{"rotaseer.io/restarted-at": "yesterday"})
	if workload.RestartedAt != nil {
		t.Fatal("a bad restart time must be ignored")
	}
}
