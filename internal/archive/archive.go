// Package archive unpacks a component's gzipped tar into a directory,
// refusing any entry that would land outside it.
package archive

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Unpack reads a gzipped tar from r into dest, which must exist. Regular
// files, directories, and symbolic and hard links that stay inside dest are
// unpacked; absolute names, names with "..", links that leave dest and
// every other entry type are refused.
func Unpack(r io.Reader, dest string) error {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return fmt.Errorf("read gzip: %w", err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("read tar: %w", err)
		}
		name, err := inside(hdr.Name)
		if err != nil {
			return err
		}
		if name == "." {
			continue
		}
		target := filepath.Join(dest, filepath.FromSlash(name))
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return fmt.Errorf("unpack %s: %w", hdr.Name, err)
			}
		case tar.TypeReg:
			if err := writeFile(target, tr, os.FileMode(hdr.Mode)&0o777); err != nil {
				return fmt.Errorf("unpack %s: %w", hdr.Name, err)
			}
		case tar.TypeSymlink:
			if path.IsAbs(hdr.Linkname) {
				return fmt.Errorf("unpack %s: absolute link target %s", hdr.Name, hdr.Linkname)
			}
			if _, err := inside(path.Join(path.Dir(name), hdr.Linkname)); err != nil {
				return fmt.Errorf("unpack %s: link leaves the archive: %s", hdr.Name, hdr.Linkname)
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return fmt.Errorf("unpack %s: %w", hdr.Name, err)
			}
			if err := os.Symlink(hdr.Linkname, target); err != nil {
				return fmt.Errorf("unpack %s: %w", hdr.Name, err)
			}
		case tar.TypeLink:
			src, err := inside(hdr.Linkname)
			if err != nil {
				return fmt.Errorf("unpack %s: %w", hdr.Name, err)
			}
			if err := os.Link(filepath.Join(dest, filepath.FromSlash(src)), target); err != nil {
				return fmt.Errorf("unpack %s: %w", hdr.Name, err)
			}
		case tar.TypeXGlobalHeader:
			continue
		default:
			return fmt.Errorf("unpack %s: unsupported entry type %q", hdr.Name, hdr.Typeflag)
		}
	}
}

// inside cleans an archive name and refuses one that is absolute or climbs
// out with "..".
func inside(name string) (string, error) {
	if path.IsAbs(name) {
		return "", fmt.Errorf("absolute name in archive: %s", name)
	}
	clean := path.Clean(name)
	if clean == ".." || strings.HasPrefix(clean, "../") {
		return "", fmt.Errorf("name leaves the archive: %s", name)
	}
	return clean, nil
}

func writeFile(target string, r io.Reader, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, r); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
