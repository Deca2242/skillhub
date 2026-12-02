// Package contenthash computes the computedHash of the project
// skills-lock.json of npx skills 1.9.x (docs/research/project-scope.md 4.3):
// a SHA-256 over the files of a skill folder, which is not a git tree hash.
// It normalizes CRLF, so it must not be used alone to protect an undo:
// treehash covers modes and exact bytes.
package contenthash

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// ErrNotRegular reports a folder entry that is neither a regular file nor a
// folder.
var ErrNotRegular = errors.New("contenthash: entry is neither a regular file nor a folder")

// File is one file of a skill; Path is relative to the skill, with "/".
type File struct {
	Path    string
	Content []byte
}

// Excluded reports whether npx skills leaves name out of the copy and of the
// hash.
func Excluded(name string, isDir bool) bool {
	if isDir {
		return name == ".git" || name == "__pycache__" || name == "__pypackages__"
	}
	return name == "metadata.json"
}

// Hash returns the hash of files: CRLF becomes LF unless the content has a
// NUL, files sort by the UTF-8 bytes of their path, and for each one the hash
// takes the path, 0x00, the decimal length of the normalized content, 0x00
// and the content.
func Hash(files []File) string {
	type item struct{ path, data []byte }
	items := make([]item, 0, len(files))
	for _, f := range files {
		data := f.Content
		if !bytes.Contains(data, []byte{0}) {
			data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
		}
		items = append(items, item{[]byte(strings.ReplaceAll(f.Path, `\`, "/")), data})
	}
	slices.SortFunc(items, func(a, b item) int { return bytes.Compare(a.path, b.path) })
	h := sha256.New()
	for _, it := range items {
		h.Write(it.path)
		h.Write([]byte{0})
		h.Write([]byte(strconv.Itoa(len(it.data))))
		h.Write([]byte{0})
		h.Write(it.data)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// Dir hashes the folder root. It does not follow links: a link inside the
// folder is ErrNotRegular (the copies skillhub hashes hold none).
func Dir(root string) (string, error) {
	var files []File
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p == root {
			return nil
		}
		if Excluded(d.Name(), d.IsDir()) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		switch {
		case d.IsDir():
			return nil
		case d.Type().IsRegular():
			data, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(root, p)
			if err != nil {
				return err
			}
			files = append(files, File{Path: filepath.ToSlash(rel), Content: data})
			return nil
		}
		return fmt.Errorf("%w: %s", ErrNotRegular, p)
	})
	if err != nil {
		return "", err
	}
	return Hash(files), nil
}
