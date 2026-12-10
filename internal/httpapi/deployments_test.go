package httpapi

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/oktanthq/core/internal/auth"
	"github.com/oktanthq/core/internal/platform"
	"github.com/oktanthq/core/internal/project"
)

type fakeWorkflow struct {
	calls int
	err   error
}

func (f *fakeWorkflow) DispatchWorkflow(context.Context, int64, string, string, string) (string, string, error) {
	f.calls++
	if f.err != nil {
		return "", "", f.err
	}
	return "100", "https://github.com/acme/web/actions/runs/100", nil
}

func TestPreviewDeploymentDedupesAndSkipsFailedRuns(t *testing.T) {
	env := newScanEnv(t)
	workflow := &fakeWorkflow{}
	handler := deployHandler(t, env, workflow)
	integ := seedGitHub(t, env.store)
	created, err := env.store.CreateProject(t.Context(), platform.CreateProjectInput{
		OrganizationID: orgID,
		CreatedBy:      userID,
		Name:           "Web",
		IntegrationID:  integ.ID,
		Repo:           platform.CreateRepoInput{FullName: "acme/web", DefaultBranch: "main"},
	})
	if err != nil {
		t.Fatal(err)
	}
	path := "/v1/orgs/" + orgID + "/projects/" + created.ID + "/deployments"
	body := `{"idempotency_key":"deploy-1","ref":"main","workflow":"preview.yml"}`
	first := authedJSON(t, handler, http.MethodPost, path, body)
	if first.Code != http.StatusAccepted {
		t.Fatalf("status = %d body %s", first.Code, first.Body.String())
	}
	second := authedJSON(t, handler, http.MethodPost, path, body)
	if second.Code != http.StatusAccepted || workflow.calls != 1 {
		t.Fatalf("duplicate status %d calls %d body %s", second.Code, workflow.calls, second.Body.String())
	}
	stored, ok, err := env.store.FindDeployment(t.Context(), "deploy-1")
	if err != nil || !ok || stored.RunID != "100" || stored.Environment != "preview" {
		t.Fatalf("stored ok=%v err=%v record=%+v", ok, err, stored)
	}

	workflow.err = context.Canceled
	failed := authedJSON(t, handler, http.MethodPost, path, `{"idempotency_key":"deploy-2","ref":"main","workflow":"preview.yml"}`)
	if failed.Code != http.StatusBadGateway {
		t.Fatalf("failure status = %d", failed.Code)
	}
	if _, ok, _ := env.store.FindDeployment(t.Context(), "deploy-2"); ok {
		t.Fatal("stored a deployment after the provider failed")
	}

	other := "/v1/orgs/dddddddd-dddd-dddd-dddd-dddddddddddd/projects/" + created.ID + "/deployments"
	isolated := authedJSON(t, handler, http.MethodPost, other, body)
	if isolated.Code != http.StatusForbidden && isolated.Code != http.StatusNotFound {
		t.Fatalf("other org status = %d body %s", isolated.Code, isolated.Body.String())
	}
}

func deployHandler(t *testing.T, env *scanEnv, workflow workflowDispatcher) http.Handler {
	t.Helper()
	verifier, err := auth.NewVerifier(auth.Options{
		JWTSecret: handlerSecret,
		Audience:  "authenticated",
		Now:       func() time.Time { return env.now },
	})
	if err != nil {
		t.Fatal(err)
	}
	return New(Options{
		Projects: project.NewMemoryStore(),
		Platform: env.store,
		Verifier: verifier,
		GitHub:   env.github,
		Workflow: workflow,
		Now:      func() time.Time { return env.now },
	})
}
