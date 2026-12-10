package httpapi

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
)

// ReviewRecord is a read-only pull request review queued for Codehound.
type ReviewRecord struct {
	DeliveryID   string
	OrgID        string
	RepoFullName string
	Number       int
	SHA          string
	Status       string
}

// ReviewStore resolves a GitHub delivery to one organization and stores the review.
type ReviewStore interface {
	OrgByInstallation(installationID string) (string, error)
	OrgByRepository(fullName string) (string, error)
	SeenDelivery(deliveryID string) (bool, error)
	SaveReview(record ReviewRecord) error
}

type pullWebhook struct {
	Action       string `json:"action"`
	Installation struct {
		ID int64 `json:"id"`
	} `json:"installation"`
	Repository struct {
		FullName string `json:"full_name"`
	} `json:"repository"`
	PullRequest struct {
		Number int  `json:"number"`
		Draft  bool `json:"draft"`
		Head   struct {
			SHA string `json:"sha"`
		} `json:"head"`
	} `json:"pull_request"`
}

func (s *Server) githubWebhook(w http.ResponseWriter, r *http.Request) {
	if s.webhookSecret == "" || s.reviews == nil {
		writeError(w, http.StatusServiceUnavailable, "not_ready", "github webhook is not configured")
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid body")
		return
	}
	if !validGitHubSignature(s.webhookSecret, body, r.Header.Get("X-Hub-Signature-256")) {
		writeError(w, http.StatusUnauthorized, "unauthorized", "invalid signature")
		return
	}
	deliveryID := strings.TrimSpace(r.Header.Get("X-GitHub-Delivery"))
	if deliveryID == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "missing delivery id")
		return
	}
	if !strings.EqualFold(r.Header.Get("X-GitHub-Event"), "pull_request") {
		writeJSON(w, http.StatusAccepted, map[string]string{"status": "ignored"})
		return
	}
	seen, err := s.reviews.SeenDelivery(deliveryID)
	if err != nil {
		writeStoreError(w, s.logger, err)
		return
	}
	if seen {
		writeJSON(w, http.StatusOK, map[string]string{"status": "duplicate"})
		return
	}

	var payload pullWebhook
	if err := json.Unmarshal(body, &payload); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "invalid payload")
		return
	}
	installationID := strconv.FormatInt(payload.Installation.ID, 10)
	if payload.Installation.ID == 0 || payload.Repository.FullName == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "installation and repository are required")
		return
	}
	orgID, err := s.reviews.OrgByInstallation(installationID)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "installation is not connected")
		return
	}
	repoOrg, err := s.reviews.OrgByRepository(payload.Repository.FullName)
	if err != nil || repoOrg != orgID {
		writeError(w, http.StatusForbidden, "forbidden", "repository is not in this organization")
		return
	}
	if payload.PullRequest.Draft || !reviewablePullAction(payload.Action) {
		_ = s.reviews.SaveReview(ReviewRecord{DeliveryID: deliveryID, OrgID: orgID, RepoFullName: payload.Repository.FullName, Status: "ignored"})
		writeJSON(w, http.StatusAccepted, map[string]string{"status": "ignored"})
		return
	}
	if err := s.reviews.SaveReview(ReviewRecord{
		DeliveryID:   deliveryID,
		OrgID:        orgID,
		RepoFullName: payload.Repository.FullName,
		Number:       payload.PullRequest.Number,
		SHA:          payload.PullRequest.Head.SHA,
		Status:       "queued",
	}); err != nil {
		writeStoreError(w, s.logger, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "queued"})
}

func reviewablePullAction(action string) bool {
	switch action {
	case "opened", "synchronize", "reopened", "ready_for_review":
		return true
	default:
		return false
	}
}

func validGitHubSignature(secret string, body []byte, header string) bool {
	const prefix = "sha256="
	if !strings.HasPrefix(header, prefix) {
		return false
	}
	got, err := hex.DecodeString(strings.TrimPrefix(header, prefix))
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write(body)
	return hmac.Equal(mac.Sum(nil), got)
}

// errInstallationNotFound is returned by review stores when the installation is unknown.
var errInstallationNotFound = errors.New("installation not found")
