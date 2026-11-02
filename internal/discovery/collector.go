package discovery

import (
	"context"
	"errors"
	"sort"
	"time"

	"github.com/riseagain-digital/credential-rotation-readiness-poc/internal/analyzer"
	"github.com/riseagain-digital/credential-rotation-readiness-poc/internal/dependency"
	"github.com/riseagain-digital/credential-rotation-readiness-poc/internal/model"
	appworkloads "github.com/riseagain-digital/credential-rotation-readiness-poc/internal/workloads"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
)

const esoGroupVersion = "external-secrets.io/v1"

var (
	externalSecretsGVR = schema.GroupVersionResource{Group: "external-secrets.io", Version: "v1", Resource: "externalsecrets"}
	secretStoresGVR    = schema.GroupVersionResource{Group: "external-secrets.io", Version: "v1", Resource: "secretstores"}
	clusterStoresGVR   = schema.GroupVersionResource{Group: "external-secrets.io", Version: "v1", Resource: "clustersecretstores"}
)

type Collector struct {
	clients    Clients
	namespaces []string
	now        func() time.Time
}

func NewCollector(clients Clients, namespaces []string) *Collector {
	copyNamespaces := append([]string(nil), namespaces...)
	sort.Strings(copyNamespaces)
	return &Collector{clients: clients, namespaces: copyNamespaces, now: func() time.Time { return time.Now().UTC() }}
}

func (c *Collector) Collect(ctx context.Context) (model.Snapshot, error) {
	started := c.now()
	snapshot := model.Snapshot{
		CollectedAt: started,
		Collection: model.CollectionStatus{
			State:          "healthy",
			LastAttemptAt:  started,
			LastSuccessAt:  &started,
			NamespaceCount: len(c.namespaces),
			Namespaces:     append([]string(nil), c.namespaces...),
		},
		ExternalSecrets: []model.ExternalSecret{},
		Stores:          []model.Store{},
		Workloads:       []model.Workload{},
		Dependencies:    []model.Dependency{},
		Findings:        []model.Finding{},
		RecentChanges:   []model.RecentChange{},
	}

	apiResources, apiErr := c.clients.Discovery.ServerResourcesForGroupVersion(esoGroupVersion)
	if apiErr != nil {
		if apierrors.IsNotFound(apiErr) {
			snapshot.ESO = model.ESOCapability{State: "unsupported", GroupVersion: esoGroupVersion}
		} else {
			snapshot.ESO = model.ESOCapability{State: "unavailable", GroupVersion: esoGroupVersion}
		}
		snapshot.Collection.State = "degraded"
	} else {
		snapshot.ESO = model.ESOCapability{
			State:               "supported",
			GroupVersion:        esoGroupVersion,
			ExternalSecrets:     hasAPIResource(apiResources.APIResources, "externalsecrets"),
			SecretStores:        hasAPIResource(apiResources.APIResources, "secretstores"),
			ClusterSecretStores: hasAPIResource(apiResources.APIResources, "clustersecretstores"),
		}
		if !snapshot.ESO.ExternalSecrets || !snapshot.ESO.SecretStores || !snapshot.ESO.ClusterSecretStores {
			snapshot.ESO.State = "partial"
			snapshot.Collection.State = "degraded"
		}
	}

	for _, namespace := range c.namespaces {
		if err := ctx.Err(); err != nil {
			return model.Snapshot{}, &CollectionError{Resource: "collection", Category: classifyError(err), cause: err}
		}
		if snapshot.ESO.ExternalSecrets {
			items, err := c.clients.Dynamic.Resource(externalSecretsGVR).Namespace(namespace).List(ctx, metav1.ListOptions{})
			if err != nil {
				return model.Snapshot{}, collectionError("externalsecrets", namespace, err)
			}
			for i := range items.Items {
				snapshot.ExternalSecrets = append(snapshot.ExternalSecrets, externalSecretFrom(items.Items[i].Object))
			}
		}
		if snapshot.ESO.SecretStores {
			items, err := c.clients.Dynamic.Resource(secretStoresGVR).Namespace(namespace).List(ctx, metav1.ListOptions{})
			if err != nil {
				return model.Snapshot{}, collectionError("secretstores", namespace, err)
			}
			for i := range items.Items {
				snapshot.Stores = append(snapshot.Stores, storeFrom("SecretStore", namespace, items.Items[i].Object))
			}
		}

		workloads, err := c.collectWorkloads(ctx, namespace)
		if err != nil {
			return model.Snapshot{}, err
		}
		snapshot.Workloads = append(snapshot.Workloads, workloads...)
	}

	if snapshot.ESO.ClusterSecretStores {
		items, err := c.clients.Dynamic.Resource(clusterStoresGVR).List(ctx, metav1.ListOptions{})
		if err != nil {
			return model.Snapshot{}, collectionError("clustersecretstores", "", err)
		}
		for i := range items.Items {
			snapshot.Stores = append(snapshot.Stores, storeFrom("ClusterSecretStore", "", items.Items[i].Object))
		}
	}

	sort.Slice(snapshot.ExternalSecrets, func(i, j int) bool {
		if snapshot.ExternalSecrets[i].Namespace == snapshot.ExternalSecrets[j].Namespace {
			return snapshot.ExternalSecrets[i].Name < snapshot.ExternalSecrets[j].Name
		}
		return snapshot.ExternalSecrets[i].Namespace < snapshot.ExternalSecrets[j].Namespace
	})
	sort.Slice(snapshot.Stores, func(i, j int) bool {
		if snapshot.Stores[i].Namespace == snapshot.Stores[j].Namespace {
			if snapshot.Stores[i].Kind == snapshot.Stores[j].Kind {
				return snapshot.Stores[i].Name < snapshot.Stores[j].Name
			}
			return snapshot.Stores[i].Kind < snapshot.Stores[j].Kind
		}
		return snapshot.Stores[i].Namespace < snapshot.Stores[j].Namespace
	})
	sort.Slice(snapshot.Workloads, func(i, j int) bool {
		if snapshot.Workloads[i].Namespace == snapshot.Workloads[j].Namespace {
			if snapshot.Workloads[i].Kind == snapshot.Workloads[j].Kind {
				return snapshot.Workloads[i].Name < snapshot.Workloads[j].Name
			}
			return snapshot.Workloads[i].Kind < snapshot.Workloads[j].Kind
		}
		return snapshot.Workloads[i].Namespace < snapshot.Workloads[j].Namespace
	})

	snapshot.Dependencies = dependency.Build(snapshot.ExternalSecrets, snapshot.Workloads)
	snapshot.Findings = analyzer.Analyze(snapshot.ExternalSecrets, snapshot.Stores, snapshot.Workloads, snapshot.Dependencies, snapshot.CollectedAt)
	return snapshot, nil
}

func (c *Collector) collectWorkloads(ctx context.Context, namespace string) ([]model.Workload, error) {
	var result []model.Workload
	ownerUIDToIndex := make(map[types.UID]int)
	secondaryOwner := make(map[types.UID]types.UID)
	register := func(kind, name string, uid types.UID, spec appworkloads.PodSpec) {
		workload := appworkloads.Extract(kind, namespace, name, string(uid), spec)
		result = append(result, workload)
		if uid != "" {
			ownerUIDToIndex[uid] = len(result) - 1
		}
	}

	deployments, err := c.clients.Kubernetes.AppsV1().Deployments(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, collectionError("deployments", namespace, err)
	}
	for i := range deployments.Items {
		item := &deployments.Items[i]
		register("Deployment", item.Name, item.UID, item.Spec.Template.Spec)
	}
	statefulSets, err := c.clients.Kubernetes.AppsV1().StatefulSets(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, collectionError("statefulsets", namespace, err)
	}
	for i := range statefulSets.Items {
		item := &statefulSets.Items[i]
		register("StatefulSet", item.Name, item.UID, item.Spec.Template.Spec)
	}
	daemonSets, err := c.clients.Kubernetes.AppsV1().DaemonSets(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, collectionError("daemonsets", namespace, err)
	}
	for i := range daemonSets.Items {
		item := &daemonSets.Items[i]
		register("DaemonSet", item.Name, item.UID, item.Spec.Template.Spec)
	}
	replicaSets, err := c.clients.Kubernetes.AppsV1().ReplicaSets(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, collectionError("replicasets", namespace, err)
	}
	for i := range replicaSets.Items {
		item := &replicaSets.Items[i]
		for _, owner := range item.OwnerReferences {
			if owner.Kind == "Deployment" {
				secondaryOwner[item.UID] = owner.UID
				break
			}
		}
	}
	jobs, err := c.clients.Kubernetes.BatchV1().Jobs(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, collectionError("jobs", namespace, err)
	}
	for i := range jobs.Items {
		item := &jobs.Items[i]
		register("Job", item.Name, item.UID, item.Spec.Template.Spec)
		for _, owner := range item.OwnerReferences {
			if owner.Kind == "CronJob" {
				secondaryOwner[item.UID] = owner.UID
				break
			}
		}
	}
	cronJobs, err := c.clients.Kubernetes.BatchV1().CronJobs(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, collectionError("cronjobs", namespace, err)
	}
	for i := range cronJobs.Items {
		item := &cronJobs.Items[i]
		register("CronJob", item.Name, item.UID, item.Spec.JobTemplate.Spec.Template.Spec)
	}

	pods, err := c.clients.Kubernetes.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, collectionError("pods", namespace, err)
	}
	for i := range pods.Items {
		pod := &pods.Items[i]
		if pod.Status.StartTime == nil {
			continue
		}
		ownerUIDs := make(map[types.UID]struct{})
		for _, owner := range pod.OwnerReferences {
			ownerUIDs[owner.UID] = struct{}{}
			if parentUID := secondaryOwner[owner.UID]; parentUID != "" {
				ownerUIDs[parentUID] = struct{}{}
			}
		}
		for uid := range ownerUIDs {
			if index, ok := ownerUIDToIndex[uid]; ok {
				start := pod.Status.StartTime.UTC()
				if result[index].LastObservedPodStart == nil || start.After(*result[index].LastObservedPodStart) {
					result[index].LastObservedPodStart = &start
				}
			}
		}
	}
	return result, nil
}

func hasAPIResource(resources []metav1.APIResource, wanted string) bool {
	for _, resource := range resources {
		if resource.Name == wanted {
			return true
		}
	}
	return false
}

func collectionError(resource, namespace string, err error) error {
	return &CollectionError{Resource: resource, Namespace: namespace, Category: classifyError(err), cause: err}
}

func classifyError(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "cancelled"
	case apierrors.IsForbidden(err):
		return "forbidden"
	case apierrors.IsUnauthorized(err):
		return "unauthorized"
	case apierrors.IsNotFound(err):
		return "not_found"
	case apierrors.IsTimeout(err), apierrors.IsServerTimeout(err):
		return "timeout"
	default:
		return "api_request_failed"
	}
}
