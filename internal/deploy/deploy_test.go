package deploy

import (
	"context"
	"errors"
	"testing"
)

type memoryStore struct {
	rows map[string]Record
}

func (m *memoryStore) Find(_ context.Context, key string) (Record, bool, error) {
	row, ok := m.rows[key]
	return row, ok, nil
}

func (m *memoryStore) Insert(_ context.Context, record Record) error {
	if m.rows == nil {
		m.rows = map[string]Record{}
	}
	m.rows[record.IdempotencyKey] = record
	return nil
}

type fakeDispatch struct {
	calls int
	err   error
}

func (f *fakeDispatch) Dispatch(context.Context, string, string, string) (string, string, error) {
	f.calls++
	if f.err != nil {
		return "", "", f.err
	}
	return "100", "https://github.com/acme/web/actions/runs/100", nil
}

func TestDuplicateDispatchDoesNotStartTwice(t *testing.T) {
	store := &memoryStore{}
	dispatcher := &fakeDispatch{}
	input := Input{Key: "deploy-1", ProjectID: "prj", Owner: "acme", Repo: "web", Ref: "main"}
	first, err := Start(context.Background(), store, dispatcher, input)
	if err != nil {
		t.Fatal(err)
	}
	second, err := Start(context.Background(), store, dispatcher, input)
	if err != nil {
		t.Fatal(err)
	}
	if first.ProviderRunID != second.ProviderRunID || dispatcher.calls != 1 {
		t.Fatalf("first %+v second %+v calls %d", first, second, dispatcher.calls)
	}
}

func TestProviderFailureDoesNotCreateRecord(t *testing.T) {
	store := &memoryStore{}
	dispatcher := &fakeDispatch{err: errors.New("workflow missing")}
	_, err := Start(context.Background(), store, dispatcher, Input{Key: "deploy-2", Owner: "acme", Repo: "web", Ref: "main"})
	if err == nil {
		t.Fatal("expected provider error")
	}
	if _, ok, _ := store.Find(context.Background(), "deploy-2"); ok {
		t.Fatal("stored a deployment after the provider failed")
	}
}
