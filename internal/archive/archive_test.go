package archive

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type entry struct {
	name, link string
	typ        byte
}

func tgz(t *testing.T, entries ...entry) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for _, e := range entries {
		h := &tar.Header{Name: e.name, Typeflag: e.typ, Linkname: e.link, Mode: 0o755}
		var body []byte
		if e.typ == tar.TypeReg {
			body = []byte("x")
			h.Size = 1
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		tw.Write(body)
	}
	tw.Close()
	gz.Close()
	return &buf
}

func TestUnpack(t *testing.T) {
	for _, tc := range []struct {
		name    string
		entries []entry
		err     string
	}{
		{"files, dirs and an inside link", []entry{
			{name: "bin/", typ: tar.TypeDir},
			{name: "lib/a", typ: tar.TypeReg},
			{name: "bin/a", link: "../lib/a", typ: tar.TypeSymlink},
			{name: "lib/b", link: "lib/a", typ: tar.TypeLink},
		}, ""},
		{"dot-dot name", []entry{{name: "../evil", typ: tar.TypeReg}}, "leaves the archive"},
		{"absolute name", []entry{{name: "/evil", typ: tar.TypeReg}}, "absolute name"},
		{"link out", []entry{{name: "bin/x", link: "../../x", typ: tar.TypeSymlink}}, "link leaves the archive"},
		{"absolute link", []entry{{name: "bin/x", link: "/etc/passwd", typ: tar.TypeSymlink}}, "absolute link target"},
		{"device", []entry{{name: "dev", typ: tar.TypeChar}}, "unsupported entry type"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			dest := filepath.Join(dir, "dest")
			os.Mkdir(dest, 0o755)
			err := Unpack(tgz(t, tc.entries...), dest)
			if tc.err == "" {
				if err != nil {
					t.Fatal(err)
				}
				if _, err := os.Stat(filepath.Join(dest, "bin", "a")); err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Fatalf("got %v, want %q", err, tc.err)
			}
			if _, err := os.Stat(filepath.Join(dir, "evil")); err == nil {
				t.Fatal("wrote outside dest")
			}
		})
	}
}
