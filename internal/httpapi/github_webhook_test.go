package httpapi

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/oktanthq/core/internal/project"
)

type memoryReviews struct {
	installationOrg map[string]string
	repoOrg         map[string]string
	seen            map[string]ReviewRecord
}

func (m *memoryReviews) OrgByInstallation(installationID string) (string, error) {
	org, ok := m.installationOrg[installationID]
	if !ok {
		return "", errInstallationNotFound
	}
	return org, nil
}

func (m *memoryReviews) OrgByRepository(fullName string) (string, error) {
	org, ok := m.repoOrg[fullName]
	if !ok {
		return "", errInstallationNotFound
	}
	return org, nil
}

func (m *memoryReviews) SeenDelivery(deliveryID string) (bool, error) {
	_, ok := m.seen[deliveryID]
	return ok, nil
}

func (m *memoryReviews) SaveReview(record ReviewRecord) error {
	if m.seen == nil {
		m.seen = map[string]ReviewRecord{}
	}
	m.seen[record.DeliveryID] = record
	return nil
}

func signedWebhook(t *testing.T, secret, body string) *http.Request {
	t.Helper()
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(body))
	req := httptest.NewRequest(http.MethodPost, "/v1/integrations/github/webhook", strings.NewReader(body))
	req.Header.Set("X-Hub-Signature-256", "sha256="+hex.EncodeToString(mac.Sum(nil)))
	req.Header.Set("X-GitHub-Event", "pull_request")
	req.Header.Set("X-GitHub-Delivery", "delivery-1")
	return req
}

func webhookServer(reviews ReviewStore) *Server {
	return New(Options{
		Projects:      project.NewMemoryStore(),
		WebhookSecret: "webhook-secret",
		Reviews:       reviews,
	})
}

func TestGitHubWebhookQueuesReadOnlyReview(t *testing.T) {
	reviews := &memoryReviews{
		installationOrg: map[string]string{"42": orgID},
		repoOrg:         map[string]string{"acme/web": orgID},
	}
	body := `{"action":"opened","installation":{"id":42},"repository":{"full_name":"acme/web"},"pull_request":{"number":7,"draft":false,"head":{"sha":"abc123"}}}`
	req := signedWebhook(t, "webhook-secret", body)
	rec := httptest.NewRecorder()
	webhookServer(reviews).ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d body %s", rec.Code, rec.Body.String())
	}
	saved := reviews.seen["delivery-1"]
	if saved.Status != "queued" || saved.OrgID != orgID || saved.Number != 7 {
		t.Fatalf("saved = %+v", saved)
	}

	again := httptest.NewRecorder()
	webhookServer(reviews).ServeHTTP(again, signedWebhook(t, "webhook-secret", body))
	if again.Code != http.StatusOK || !strings.Contains(again.Body.String(), "duplicate") {
		t.Fatalf("duplicate status = %d body %s", again.Code, again.Body.String())
	}
	if len(reviews.seen) != 1 {
		t.Fatalf("deliveries = %d", len(reviews.seen))
	}
}

func TestGitHubWebhookRejectsBadSignatureAndOtherTenant(t *testing.T) {
	reviews := &memoryReviews{
		installationOrg: map[string]string{"42": orgID},
		repoOrg:         map[string]string{"acme/web": "other-org"},
	}
	body := `{"action":"opened","installation":{"id":42},"repository":{"full_name":"acme/web"},"pull_request":{"number":7,"head":{"sha":"abc123"}}}`
	bad := signedWebhook(t, "other-secret", body)
	rec := httptest.NewRecorder()
	webhookServer(reviews).ServeHTTP(rec, bad)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("signature status = %d", rec.Code)
	}

	req := signedWebhook(t, "webhook-secret", body)
	rec = httptest.NewRecorder()
	webhookServer(reviews).ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("tenant status = %d body %s", rec.Code, rec.Body.String())
	}
	if len(reviews.seen) != 0 {
		t.Fatalf("stored a review for the wrong organization")
	}
}
