package session

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func TestManageListedSessions(t *testing.T) {
	dir := t.TempDir()
	create := func(name string) *Log {
		log, _, err := Open(filepath.Join(dir, name), "", false, false)
		if err != nil {
			t.Fatal(err)
		}
		if err = log.Append(agent.Message{Role: "user", Content: agent.Text("temporary fixture")}); err != nil {
			t.Fatal(err)
		}
		return log
	}
	active, other := create("--first--"), create("--second--")
	create("unrelated")
	list, err := listProjects(t.Context(), dir)
	if err != nil || len(list) != 2 {
		t.Fatal(list, err)
	}
	for _, item := range list {
		if item.ID == active.ID {
			if err = item.Remove(active); err == nil {
				t.Fatal("removed active session")
			}
			if err = item.Rename(active, "new name"); err != nil || active.Name != "new name" {
				t.Fatal("active state stale", err)
			}
			continue
		}
		if item.ID != other.ID {
			t.Fatal("unexpected session")
		}
		if err = other.Rename("modified"); err != nil {
			t.Fatal(err)
		}
		if err = os.Chtimes(item.Path, item.Modified, item.Modified.Add(-4*time.Second)); err != nil {
			t.Fatal(err)
		}
		if err = item.Remove(active); err == nil {
			t.Fatal("removed modified session")
		}
	}
	list, err = List(t.Context(), filepath.Dir(other.Path))
	if err != nil || len(list) != 1 {
		t.Fatal(err)
	}
	if err = list[0].Remove(active); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(active.Path); err != nil {
		t.Fatal(err)
	}
}
