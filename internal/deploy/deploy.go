// Package deploy starts one CI workflow run and records it once.
package deploy

import (
	"context"
	"errors"
)

var ErrProvider = errors.New("provider failed")

// Record is a deployment associated with a provider run.
type Record struct {
	ID             string
	IdempotencyKey string
	ProjectID      string
	Status         string
	ProviderRunID  string
	ProviderRunURL string
	Environment    string
}

// Store remembers deployments. Insert must be a no-op when the key exists.
type Store interface {
	Find(ctx context.Context, key string) (Record, bool, error)
	Insert(ctx context.Context, record Record) error
}

// Dispatcher starts a non-production workflow. A failure must not create a record.
type Dispatcher interface {
	Dispatch(ctx context.Context, owner, repo, ref string) (runID, runURL string, err error)
}

// Input is a request to start a deployment.
type Input struct {
	Key         string
	ProjectID   string
	Owner       string
	Repo        string
	Ref         string
	Environment string
}

// Start returns the existing record for a duplicate key and does not insert when dispatch fails.
func Start(ctx context.Context, store Store, dispatcher Dispatcher, input Input) (Record, error) {
	if existing, ok, err := store.Find(ctx, input.Key); err != nil || ok {
		return existing, err
	}
	runID, runURL, err := dispatcher.Dispatch(ctx, input.Owner, input.Repo, input.Ref)
	if err != nil {
		return Record{}, err
	}
	record := Record{
		ID:             input.Key,
		IdempotencyKey: input.Key,
		ProjectID:      input.ProjectID,
		Status:         "queued",
		ProviderRunID:  runID,
		ProviderRunURL: runURL,
		Environment:    input.Environment,
	}
	if err := store.Insert(ctx, record); err != nil {
		return Record{}, err
	}
	return record, nil
}
