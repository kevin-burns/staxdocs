// Package testsite serves testdata/site and testdata/golden to tests, through os.Root so
// no test can read outside them. Test-only: nothing outside _test.go files imports it.
package testsite

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const base = "https://docs.stackit.cloud"

func repo() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..")
}

func read(dir, rel string) ([]byte, error) {
	root, err := os.OpenRoot(filepath.Join(repo(), dir))
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	return root.ReadFile(rel)
}

// Fetch maps a docs.stackit.cloud URL to its fixture file; "/" paths read index.html.
func Fetch(url string) ([]byte, error) {
	if !strings.HasPrefix(url, base+"/") {
		return nil, fmt.Errorf("not a fixture URL: %s", url)
	}
	rel := strings.TrimPrefix(url, base+"/")
	if rel == "" || strings.HasSuffix(rel, "/") {
		rel += "index.html"
	}
	return read(filepath.Join("testdata", "site"), rel)
}

// Golden reads testdata/golden/<rel>.
func Golden(rel string) ([]byte, error) {
	return read(filepath.Join("testdata", "golden"), rel)
}
