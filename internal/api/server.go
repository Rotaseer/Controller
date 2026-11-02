package api

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/riseagain-digital/credential-rotation-readiness-poc/internal/model"
	"k8s.io/apimachinery/pkg/util/validation"
)

type SnapshotReader interface {
	Snapshot() model.Snapshot
}

type Server struct {
	reader  SnapshotReader
	webRoot string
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
	mux.HandleFunc("GET /api/v1/settings", s.settings)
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
	if !validateListFilters(w, r, false) {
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
	if !validateListFilters(w, r, false) {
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
	if !validateListFilters(w, r, true) {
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
	snapshot := s.reader.Snapshot()
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"connectionStatus":       snapshot.Collection.State,
		"eso":                    snapshot.ESO,
		"namespaceCount":         snapshot.Collection.NamespaceCount,
		"namespaces":             snapshot.Collection.Namespaces,
		"supportedResourceTypes": []string{"ExternalSecret", "SecretStore", "ClusterSecretStore", "Deployment", "StatefulSet", "DaemonSet", "Job", "CronJob", "Pod"},
		"permissions":            map[string]interface{}{"mode": "read-only", "secretObjectsRequested": false, "mutationsEnabled": false},
		"observedAt":             snapshot.CollectedAt,
	})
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

func validateListFilters(w http.ResponseWriter, r *http.Request, allowSeverity bool) bool {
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
		if !allowSeverity || !oneOf(severity, "critical", "high", "medium", "low", "informational") {
			writeError(w, http.StatusBadRequest, "invalid_severity", "Severity must be critical, high, medium, low, or informational.")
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
