package httpapi

import (
	"context"
	"sync"

	"github.com/oktanthq/core/internal/platform"
)

type orgLookup interface {
	OrgByInstallation(ctx context.Context, installationID string) (string, error)
	OrgByRepository(ctx context.Context, fullName string) (string, error)
}

// PlatformReviews resolves installations through the platform store and deduplicates in memory.
type PlatformReviews struct {
	lookup orgLookup
	mu     sync.Mutex
	seen   map[string]ReviewRecord
}

// NewPlatformReviews returns a read-only review queue.
func NewPlatformReviews(lookup orgLookup) *PlatformReviews {
	return &PlatformReviews{lookup: lookup, seen: map[string]ReviewRecord{}}
}

func (s *PlatformReviews) OrgByInstallation(installationID string) (string, error) {
	orgID, err := s.lookup.OrgByInstallation(context.Background(), installationID)
	if err != nil {
		return "", errInstallationNotFound
	}
	return orgID, nil
}

func (s *PlatformReviews) OrgByRepository(fullName string) (string, error) {
	orgID, err := s.lookup.OrgByRepository(context.Background(), fullName)
	if err != nil {
		return "", errInstallationNotFound
	}
	return orgID, nil
}

func (s *PlatformReviews) SeenDelivery(deliveryID string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.seen[deliveryID]
	return ok, nil
}

func (s *PlatformReviews) SaveReview(record ReviewRecord) error {
	if persister, ok := s.lookup.(interface {
		SavePullReview(ctx context.Context, fullName string, number int, sha, status, deliveryID string) error
	}); ok && record.Status == "queued" {
		if err := persister.SavePullReview(context.Background(), record.RepoFullName, record.Number, record.SHA, record.Status, record.DeliveryID); err != nil {
			return err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seen[record.DeliveryID] = record
	return nil
}

var _ ReviewStore = (*PlatformReviews)(nil)
var _ orgLookup = (*platform.MemoryStore)(nil)
