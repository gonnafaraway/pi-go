package preferences

import (
	"bytes"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/google/uuid"
)

func TestDeviceIDIsStable(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.json")
	if err := os.WriteFile(path, []byte(`{"keep":"value"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var ids [6]string
	for i := range ids {
		wg.Go(func() {
			id, err := DeviceID(t.Context(), dir)
			if err != nil {
				t.Error(err)
			}
			ids[i] = id
		})
	}
	wg.Wait()
	for _, id := range ids {
		if id != ids[0] || uuid.Validate(id) != nil {
			t.Fatal("device changed across calls")
		}
	}
	raw, err := os.ReadFile(path)
	if err != nil || !bytes.Contains(raw, []byte("value")) {
		t.Fatal("lost unrelated setting", err)
	}
	if err := Set(t.Context(), dir, "deviceId", "incorrect"); err != nil {
		t.Fatal(err)
	}
	if _, err := DeviceID(t.Context(), dir); err == nil {
		t.Fatal("accepted invalid UUID")
	}
}
