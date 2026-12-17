package storage

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
)

// The properties that record the raw files rows were parsed from: the file
// and its SHA-256 for rows of one file, or a JSON array of SourceFile for
// rows of several. The Iceberg Writer puts them in a snapshot summary; the
// files Writer puts them in a Parquet file's key-value metadata (SourceProps).
const (
	PropSourceFile   = "sfg.source-file"
	PropSourceSHA256 = "sfg.source-sha256"
	PropSourceFiles  = "sfg.source-files"
)

// A SourceFile is a raw file rows were parsed from. FileType is the file
// type the Reader read it as (e.g. NOV770), when it knows; it is not
// recorded in the properties (SourceProps), so it is empty in SourceFiles
// read back.
type SourceFile struct {
	Path     string `json:"path"`
	SHA256   string `json:"sha256"`
	FileType string `json:"-"`
}

// HashFile is the file at path with its hex SHA-256.
func HashFile(path string) (SourceFile, error) {
	f, err := os.Open(path)
	if err != nil {
		return SourceFile{}, err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return SourceFile{}, fmt.Errorf("hashing %s: %w", path, err)
	}
	return SourceFile{Path: path, SHA256: hex.EncodeToString(h.Sum(nil))}, nil
}

// SourceProps are the properties recording files, already hashed: one as
// PropSourceFile and PropSourceSHA256, several as a JSON array in
// PropSourceFiles; none is no properties.
func SourceProps(files ...SourceFile) map[string]string {
	switch len(files) {
	case 0:
		return nil
	case 1:
		return map[string]string{PropSourceFile: files[0].Path, PropSourceSHA256: files[0].SHA256}
	}
	b, _ := json.Marshal(files) // strings only: cannot fail
	return map[string]string{PropSourceFiles: string(b)}
}

// SourcesOf reads back the files SourceProps recorded in props, looked up
// with get (which reports whether a key is present); nil when none are.
func SourcesOf(get func(key string) (string, bool)) ([]SourceFile, error) {
	if v, ok := get(PropSourceFiles); ok {
		var files []SourceFile
		if err := json.Unmarshal([]byte(v), &files); err != nil {
			return nil, fmt.Errorf("%s: %w", PropSourceFiles, err)
		}
		return files, nil
	}
	path, ok1 := get(PropSourceFile)
	sha, ok2 := get(PropSourceSHA256)
	if !ok1 && !ok2 {
		return nil, nil
	}
	return []SourceFile{{Path: path, SHA256: sha}}, nil
}
