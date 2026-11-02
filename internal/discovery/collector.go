package discovery

import (
	"context"
	"errors"
	"sort"
	"time"

	"github.com/riseagain-digital/rotaseer/internal/analyzer"
	"github.com/riseagain-digital/rotaseer/internal/dependency"
	"github.com/riseagain-digital/rotaseer/internal/model"
	"github.com/riseagain-digital/rotaseer/internal/verify"
	appworkloads "github.com/riseagain-digital/rotaseer/internal/workloads"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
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
	clusterESGVR       = schema.GroupVersionResource{Group: "external-secrets.io", Version: "v1", Resource: "clusterexternalsecrets"}
	pushSecretsGVR     = schema.GroupVersionResource{Group: "external-secrets.io", Version: "v1alpha1", Resource: "pushsecrets"}
)

const pushSecretGroupVersion = "external-secrets.io/v1alpha1"

type Collector struct {
	clients    Clients
	namespaces []string
	now        func() time.Time
	events     *EventTracker
	soak       time.Duration
}

func NewCollector(clients Clients, namespaces []string) *Collector {
	copyNamespaces := append([]string(nil), namespaces...)
	sort.Strings(copyNamespaces)
	return &Collector{clients: clients, namespaces: copyNamespaces, now: func() time.Time { return time.Now().UTC() }, soak: verify.DefaultSoak}
}

// WithEvents turns on live verification from the ESO Updated events the tracker sees.
func (c *Collector) WithEvents(events *EventTracker) *Collector {
	c.events = events
	return c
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
		Events:          model.EventsStatus{State: "off"},
		Rotations:       map[string]model.Rotation{},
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
			State:                  "supported",
			GroupVersion:           esoGroupVersion,
			ExternalSecrets:        hasAPIResource(apiResources.APIResources, "externalsecrets"),
			SecretStores:           hasAPIResource(apiResources.APIResources, "secretstores"),
			ClusterSecretStores:    hasAPIResource(apiResources.APIResources, "clustersecretstores"),
			ClusterExternalSecrets: hasAPIResource(apiResources.APIResources, "clusterexternalsecrets"),
		}
		if pushResources, err := c.clients.Discovery.ServerResourcesForGroupVersion(pushSecretGroupVersion); err == nil {
			snapshot.ESO.PushSecrets = hasAPIResource(pushResources.APIResources, "pushsecrets")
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

		if snapshot.ESO.PushSecrets {
			items, err := c.clients.Dynamic.Resource(pushSecretsGVR).Namespace(namespace).List(ctx, metav1.ListOptions{})
			if err != nil {
				return model.Snapshot{}, collectionError("pushsecrets", namespace, err)
			}
			for i := range items.Items {
				snapshot.PushSecrets = append(snapshot.PushSecrets, pushSecretFrom(items.Items[i].Object))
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

	if snapshot.ESO.ClusterExternalSecrets {
		items, err := c.clients.Dynamic.Resource(clusterESGVR).List(ctx, metav1.ListOptions{})
		if err != nil {
			return model.Snapshot{}, collectionError("clusterexternalsecrets", "", err)
		}
		for i := range items.Items {
			snapshot.ClusterExternalSecrets = append(snapshot.ClusterExternalSecrets, clusterExternalSecretFrom(items.Items[i].Object))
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
	snapshot.Credentials = analyzer.Credentials(analyzer.Inventory{
		ExternalSecrets:        snapshot.ExternalSecrets,
		Stores:                 snapshot.Stores,
		Workloads:              snapshot.Workloads,
		ClusterExternalSecrets: snapshot.ClusterExternalSecrets,
		PushSecrets:            snapshot.PushSecrets,
	})
	if c.events != nil && snapshot.ESO.ExternalSecrets {
		c.events.Poll(ctx)
		snapshot.Events = c.events.Status()
		c.verifyLive(&snapshot, c.events.Updated())
	}
	return snapshot, nil
}

// verifyLive adds the last Updated time to each binding and grades the latest rotation of each credential.
// The provider version is unknown without AWS, and app checks are not called, so grades stop at B.
func (c *Collector) verifyLive(snapshot *model.Snapshot, updated map[model.ObjectRef]time.Time) {
	observations := make(map[model.ObjectRef]verify.Observation, len(snapshot.Workloads))
	for _, workload := range snapshot.Workloads {
		observations[model.ObjectRef{Kind: workload.Kind, Namespace: workload.Namespace, Name: workload.Name}] = verify.Observation{
			OldestReadyPodStart: workload.OldestReadyPodStart,
			NewestPodStart:      workload.LastObservedPodStart,
			RolloutComplete:     workload.RolloutComplete,
			LastReloadedAt:      workload.LastReloadedAt,
			ObservedAt:          snapshot.CollectedAt,
		}
	}
	for i := range snapshot.Credentials {
		credential := &snapshot.Credentials[i]
		for j := range credential.Bindings {
			if at, ok := updated[credential.Bindings[j].ExternalSecret]; ok {
				at := at
				credential.Bindings[j].LastUpdatedEvent = &at
			}
		}
		if rotation := verify.Live(*credential, updated, observations, c.soak, snapshot.CollectedAt); rotation != nil {
			snapshot.Rotations[credential.ID] = *rotation
		}
	}
}

func (c *Collector) collectWorkloads(ctx context.Context, namespace string) ([]model.Workload, error) {
	var result []model.Workload
	ownerUIDToIndex := make(map[types.UID]int)
	secondaryOwner := make(map[types.UID]types.UID)
	register := func(kind string, meta metav1.ObjectMeta, template corev1.PodTemplateSpec, rolloutComplete bool) int {
		workload := appworkloads.Extract(kind, namespace, meta.Name, string(meta.UID), template.Spec)
		appworkloads.ApplyAnnotations(&workload, meta.Annotations, template.Annotations)
		workload.RolloutComplete = rolloutComplete
		result = append(result, workload)
		if meta.UID != "" {
			ownerUIDToIndex[meta.UID] = len(result) - 1
		}
		return len(result) - 1
	}

	deployments, err := c.clients.Kubernetes.AppsV1().Deployments(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, collectionError("deployments", namespace, err)
	}
	for i := range deployments.Items {
		item := &deployments.Items[i]
		register("Deployment", item.ObjectMeta, item.Spec.Template, deploymentRolledOut(item))
	}
	statefulSets, err := c.clients.Kubernetes.AppsV1().StatefulSets(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, collectionError("statefulsets", namespace, err)
	}
	for i := range statefulSets.Items {
		item := &statefulSets.Items[i]
		register("StatefulSet", item.ObjectMeta, item.Spec.Template, statefulSetRolledOut(item))
	}
	daemonSets, err := c.clients.Kubernetes.AppsV1().DaemonSets(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, collectionError("daemonsets", namespace, err)
	}
	for i := range daemonSets.Items {
		item := &daemonSets.Items[i]
		register("DaemonSet", item.ObjectMeta, item.Spec.Template, daemonSetRolledOut(item))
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
		index := register("Job", item.ObjectMeta, item.Spec.Template, false)
		result[index].Running = item.Status.Active > 0
		for _, owner := range item.OwnerReferences {
			if owner.Kind == "CronJob" {
				secondaryOwner[item.UID] = owner.UID
				result[index].ParentKind = "CronJob"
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
		register("CronJob", item.ObjectMeta, corev1.PodTemplateSpec{ObjectMeta: item.Spec.JobTemplate.Spec.Template.ObjectMeta, Spec: item.Spec.JobTemplate.Spec.Template.Spec}, false)
	}

	pods, err := c.clients.Kubernetes.CoreV1().Pods(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, collectionError("pods", namespace, err)
	}
	for i := range pods.Items {
		pod := &pods.Items[i]
		if len(pod.OwnerReferences) == 0 {
			// A bare Pod has no controller to restart, so it is its own workload.
			index := register("Pod", pod.ObjectMeta, corev1.PodTemplateSpec{ObjectMeta: pod.ObjectMeta, Spec: pod.Spec}, false)
			result[index].Running = pod.Status.Phase == corev1.PodRunning || pod.Status.Phase == corev1.PodPending
		}
		if pod.Status.StartTime == nil {
			continue
		}
		ownerUIDs := map[types.UID]struct{}{pod.UID: {}}
		for _, owner := range pod.OwnerReferences {
			ownerUIDs[owner.UID] = struct{}{}
			if parentUID := secondaryOwner[owner.UID]; parentUID != "" {
				ownerUIDs[parentUID] = struct{}{}
			}
		}
		start := pod.Status.StartTime.UTC()
		ready := podReady(pod)
		for uid := range ownerUIDs {
			index, ok := ownerUIDToIndex[uid]
			if !ok {
				continue
			}
			if result[index].LastObservedPodStart == nil || start.After(*result[index].LastObservedPodStart) {
				result[index].LastObservedPodStart = &start
			}
			if ready && (result[index].OldestReadyPodStart == nil || start.Before(*result[index].OldestReadyPodStart)) {
				oldest := start
				result[index].OldestReadyPodStart = &oldest
			}
		}
	}
	return result, nil
}

func podReady(pod *corev1.Pod) bool {
	if pod.DeletionTimestamp != nil {
		return false
	}
	for _, condition := range pod.Status.Conditions {
		if condition.Type == corev1.PodReady {
			return condition.Status == corev1.ConditionTrue
		}
	}
	return false
}

func deploymentRolledOut(item *appsv1.Deployment) bool {
	replicas := int32(1)
	if item.Spec.Replicas != nil {
		replicas = *item.Spec.Replicas
	}
	status := item.Status
	return status.ObservedGeneration >= item.Generation &&
		status.UpdatedReplicas == replicas && status.Replicas == replicas && status.AvailableReplicas == replicas
}

func statefulSetRolledOut(item *appsv1.StatefulSet) bool {
	replicas := int32(1)
	if item.Spec.Replicas != nil {
		replicas = *item.Spec.Replicas
	}
	status := item.Status
	return status.ObservedGeneration >= item.Generation &&
		status.UpdatedReplicas == replicas && status.Replicas == replicas && status.AvailableReplicas == replicas &&
		(status.UpdateRevision == "" || status.CurrentRevision == status.UpdateRevision)
}

func daemonSetRolledOut(item *appsv1.DaemonSet) bool {
	status := item.Status
	return status.ObservedGeneration >= item.Generation &&
		status.UpdatedNumberScheduled == status.DesiredNumberScheduled && status.NumberAvailable == status.DesiredNumberScheduled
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
