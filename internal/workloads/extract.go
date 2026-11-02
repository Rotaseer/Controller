package workloads

import (
	"sort"

	"github.com/riseagain-digital/credential-rotation-readiness-poc/internal/model"
	corev1 "k8s.io/api/core/v1"
)

type PodSpec = corev1.PodSpec

func Extract(kind, namespace, name, uid string, spec corev1.PodSpec) model.Workload {
	workload := model.Workload{
		Kind:             kind,
		Namespace:        namespace,
		Name:             name,
		UID:              uid,
		SecretReferences: []model.SecretReference{},
	}
	seen := make(map[model.SecretReference]struct{})
	add := func(reference model.SecretReference) {
		if reference.SecretName == "" {
			return
		}
		if _, exists := seen[reference]; exists {
			return
		}
		seen[reference] = struct{}{}
		workload.SecretReferences = append(workload.SecretReferences, reference)
	}

	containers := append([]corev1.Container(nil), spec.Containers...)
	containers = append(containers, spec.InitContainers...)
	for _, container := range containers {
		for _, env := range container.Env {
			if env.ValueFrom != nil && env.ValueFrom.SecretKeyRef != nil {
				add(model.SecretReference{SecretName: env.ValueFrom.SecretKeyRef.Name, Mechanism: "environment", ContainerName: container.Name})
			}
		}
		for _, envFrom := range container.EnvFrom {
			if envFrom.SecretRef != nil {
				add(model.SecretReference{SecretName: envFrom.SecretRef.Name, Mechanism: "environment-from", ContainerName: container.Name})
			}
		}
	}
	for _, reference := range spec.ImagePullSecrets {
		add(model.SecretReference{SecretName: reference.Name, Mechanism: "image-pull"})
	}

	subPathByVolume := make(map[string]bool)
	for _, container := range containers {
		for _, mount := range container.VolumeMounts {
			if mount.SubPath != "" || mount.SubPathExpr != "" {
				subPathByVolume[mount.Name] = true
			}
		}
	}
	for _, volume := range spec.Volumes {
		addVolumeSecret := func(secretName, mechanism string) {
			add(model.SecretReference{
				SecretName: secretName,
				Mechanism:  mechanism,
				VolumeName: volume.Name,
				SubPath:    subPathByVolume[volume.Name],
			})
		}
		if volume.Secret != nil {
			addVolumeSecret(volume.Secret.SecretName, "secret-volume")
		}
		if volume.Projected != nil {
			for _, source := range volume.Projected.Sources {
				if source.Secret != nil {
					addVolumeSecret(source.Secret.Name, "projected-secret-volume")
				}
			}
		}
		if volume.CSI != nil && volume.CSI.NodePublishSecretRef != nil {
			addVolumeSecret(volume.CSI.NodePublishSecretRef.Name, "csi-node-publish-secret")
		}
	}

	sort.Slice(workload.SecretReferences, func(i, j int) bool {
		left, right := workload.SecretReferences[i], workload.SecretReferences[j]
		if left.SecretName != right.SecretName {
			return left.SecretName < right.SecretName
		}
		if left.Mechanism != right.Mechanism {
			return left.Mechanism < right.Mechanism
		}
		if left.ContainerName != right.ContainerName {
			return left.ContainerName < right.ContainerName
		}
		return left.VolumeName < right.VolumeName
	})
	return workload
}
