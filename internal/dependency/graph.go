package dependency

import (
	"sort"

	"github.com/riseagain-digital/credential-rotation-readiness-poc/internal/model"
)

func Build(externalSecrets []model.ExternalSecret, workloads []model.Workload) []model.Dependency {
	workloadsByTarget := make(map[string][]model.Workload)
	for _, workload := range workloads {
		seenTargets := make(map[string]struct{})
		for _, reference := range workload.SecretReferences {
			key := targetKey(workload.Namespace, reference.SecretName)
			if _, exists := seenTargets[key]; exists {
				continue
			}
			seenTargets[key] = struct{}{}
			workloadsByTarget[key] = append(workloadsByTarget[key], workload)
		}
	}

	knownTargets := make(map[string]struct{})
	dependencies := make([]model.Dependency, 0, len(externalSecrets))
	for _, externalSecret := range externalSecrets {
		key := targetKey(externalSecret.Namespace, externalSecret.TargetSecret)
		knownTargets[key] = struct{}{}
		dependencies = append(dependencies, model.Dependency{
			Namespace:          externalSecret.Namespace,
			ExternalSecretName: externalSecret.Name,
			TargetSecretName:   externalSecret.TargetSecret,
			Workloads:          workloadLinks(workloadsByTarget[key], externalSecret.TargetSecret),
		})
	}

	orphanTargets := make(map[string]struct{})
	for _, workload := range workloads {
		for _, reference := range workload.SecretReferences {
			key := targetKey(workload.Namespace, reference.SecretName)
			if _, exists := knownTargets[key]; exists {
				continue
			}
			orphanTargets[key] = struct{}{}
		}
	}
	for key := range orphanTargets {
		namespace, secretName := splitKey(key)
		dependencies = append(dependencies, model.Dependency{
			Namespace:             namespace,
			TargetSecretName:      secretName,
			Workloads:             workloadLinks(workloadsByTarget[key], secretName),
			MissingExternalSecret: true,
		})
	}

	sort.Slice(dependencies, func(i, j int) bool {
		left, right := dependencies[i], dependencies[j]
		if left.Namespace != right.Namespace {
			return left.Namespace < right.Namespace
		}
		if left.TargetSecretName != right.TargetSecretName {
			return left.TargetSecretName < right.TargetSecretName
		}
		return left.ExternalSecretName < right.ExternalSecretName
	})
	return dependencies
}

func workloadLinks(workloads []model.Workload, secretName string) []model.WorkloadLink {
	byIdentity := make(map[string]model.WorkloadLink)
	for _, workload := range workloads {
		key := workload.Kind + "/" + workload.Namespace + "/" + workload.Name
		link := byIdentity[key]
		link.Kind, link.Namespace, link.Name = workload.Kind, workload.Namespace, workload.Name
		for _, reference := range workload.SecretReferences {
			if reference.SecretName == secretName {
				link.References = append(link.References, reference)
			}
		}
		byIdentity[key] = link
	}
	links := make([]model.WorkloadLink, 0, len(byIdentity))
	for _, link := range byIdentity {
		links = append(links, link)
	}
	sort.Slice(links, func(i, j int) bool {
		if links[i].Kind == links[j].Kind {
			return links[i].Name < links[j].Name
		}
		return links[i].Kind < links[j].Kind
	})
	return links
}

func targetKey(namespace, secretName string) string { return namespace + "/" + secretName }

func splitKey(key string) (string, string) {
	for i := range key {
		if key[i] == '/' {
			return key[:i], key[i+1:]
		}
	}
	return "", key
}
