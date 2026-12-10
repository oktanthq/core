package httpapi

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/oktanthq/core/internal/deploy"
	"github.com/oktanthq/core/internal/platform"
)

type workflowDispatcher interface {
	DispatchWorkflow(ctx context.Context, installationID int64, fullName, workflow, ref string) (string, string, error)
}

type startDeploymentRequest struct {
	IdempotencyKey string `json:"idempotency_key"`
	Ref            string `json:"ref"`
	Workflow       string `json:"workflow"`
}

type platformDeployments struct {
	store platform.Store
}

func (p platformDeployments) Find(ctx context.Context, key string) (deploy.Record, bool, error) {
	record, ok, err := p.store.FindDeployment(ctx, key)
	if err != nil || !ok {
		return deploy.Record{}, false, err
	}
	return deploy.Record{
		ID:             record.ID,
		IdempotencyKey: record.Key,
		ProjectID:      record.ProjectID,
		Status:         record.Status,
		ProviderRunID:  record.RunID,
		ProviderRunURL: record.RunURL,
		Environment:    record.Environment,
	}, true, nil
}

func (p platformDeployments) Insert(ctx context.Context, record deploy.Record) error {
	return p.store.InsertDeployment(ctx, platform.DeploymentRecord{
		ID:          record.ID,
		Key:         record.IdempotencyKey,
		ProjectID:   record.ProjectID,
		Status:      record.Status,
		RunID:       record.ProviderRunID,
		RunURL:      record.ProviderRunURL,
		Environment: record.Environment,
	})
}

type installationDispatcher struct {
	client         workflowDispatcher
	installationID int64
	workflow       string
}

func (d installationDispatcher) Dispatch(ctx context.Context, owner, repo, ref string) (string, string, error) {
	return d.client.DispatchWorkflow(ctx, d.installationID, owner+"/"+repo, d.workflow, ref)
}

func (s *Server) startDeployment(w http.ResponseWriter, r *http.Request) {
	if !s.requirePlatform(w) {
		return
	}
	if s.workflow == nil {
		writeError(w, http.StatusServiceUnavailable, "not_ready", "workflow dispatch is not configured")
		return
	}
	orgID := r.PathValue("orgId")
	projectID := r.PathValue("projectId")
	if !validUUID(orgID) || !validUUID(projectID) {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid id")
		return
	}
	if _, ok := s.requireMember(w, r, orgID, platform.RoleAdmin); !ok {
		return
	}
	var body startDeploymentRequest
	if err := decodeJSON(w, r, &body); err != nil {
		writeDecodeError(w, err)
		return
	}
	key := strings.TrimSpace(body.IdempotencyKey)
	ref := strings.TrimSpace(body.Ref)
	workflow := strings.TrimSpace(body.Workflow)
	if workflow == "" {
		workflow = "preview.yml"
	}
	if key == "" || ref == "" || strings.Contains(workflow, "..") {
		writeError(w, http.StatusBadRequest, "invalid_request", "idempotency key, ref, and workflow are required")
		return
	}
	project, err := s.platform.ProjectByID(r.Context(), projectID)
	if err != nil || project.OrganizationID != orgID || project.Repository == nil {
		writeError(w, http.StatusNotFound, "not_found", "project is not in this organization")
		return
	}
	owner, repo, ok := strings.Cut(project.Repository.FullName, "/")
	if !ok || owner == "" || repo == "" {
		writeError(w, http.StatusNotFound, "not_found", "repository is not connected")
		return
	}
	integration, err := s.platform.GitHubIntegration(r.Context(), orgID)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "github is not connected")
		return
	}
	installationID, err := strconv.ParseInt(integration.ExternalAccountID, 10, 64)
	if err != nil || installationID <= 0 {
		writeError(w, http.StatusNotFound, "not_found", "github installation is missing")
		return
	}
	record, err := deploy.Start(r.Context(), platformDeployments{store: s.platform}, installationDispatcher{
		client:         s.workflow,
		installationID: installationID,
		workflow:       workflow,
	}, deploy.Input{
		Key:         key,
		ProjectID:   projectID,
		Owner:       owner,
		Repo:        repo,
		Ref:         ref,
		Environment: "preview",
	})
	if err != nil {
		writeError(w, http.StatusBadGateway, "request_failed", "the workflow did not start")
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{
		"id":               record.ID,
		"status":           record.Status,
		"environment":      record.Environment,
		"provider_run_id":  record.ProviderRunID,
		"provider_run_url": record.ProviderRunURL,
	})
}
