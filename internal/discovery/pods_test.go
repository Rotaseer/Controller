package discovery

import (
	"context"
	"fmt"
	"testing"
	"time"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	k8sfake "k8s.io/client-go/kubernetes/fake"

	"github.com/Rotaseer/Controller/internal/model"
)

func TestCollectWorkloadsKeepsPodStates(t *testing.T) {
	t0 := metav1.NewTime(time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC))
	deployment := &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Name: "api", Namespace: "shop", UID: "dep"}}
	replicaSet := &appsv1.ReplicaSet{ObjectMeta: metav1.ObjectMeta{Name: "api-7d9", Namespace: "shop", UID: "rs",
		OwnerReferences: []metav1.OwnerReference{{Kind: "Deployment", Name: "api", UID: "dep"}}}}
	owned := func(name string) metav1.ObjectMeta {
		return metav1.ObjectMeta{Name: name, Namespace: "shop", UID: types.UID(name),
			OwnerReferences: []metav1.OwnerReference{{Kind: "ReplicaSet", Name: "api-7d9", UID: "rs"}}}
	}
	running := &corev1.Pod{ObjectMeta: owned("api-7d9-b"), Status: corev1.PodStatus{
		Phase: corev1.PodRunning, StartTime: &t0,
		Conditions:        []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}},
		ContainerStatuses: []corev1.ContainerStatus{{RestartCount: 1}, {RestartCount: 2}},
	}}
	crashing := &corev1.Pod{ObjectMeta: owned("api-7d9-a"), Status: corev1.PodStatus{
		Phase: corev1.PodRunning, StartTime: &t0,
		ContainerStatuses: []corev1.ContainerStatus{{RestartCount: 5, State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "CrashLoopBackOff", Message: "do not keep me"}}}},
	}}
	pending := &corev1.Pod{ObjectMeta: owned("api-7d9-c")}
	leaving := &corev1.Pod{ObjectMeta: owned("api-7d9-d"), Status: corev1.PodStatus{Phase: corev1.PodRunning, StartTime: &t0}}
	gone := metav1.NewTime(t0.Add(time.Minute))
	leaving.DeletionTimestamp = &gone

	collector := NewCollector(Clients{Kubernetes: k8sfake.NewSimpleClientset(deployment, replicaSet, running, crashing, pending, leaving)}, []string{"shop"})
	workloads, err := collector.collectWorkloads(context.Background(), "shop")
	if err != nil {
		t.Fatal(err)
	}
	if len(workloads) != 1 {
		t.Fatalf("want one workload, got %#v", workloads)
	}
	pods := workloads[0].Pods
	if len(pods) != 4 || pods[0].Name != "api-7d9-a" || pods[3].Name != "api-7d9-d" {
		t.Fatalf("pods are missing or not sorted by name: %#v", pods)
	}
	if pods[0].Reason != "CrashLoopBackOff" || pods[0].Restarts != 5 || pods[0].Ready {
		t.Fatalf("crashing pod is wrong: %#v", pods[0])
	}
	if !pods[1].Ready || pods[1].Restarts != 3 || pods[1].Phase != "Running" || pods[1].StartedAt == nil || !pods[1].StartedAt.Equal(t0.Time) {
		t.Fatalf("running pod is wrong: %#v", pods[1])
	}
	if pods[2].Phase != "Unknown" || pods[2].StartedAt != nil {
		t.Fatalf("a pod without status should be Unknown with no start: %#v", pods[2])
	}
	if pods[3].Reason != "Terminating" || pods[3].Ready {
		t.Fatalf("a deleted pod should be Terminating: %#v", pods[3])
	}
}

func TestCollectWorkloadsCapsPods(t *testing.T) {
	objects := []runtime.Object{&appsv1.DaemonSet{ObjectMeta: metav1.ObjectMeta{Name: "agent", Namespace: "ops", UID: "ds"}}}
	for i := 0; i < model.MaxPodsPerWorkload+10; i++ {
		objects = append(objects, &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: fmt.Sprintf("agent-%03d", i), Namespace: "ops", UID: types.UID(fmt.Sprint(i)),
			OwnerReferences: []metav1.OwnerReference{{Kind: "DaemonSet", Name: "agent", UID: "ds"}}}})
	}
	workloads, err := NewCollector(Clients{Kubernetes: k8sfake.NewSimpleClientset(objects...)}, []string{"ops"}).collectWorkloads(context.Background(), "ops")
	if err != nil {
		t.Fatal(err)
	}
	if len(workloads) != 1 || len(workloads[0].Pods) != model.MaxPodsPerWorkload {
		t.Fatalf("want %d pods, got %d", model.MaxPodsPerWorkload, len(workloads[0].Pods))
	}
}
