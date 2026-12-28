package api

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Rotaseer/Controller/internal/analyzer"
	"github.com/Rotaseer/Controller/internal/model"
	"k8s.io/apimachinery/pkg/util/validation"
)

type SnapshotReader interface {
	Snapshot() model.Snapshot
}

type Server struct {
	reader   SnapshotReader
	webRoot  string
	sessions Sessions
	runner   ActionRunner
}

func NewServer(reader SnapshotReader, webRoots ...string) *Server {
	server := &Server{reader: reader}
	if len(webRoots) > 0 {
		server.webRoot = webRoots[0]
	}
	return server
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/health", s.health)
	mux.HandleFunc("GET /api/v1/overview", s.overview)
	mux.HandleFunc("GET /api/v1/externalsecrets", s.externalSecrets)
	mux.HandleFunc("GET /api/v1/externalsecrets/{namespace}/{name}", s.externalSecret)
	mux.HandleFunc("GET /api/v1/workloads", s.workloads)
	mux.HandleFunc("GET /api/v1/findings", s.findings)
	mux.HandleFunc("GET /api/v1/dependencies/{namespace}/{externalsecret}", s.dependencies)
	mux.HandleFunc("GET /api/v1/credentials", s.credentials)
	mux.HandleFunc("GET /api/v1/credentials/details", s.credentialDetails)
	mux.HandleFunc("GET /api/v1/credentials/{id}", s.credential)
	mux.HandleFunc("GET /api/v1/credentials/{id}/plan", s.credentialPlan)
	mux.HandleFunc("GET /api/v1/credentials/{id}/rotation", s.credentialRotation)
	mux.HandleFunc("GET /api/v1/sources", s.sources)
	mux.HandleFunc("GET /api/v1/secrets", s.secrets)
	mux.HandleFunc("GET /api/v1/settings", s.settings)
	s.registerActions(mux)
	mux.HandleFunc("/api/v1/", s.fallback)
	mux.HandleFunc("/api", s.fallback)
	if s.webRoot != "" {
		mux.Handle("/", s.dashboard())
	}
	return mux
}

func (s *Server) dashboard() http.Handler {
	root := filepath.Clean(s.webRoot)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "The dashboard only accepts GET and HEAD requests.")
			return
		}
		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if name == "" || name == "." {
			name = "index.html"
		}
		if !fs.ValidPath(name) || strings.ContainsAny(name, `\\:`) {
			name = "index.html"
		}
		candidate := filepath.Join(root, filepath.FromSlash(name))
		if info, err := os.Stat(candidate); err != nil || info.IsDir() {
			if filepath.Ext(name) != "" {
				http.NotFound(w, r)
				return
			}
			name = "index.html"
			candidate = filepath.Join(root, "index.html")
		}
		file, err := os.Open(candidate)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer file.Close()
		info, err := file.Stat()
		if err != nil || !info.Mode().IsRegular() {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; connect-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; script-src 'self'; font-src 'self'; frame-ancestors 'none'")
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeContent(w, r, filepath.Base(candidate), info.ModTime(), file)
	})
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	snapshot := s.reader.Snapshot()
	status := http.StatusOK
	if snapshot.Collection.State == "degraded" || snapshot.Collection.State == "starting" {
		status = http.StatusServiceUnavailable
	}
	writeJSON(w, status, map[string]interface{}{
		"status":     snapshot.Collection.State,
		"collection": snapshot.Collection,
		"rotaseer":   snapshot.Rotaseer,
		"eso":        snapshot.ESO,
	})
}

func (s *Server) overview(w http.ResponseWriter, r *http.Request) {
	snapshot := s.reader.Snapshot()
	overview := model.Overview{
		ExternalSecretCount: len(snapshot.ExternalSecrets),
		WorkloadCount:       len(snapshot.Workloads),
		FindingsBySeverity:  map[string]int{"critical": 0, "high": 0, "medium": 0, "low": 0, "informational": 0},
		RecentChanges:       snapshot.RecentChanges,
		Collection:          snapshot.Collection,
	}
	riskyWorkloads := make(map[string]struct{})
	for _, externalSecret := range snapshot.ExternalSecrets {
		switch externalSecret.SyncState {
		case "healthy":
			overview.HealthySynchronizations++
		case "failed":
			overview.FailedSynchronizations++
		default:
			overview.UnknownSynchronizations++
		}
	}
	for _, finding := range snapshot.Findings {
		overview.FindingsBySeverity[finding.Severity]++
		if finding.ResourceKind != "ExternalSecret" && (finding.Severity == "critical" || finding.Severity == "high" || finding.Severity == "medium") {
			riskyWorkloads[finding.ResourceKind+"/"+finding.ResourceNamespace+"/"+finding.ResourceName] = struct{}{}
		}
	}
	overview.WorkloadsWithRisks = len(riskyWorkloads)
	writeJSON(w, http.StatusOK, overview)
}

func (s *Server) externalSecrets(w http.ResponseWriter, r *http.Request) {
	if !validateListFilters(w, r) {
		return
	}
	snapshot := s.reader.Snapshot()
	items := make([]model.ExternalSecret, 0, len(snapshot.ExternalSecrets))
	query := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("search")))
	namespace := r.URL.Query().Get("namespace")
	for _, item := range snapshot.ExternalSecrets {
		if namespace != "" && item.Namespace != namespace {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(item.Name+" "+item.Namespace+" "+item.TargetSecret), query) {
			continue
		}
		items = append(items, item)
	}
	writeJSON(w, http.StatusOK, listResponse(items, snapshot.CollectedAt, r))
}

func (s *Server) externalSecret(w http.ResponseWriter, r *http.Request) {
	namespace, name := r.PathValue("namespace"), r.PathValue("name")
	if !validNamespace(namespace) || !validResourceName(name) {
		writeError(w, http.StatusBadRequest, "invalid_resource_name", "Namespace and name must be valid Kubernetes names.")
		return
	}
	snapshot := s.reader.Snapshot()
	for _, item := range snapshot.ExternalSecrets {
		if item.Namespace != namespace || item.Name != name {
			continue
		}
		var relatedDependencies []model.Dependency
		for _, dependency := range snapshot.Dependencies {
			if dependency.Namespace == namespace && dependency.ExternalSecretName == name {
				relatedDependencies = append(relatedDependencies, dependency)
			}
		}
		var relatedFindings []model.Finding
		for _, finding := range snapshot.Findings {
			if finding.ResourceKind == "ExternalSecret" && finding.ResourceNamespace == namespace && finding.ResourceName == name {
				relatedFindings = append(relatedFindings, finding)
			}
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{"externalSecret": item, "dependencies": relatedDependencies, "findings": relatedFindings, "observedAt": snapshot.CollectedAt})
		return
	}
	writeError(w, http.StatusNotFound, "not_found", "The requested resource was not found in the current snapshot.")
}

func (s *Server) workloads(w http.ResponseWriter, r *http.Request) {
	if !validateListFilters(w, r) {
		return
	}
	snapshot := s.reader.Snapshot()
	items := make([]model.Workload, 0, len(snapshot.Workloads))
	query := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("search")))
	namespace := r.URL.Query().Get("namespace")
	for _, item := range snapshot.Workloads {
		if namespace != "" && item.Namespace != namespace {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(item.Name+" "+item.Namespace+" "+item.Kind), query) {
			continue
		}
		items = append(items, item)
	}
	writeJSON(w, http.StatusOK, listResponse(items, snapshot.CollectedAt, r))
}

func (s *Server) findings(w http.ResponseWriter, r *http.Request) {
	if !validateListFilters(w, r, "severity") {
		return
	}
	snapshot := s.reader.Snapshot()
	items := make([]model.Finding, 0, len(snapshot.Findings))
	query := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("search")))
	severity := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("severity")))
	namespace := r.URL.Query().Get("namespace")
	for _, item := range snapshot.Findings {
		if namespace != "" && item.ResourceNamespace != namespace {
			continue
		}
		if severity != "" && item.Severity != severity {
			continue
		}
		searchable := strings.ToLower(item.Title + " " + item.Description + " " + item.ResourceName + " " + strings.Join(item.Evidence, " "))
		if query != "" && !strings.Contains(searchable, query) {
			continue
		}
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Severity == items[j].Severity {
			return items[i].ObservedAt.After(items[j].ObservedAt)
		}
		return severityRank(items[i].Severity) < severityRank(items[j].Severity)
	})
	writeJSON(w, http.StatusOK, listResponse(items, snapshot.CollectedAt, r))
}

func (s *Server) dependencies(w http.ResponseWriter, r *http.Request) {
	namespace, name := r.PathValue("namespace"), r.PathValue("externalsecret")
	if !validNamespace(namespace) || !validResourceName(name) {
		writeError(w, http.StatusBadRequest, "invalid_resource_name", "Namespace and name must be valid Kubernetes names.")
		return
	}
	snapshot := s.reader.Snapshot()
	for _, item := range snapshot.ExternalSecrets {
		if item.Namespace == namespace && item.Name == name {
			items := make([]model.Dependency, 0)
			for _, dependency := range snapshot.Dependencies {
				if dependency.Namespace == namespace && dependency.ExternalSecretName == name {
					items = append(items, dependency)
				}
			}
			writeJSON(w, http.StatusOK, map[string]interface{}{"items": items, "count": len(items), "observedAt": snapshot.CollectedAt})
			return
		}
	}
	writeError(w, http.StatusNotFound, "not_found", "The requested resource was not found in the current snapshot.")
}

func (s *Server) settings(w http.ResponseWriter, r *http.Request) {
	settings := Settings(s.reader.Snapshot())
	if s.sessions != nil {
		settings["permissions"] = map[string]interface{}{"mode": "actions", "secretObjectsRequested": false, "mutationsEnabled": true}
	}
	writeJSON(w, http.StatusOK, settings)
}

// Settings reports what this install can and cannot do today.
func Settings(snapshot model.Snapshot) map[string]interface{} {
	events := snapshot.Events.State
	eventsMessage := map[string]string{
		"watching":    "Watching ESO Updated events in the listed namespaces. The latest time per ExternalSecret is kept in memory and lost on restart.",
		"polling":     "The event watch is not working, so Rotaseer lists events on each collection pass. Events that expire between passes are missed.",
		"unavailable": "Rotaseer cannot list events. Without them it cannot see when ESO updated a Secret.",
	}[events]
	if eventsMessage == "" {
		eventsMessage = "The event watcher has not started. Without it Rotaseer cannot see when ESO updated a Secret."
	}
	verifying := events == "watching" || events == "polling"
	verificationMessage := "Live verification needs ESO Updated events, which Rotaseer cannot read right now."
	if verifying {
		verificationMessage = "Rotations are detected from ESO Updated events, because the provider version is unknown without AWS. " +
			"Consumers are graded from pod start times, rollout status and Reloader annotations. " +
			"App checks (rotaseer.io/verify) are not called, so live grades stop at B. Grade A needs an app check, so it appears only in the demo."
	}
	syncEvents := snapshot.SyncEvents.State
	syncEventsMessage := map[string]string{
		"watching":    "Watching Rotaseer Synced events in the listed namespaces. They name the version a SyncedSecret held before, and the workloads the controller restarted.",
		"polling":     "The event watch is not working, so Rotaseer lists Synced events on each collection pass. Events that expire between passes are missed.",
		"unavailable": "Rotaseer cannot list events. Versions still come from SyncedSecret status, but the version before the current one is known only after a change seen by this server.",
	}[syncEvents]
	if syncEventsMessage == "" {
		syncEventsMessage = "The Synced event watcher has not started. Versions still come from SyncedSecret status."
	}
	rotaseerReady := snapshot.Rotaseer.State == "supported"
	if rotaseerReady {
		verifying = true
		verificationMessage = "Rotaseer credentials are verified from the exact provider versions in SyncedSecret status and from Synced events. " +
			"Consumers are graded from pod start times, rollout status, the rotaseer.io/restarted-at annotation and Reloader annotations. " +
			"App checks (rotaseer.io/verify) are not called, so live grades stop at B. " +
			"Credentials imported from ESO are verified from ESO Updated events, without provider versions."
	}
	return map[string]interface{}{
		"connectionStatus":       snapshot.Collection.State,
		"rotaseer":               snapshot.Rotaseer,
		"eso":                    snapshot.ESO,
		"namespaceCount":         snapshot.Collection.NamespaceCount,
		"namespaces":             snapshot.Collection.Namespaces,
		"supportedResourceTypes": []string{"SecretSource", "ClusterSecretSource", "SyncedSecret", "ExternalSecret", "SecretStore", "ClusterSecretStore", "ClusterExternalSecret", "PushSecret", "Deployment", "StatefulSet", "DaemonSet", "Job", "CronJob", "Pod", "Event"},
		"permissions":            map[string]interface{}{"mode": "read-only", "secretObjectsRequested": false, "mutationsEnabled": false},
		"capabilities":           map[string]interface{}{"credentialInventory": true, "rotationPlans": true, "liveVerification": verifying, "sources": rotaseerReady, "syncedSecrets": rotaseerReady, "esoImport": snapshot.ESO.ExternalSecrets},
		"aws": map[string]interface{}{
			"connected": false,
			"message":   "Plans use cluster data only. Version history and last access are not shown.",
		},
		"eventsWatch": map[string]interface{}{
			"enabled": events == "watching",
			"state":   events,
			"message": eventsMessage,
		},
		"syncEventsWatch": map[string]interface{}{
			"enabled": syncEvents == "watching",
			"state":   syncEvents,
			"message": syncEventsMessage,
		},
		"verification": map[string]interface{}{
			"enabled": verifying,
			"message": verificationMessage,
			"soak":    "24h",
		},
		"persistence": map[string]interface{}{"mode": "memory", "path": ""},
		"observedAt":  snapshot.CollectedAt,
	}
}

// CredentialSummary is one row of the credential list.
type CredentialSummary struct {
	ID             string              `json:"id"`
	DisplayName    string              `json:"displayName"`
	Origin         string              `json:"origin"` // rotaseer | eso
	Key            model.CredentialKey `json:"key"`
	Resolution     string              `json:"resolution"`
	Verdict        string              `json:"verdict"`
	Reason         string              `json:"reason"`
	MaxStaleWindow string              `json:"maxStaleWindow"`
	Namespaces     []string            `json:"namespaces"`
	BindingCount   int                 `json:"bindingCount"`
	ConsumerCount  int                 `json:"consumerCount"`
	ProducerCount  int                 `json:"producerCount"`
	RotationState  string              `json:"rotationState"` // empty when no rotation was seen
}

func Summarize(credential model.Credential, rotations map[string]model.Rotation) CredentialSummary {
	summary := CredentialSummary{
		ID: credential.ID, DisplayName: credential.DisplayName, Origin: credential.Origin, Key: credential.Key, Resolution: credential.Resolution,
		Verdict: credential.Plan.Verdict, MaxStaleWindow: credential.Plan.MaxStaleWindow, Namespaces: []string{},
		BindingCount: len(credential.Bindings), ProducerCount: len(credential.Producers),
		RotationState: rotations[credential.ID].State,
	}
	summary.Reason = headlineReason(credential.Plan)
	workloads := map[model.ObjectRef]struct{}{}
	for _, binding := range credential.Bindings {
		if !oneOf(binding.ExternalSecret.Namespace, summary.Namespaces...) {
			summary.Namespaces = append(summary.Namespaces, binding.ExternalSecret.Namespace)
		}
		for _, consumer := range binding.Consumers {
			workloads[consumer.Workload] = struct{}{}
		}
	}
	sort.Strings(summary.Namespaces)
	summary.ConsumerCount = len(workloads)
	return summary
}

// waitReasonPrefixes start the reasons that only say a change is not instant.
// They explain a NEEDS_STEPS verdict, never a BLOCKED or UNKNOWN one.
var waitReasonPrefixes = []string{
	"SyncedSecrets wait up to",
	"Periodic ExternalSecrets wait up to",
	"OnChange ExternalSecrets do not refresh",
	"Mounted Secret files update after",
	"A subPath mount never receives",
	"Environment variables are read at container start",
	"The mounted file updates, but",
}

// headlineReason picks the plan reason that explains the verdict. For BLOCKED
// and UNKNOWN it is the first blocker, not a generic wait line that comes first.
func headlineReason(plan model.RotationPlan) string {
	if len(plan.Reasons) == 0 {
		return ""
	}
	if plan.Verdict == analyzer.VerdictBlocked || plan.Verdict == analyzer.VerdictUnknown {
	reasons:
		for _, reason := range plan.Reasons {
			for _, prefix := range waitReasonPrefixes {
				if strings.HasPrefix(reason, prefix) {
					continue reasons
				}
			}
			return reason
		}
	}
	return plan.Reasons[0]
}

// SortedSummaries lists credentials worst verdict first, then by name.
func SortedSummaries(credentials []model.Credential, rotations map[string]model.Rotation) []CredentialSummary {
	items := make([]CredentialSummary, 0, len(credentials))
	for _, credential := range credentials {
		items = append(items, Summarize(credential, rotations))
	}
	sort.SliceStable(items, func(i, j int) bool {
		left, right := analyzer.VerdictRank(items[i].Verdict), analyzer.VerdictRank(items[j].Verdict)
		if left != right {
			return left > right
		}
		return items[i].DisplayName < items[j].DisplayName
	})
	return items
}

func (s *Server) credentials(w http.ResponseWriter, r *http.Request) {
	if !validateListFilters(w, r, "verdict") {
		return
	}
	snapshot := s.reader.Snapshot()
	query := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("search")))
	verdict := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("verdict")))
	namespace := r.URL.Query().Get("namespace")
	byID := make(map[string]model.Credential, len(snapshot.Credentials))
	for _, credential := range snapshot.Credentials {
		byID[credential.ID] = credential
	}
	items := make([]CredentialSummary, 0, len(snapshot.Credentials))
	for _, item := range SortedSummaries(snapshot.Credentials, snapshot.Rotations) {
		if verdict != "" && item.Verdict != verdict {
			continue
		}
		if namespace != "" && !oneOf(namespace, item.Namespaces...) {
			continue
		}
		if query != "" && !strings.Contains(credentialSearchText(byID[item.ID]), query) {
			continue
		}
		items = append(items, item)
	}
	writeJSON(w, http.StatusOK, listResponse(items, snapshot.CollectedAt, r))
}

func credentialSearchText(credential model.Credential) string {
	parts := []string{credential.DisplayName, credential.Origin, credential.Key.Provider, credential.Key.Region, credential.Key.Location, credential.Key.StoreRef}
	for _, binding := range credential.Bindings {
		parts = append(parts, binding.ExternalSecret.Namespace, binding.ExternalSecret.Name, binding.TargetSecret)
		for _, consumer := range binding.Consumers {
			parts = append(parts, consumer.Workload.Name)
		}
	}
	return strings.ToLower(strings.Join(parts, " "))
}

var credentialIDPattern = regexp.MustCompile(`^[a-z2-7]{16}$`)

func (s *Server) findCredential(w http.ResponseWriter, r *http.Request) (model.Credential, model.Snapshot, bool) {
	id := r.PathValue("id")
	if !credentialIDPattern.MatchString(id) {
		writeError(w, http.StatusBadRequest, "invalid_credential_id", "Credential id must be 16 lowercase base32 characters.")
		return model.Credential{}, model.Snapshot{}, false
	}
	snapshot := s.reader.Snapshot()
	for _, credential := range snapshot.Credentials {
		if credential.ID == id {
			return credential, snapshot, true
		}
	}
	writeError(w, http.StatusNotFound, "not_found", "The requested credential was not found in the current snapshot.")
	return model.Credential{}, model.Snapshot{}, false
}

func (s *Server) credential(w http.ResponseWriter, r *http.Request) {
	if credential, snapshot, ok := s.findCredential(w, r); ok {
		writeJSON(w, http.StatusOK, map[string]interface{}{"credential": credential, "observedAt": snapshot.CollectedAt})
	}
}

// credentialDetails returns every credential in full, sorted by id so pages stay stable.
// The list pages need pods and rollout for each one, and this saves a request per credential.
func (s *Server) credentialDetails(w http.ResponseWriter, r *http.Request) {
	snapshot := s.reader.Snapshot()
	items := append([]model.Credential(nil), snapshot.Credentials...)
	sort.Slice(items, func(i, j int) bool { return items[i].ID < items[j].ID })
	writeJSON(w, http.StatusOK, listResponse(items, snapshot.CollectedAt, r))
}

func (s *Server) credentialPlan(w http.ResponseWriter, r *http.Request) {
	if credential, snapshot, ok := s.findCredential(w, r); ok {
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"credentialId": credential.ID, "displayName": credential.DisplayName, "plan": credential.Plan, "observedAt": snapshot.CollectedAt,
		})
	}
}

// credentialRotation returns the latest live rotation, or null when none was seen.
func (s *Server) credentialRotation(w http.ResponseWriter, r *http.Request) {
	if credential, snapshot, ok := s.findCredential(w, r); ok {
		var rotation *model.Rotation
		if found, exists := snapshot.Rotations[credential.ID]; exists {
			rotation = &found
		}
		writeJSON(w, http.StatusOK, map[string]interface{}{"credentialId": credential.ID, "rotation": rotation, "observedAt": snapshot.CollectedAt})
	}
}

func (s *Server) notFound(w http.ResponseWriter, r *http.Request) {
	writeError(w, http.StatusNotFound, "not_found", "The requested API route was not found.")
}

func (s *Server) fallback(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "This API only accepts GET requests.")
		return
	}
	s.notFound(w, r)
}

func listResponse[T any](items []T, observedAt time.Time, r *http.Request) map[string]interface{} {
	total := len(items)
	limit := 200
	if parsed, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && parsed > 0 && parsed < limit {
		limit = parsed
	}
	offset := 0
	if parsed, err := strconv.Atoi(r.URL.Query().Get("offset")); err == nil && parsed > 0 {
		offset = parsed
	}
	if offset > total {
		offset = total
	}
	end := offset + limit
	if end > total {
		end = total
	}
	return map[string]interface{}{"items": items[offset:end], "count": end - offset, "total": total, "observedAt": observedAt}
}

func validResourceName(value string) bool { return len(validation.IsDNS1123Subdomain(value)) == 0 }
func validNamespace(value string) bool    { return len(validation.IsDNS1123Label(value)) == 0 }

// validateListFilters checks the shared filters plus the extra ones a route allows.
func validateListFilters(w http.ResponseWriter, r *http.Request, extra ...string) bool {
	query := r.URL.Query()
	search := query.Get("search")
	if len([]rune(search)) > 100 {
		writeError(w, http.StatusBadRequest, "invalid_search", "Search text must be at most 100 characters.")
		return false
	}
	if namespace := query.Get("namespace"); namespace != "" && len(validation.IsDNS1123Label(namespace)) != 0 {
		writeError(w, http.StatusBadRequest, "invalid_namespace", "Namespace must be a valid Kubernetes namespace name.")
		return false
	}
	if severity := strings.ToLower(strings.TrimSpace(query.Get("severity"))); severity != "" {
		if !oneOf("severity", extra...) || !oneOf(severity, "critical", "high", "medium", "low", "informational") {
			writeError(w, http.StatusBadRequest, "invalid_severity", "Severity must be critical, high, medium, low, or informational.")
			return false
		}
	}
	if verdict := strings.ToUpper(strings.TrimSpace(query.Get("verdict"))); verdict != "" {
		if !oneOf("verdict", extra...) || !oneOf(verdict, analyzer.VerdictSafe, analyzer.VerdictNeedsSteps, analyzer.VerdictBlocked, analyzer.VerdictUnknown) {
			writeError(w, http.StatusBadRequest, "invalid_verdict", "Verdict must be SAFE, NEEDS_STEPS, BLOCKED, or UNKNOWN.")
			return false
		}
	}
	if raw := query.Get("limit"); raw != "" {
		limit, err := strconv.Atoi(raw)
		if err != nil || limit < 1 || limit > 200 {
			writeError(w, http.StatusBadRequest, "invalid_limit", "Limit must be between 1 and 200.")
			return false
		}
	}
	if raw := query.Get("offset"); raw != "" {
		offset, err := strconv.Atoi(raw)
		if err != nil || offset < 0 || offset > 10_000 {
			writeError(w, http.StatusBadRequest, "invalid_offset", "Offset must be between 0 and 10000.")
			return false
		}
	}
	return true
}

func oneOf(value string, allowed ...string) bool {
	for _, candidate := range allowed {
		if value == candidate {
			return true
		}
	}
	return false
}

func severityRank(value string) int {
	switch value {
	case "critical":
		return 0
	case "high":
		return 1
	case "medium":
		return 2
	case "low":
		return 3
	default:
		return 4
	}
}

func writeJSON(w http.ResponseWriter, status int, body interface{}) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]interface{}{"error": map[string]string{"code": code, "message": message}})
}
