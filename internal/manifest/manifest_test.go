package manifest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A format 1 manifest written before components had "share" still reads,
// and a manifest written now always has the field, an empty list at least.
func TestShareIsOptionalOnReadAndNeverNullOnWrite(t *testing.T) {
	home := t.TempDir()
	old := `{"format": 1, "home": "/h", "release": "1", "previous_release": "", "platform": "p",
  "source": "dir:/d", "installed_at": "t", "components": [{"name": "centurion", "version": "1",
  "repo": "r", "tag": "v1", "file": "f", "sha256": "s", "bin": ["centurion"]}]}`
	os.WriteFile(filepath.Join(home, Name), []byte(old), 0o644)
	m, err := Read(home)
	if err != nil || len(m.Components) != 1 || len(m.Components[0].Share) != 0 {
		t.Fatalf("%+v %v", m, err)
	}
	if err := Write(home, m); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(home, Name))
	if !strings.Contains(string(data), `"share": []`) {
		t.Fatalf("manifest.json:\n%s", data)
	}
}
