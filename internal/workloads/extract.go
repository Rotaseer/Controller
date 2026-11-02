package workloads

import (
	"encoding/json"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/riseagain-digital/rotaseer/internal/model"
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

const (
	reloaderAuto          = "reloader.stakater.com/auto"
	reloaderSecretAuto    = "secret.reloader.stakater.com/auto"
	reloaderSecretReload  = "secret.reloader.stakater.com/reload"
	reloaderLastReloaded  = "reloader.stakater.com/last-reloaded-from"
	reloadHintAnnotation  = "rotaseer.io/reload"
	verifyAnnotation      = "rotaseer.io/verify"
	restartedAtAnnotation = "rotaseer.io/restarted-at"
)

// ApplyAnnotations reads reload and verify hints from the workload and its pod template.
func ApplyAnnotations(workload *model.Workload, objectAnnotations, templateAnnotations map[string]string) {
	lookup := func(key string) string {
		if value, ok := objectAnnotations[key]; ok {
			return value
		}
		return templateAnnotations[key]
	}
	workload.ReloaderAuto = strings.EqualFold(lookup(reloaderAuto), "true") || strings.EqualFold(lookup(reloaderSecretAuto), "true")
	for _, name := range strings.Split(lookup(reloaderSecretReload), ",") {
		if name = strings.TrimSpace(name); name != "" {
			workload.ReloaderSecrets = append(workload.ReloaderSecrets, name)
		}
	}
	switch hint := strings.ToLower(strings.TrimSpace(lookup(reloadHintAnnotation))); hint {
	case "hot", "restart":
		workload.ReloadHint = hint
	}
	workload.VerifyURL = verifyURL(lookup(verifyAnnotation))
	workload.LastReloadedAt = lastReloadedAt(templateAnnotations[reloaderLastReloaded])
	workload.RestartedAt = restartedAt(templateAnnotations[restartedAtAnnotation])
}

// restartedAt reads the time the Rotaseer controller set on the pod template.
func restartedAt(raw string) *time.Time {
	at, err := time.Parse(time.RFC3339, strings.TrimSpace(raw))
	if err != nil {
		return nil
	}
	at = at.UTC()
	return &at
}

func verifyURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > 200 {
		return ""
	}
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil {
		return ""
	}
	return parsed.String()
}

// lastReloadedAt reads only the timestamp from the Reloader annotation. The hash it carries is ignored.
func lastReloadedAt(raw string) *time.Time {
	if raw == "" {
		return nil
	}
	var value struct {
		ObservedAt json.RawMessage `json:"observedAt"`
	}
	if err := json.Unmarshal([]byte(raw), &value); err != nil || len(value.ObservedAt) == 0 {
		return nil
	}
	var seconds int64
	if err := json.Unmarshal(value.ObservedAt, &seconds); err == nil && seconds > 0 {
		at := time.Unix(seconds, 0).UTC()
		return &at
	}
	var text string
	if err := json.Unmarshal(value.ObservedAt, &text); err == nil {
		if at, err := time.Parse(time.RFC3339, text); err == nil {
			at = at.UTC()
			return &at
		}
	}
	return nil
}
