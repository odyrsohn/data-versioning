package saga

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// ErrNotFound is returned by Load when no checkpoint exists for the ID.
var ErrNotFound = errors.New("saga not found")

// FileStore is a durable checkpoint store backed by one JSON file per saga,
// written atomically (temp file + rename). In production the directory sits
// on a persistent volume (EFS); the same interface admits a DynamoDB store.
type FileStore struct {
	dir string
	mu  sync.Mutex
}

func NewFileStore(dir string) (*FileStore, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, fmt.Errorf("create checkpoint dir: %w", err)
	}
	return &FileStore{dir: dir}, nil
}

func (f *FileStore) path(id string) string {
	// IDs come from external requests: never let them traverse paths.
	safe := strings.NewReplacer("/", "_", "\\", "_", "..", "_").Replace(id)
	return filepath.Join(f.dir, safe+".json")
}

func (f *FileStore) Save(s *Saga) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	tmp := f.path(s.ID) + ".tmp"
	if err := os.WriteFile(tmp, data, 0o640); err != nil {
		return err
	}
	return os.Rename(tmp, f.path(s.ID)) // atomic on POSIX
}

func (f *FileStore) Load(id string) (*Saga, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	data, err := os.ReadFile(f.path(id))
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	var s Saga
	if err := json.Unmarshal(data, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

func (f *FileStore) ListIncomplete() ([]*Saga, error) {
	f.mu.Lock()
	entries, err := os.ReadDir(f.dir)
	f.mu.Unlock()
	if err != nil {
		return nil, err
	}

	var out []*Saga
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		s, err := f.Load(strings.TrimSuffix(e.Name(), ".json"))
		if err != nil {
			continue // unreadable checkpoint: skip, retained on disk for forensics
		}
		if s.Status != StatusCompleted {
			out = append(out, s)
		}
	}
	return out, nil
}
