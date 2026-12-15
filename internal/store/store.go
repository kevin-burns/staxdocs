// Package store is the local cache of extracted pages, the catalogue, the crawl state and
// one prebuilt index per language. It implements lookup.Store.
//
// The on-disk layout and JSON are the Python reference's, byte for byte, so either binary
// reads the other's cache: pages/<path>/index.json, catalogue.json, crawl.json. The index
// files (index-<lang>.gob) are Go-only. Fetched documentation lives here and only here,
// never in the repo.
//
// Page paths come from the sitemap, which is input we do not control. Every path is
// validated, and all file access goes through an *os.Root, which refuses anything that
// would leave the store directory.
package store

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/kevin-burns/staxdocs/contract"
	"github.com/kevin-burns/staxdocs/internal/lookup"
)

const (
	dirPerm  = 0o750
	filePerm = 0o600

	pagesDir      = "pages"
	pageFile      = "index.json"
	catalogueFile = "catalogue.json"
	crawlFile     = "crawl.json"
)

// Store is a cache directory. Safe for concurrent use: writes go to a uniquely named
// temp file and are renamed into place, so readers see a whole file or none.
type Store struct {
	root *os.Root
}

var _ lookup.Store = (*Store)(nil)

// DefaultRoot is where the cache lives unless told otherwise: STAXDOCS_CACHE, else
// ~/Library/Caches/staxdocs on macOS, else $XDG_CACHE_HOME/staxdocs, else ~/.cache/staxdocs.
func DefaultRoot() (string, error) {
	if env := os.Getenv("STAXDOCS_CACHE"); env != "" {
		return env, nil
	}
	if runtime.GOOS == "darwin" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, "Library", "Caches", "staxdocs"), nil
	}
	if xdg := os.Getenv("XDG_CACHE_HOME"); xdg != "" {
		return filepath.Join(xdg, "staxdocs"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".cache", "staxdocs"), nil
}

// Open opens the store at root, creating the directory if it does not exist.
func Open(root string) (*Store, error) {
	if err := os.MkdirAll(root, dirPerm); err != nil {
		return nil, err
	}
	r, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	return &Store{root: r}, nil
}

// Close releases the directory handle.
func (s *Store) Close() error { return s.root.Close() }

// pageName maps a URL path to the file holding its page, relative to the store root.
// Rejects what the Python reference rejects: no leading "/", "." or ".." segments, "\".
// The error wraps lookup.ErrUnsafePath. Paths are raw, as in the sitemap: a "%2E%2E" segment
// is an ordinary directory name here, never decoded.
// "/a/b" and "/a/b/" are the same page; "/" is the root page.
func pageName(p string) (string, error) {
	if !strings.HasPrefix(p, "/") || strings.Contains(p, `\`) {
		return "", fmt.Errorf("%w %q", lookup.ErrUnsafePath, p)
	}
	var parts []string
	for seg := range strings.SplitSeq(p, "/") {
		if seg == "." || seg == ".." {
			return "", fmt.Errorf("%w %q", lookup.ErrUnsafePath, p)
		}
		if seg != "" {
			parts = append(parts, seg)
		}
	}
	return path.Join(append(append([]string{pagesDir}, parts...), pageFile)...), nil
}

// -- pages ---------------------------------------------------------------------------------

// storedFile is lookup.Stored as persisted: key order is the Python dataclass order, and
// absent validators are null.
type storedFile struct {
	Page         contract.Page `json:"page"`
	Retrieved    string        `json:"retrieved"`
	ETag         *string       `json:"etag"`
	LastModified *string       `json:"last_modified"`
	Extractor    int           `json:"extractor"`
}

func nullable(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func (f storedFile) stored() lookup.Stored {
	st := lookup.Stored{Page: f.Page, Retrieved: f.Retrieved, Extractor: f.Extractor}
	if f.ETag != nil {
		st.ETag = *f.ETag
	}
	if f.LastModified != nil {
		st.LastModified = *f.LastModified
	}
	return st
}

// normalise makes nil slices and maps empty: the contract writes [] and {}, never null.
func normalise(p contract.Page) contract.Page {
	if p.Alternates == nil {
		p.Alternates = map[string]string{}
	}
	secs := make([]contract.Section, len(p.Sections))
	for i, sec := range p.Sections {
		if sec.Links == nil {
			sec.Links = []string{}
		}
		secs[i] = sec
	}
	p.Sections = secs
	return p
}

func (s *Store) Get(p string) (*lookup.Stored, error) {
	name, err := pageName(p)
	if err != nil {
		return nil, err
	}
	return s.readPage(name)
}

func (s *Store) readPage(name string) (*lookup.Stored, error) {
	var f storedFile
	ok, err := s.readJSON(name, &f)
	if err != nil || !ok {
		return nil, err
	}
	st := f.stored()
	return &st, nil
}

func (s *Store) Put(p string, st lookup.Stored) error {
	name, err := pageName(p)
	if err != nil {
		return err
	}
	return s.writeJSON(name, storedFile{
		Page:         normalise(st.Page),
		Retrieved:    st.Retrieved,
		ETag:         nullable(st.ETag),
		LastModified: nullable(st.LastModified),
		Extractor:    st.Extractor,
	})
}

// All returns stored pages whose URL locale is lang (contract §1), NOT whose content
// language is: untranslated English fallbacks live under /de/. Order is the walk order,
// which is the Python reference's: component by component, so "/a/b/" sorts before
// "/a/index.json" siblings and "/a/" before "/a-b/".
func (s *Store) All(lang string) ([]lookup.Stored, error) {
	var out []lookup.Stored
	err := fs.WalkDir(s.root.FS(), pagesDir, func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) && name == pagesDir {
				return fs.SkipAll // no pages yet
			}
			return err
		}
		if d.IsDir() || d.Name() != pageFile {
			return nil
		}
		rel := "/"
		if dir := path.Dir(name); dir != pagesDir {
			rel = "/" + strings.TrimPrefix(dir, pagesDir+"/") + "/"
		}
		if locale(rel) != lang {
			return nil
		}
		st, err := s.readPage(name)
		if err != nil {
			return err
		}
		if st != nil {
			out = append(out, *st)
		}
		return nil
	})
	return out, err
}

func locale(rel string) string {
	if strings.HasPrefix(rel, "/de/") {
		return "de"
	}
	return "en"
}

// -- catalogue and crawl state --------------------------------------------------------------

type catalogueDoc struct {
	Retrieved string                    `json:"retrieved"`
	Entries   []contract.CatalogueEntry `json:"entries"`
	Excluded  []string                  `json:"excluded"`
}

func (s *Store) Catalogue() (*contract.Catalogue, string, error) {
	var d catalogueDoc
	ok, err := s.readJSON(catalogueFile, &d)
	if err != nil || !ok {
		return nil, "", err
	}
	return &contract.Catalogue{Entries: d.Entries, Excluded: d.Excluded}, d.Retrieved, nil
}

func (s *Store) PutCatalogue(cat contract.Catalogue, retrieved string) error {
	if cat.Entries == nil {
		cat.Entries = []contract.CatalogueEntry{}
	}
	if cat.Excluded == nil {
		cat.Excluded = []string{}
	}
	return s.writeJSON(catalogueFile, catalogueDoc{Retrieved: retrieved, Entries: cat.Entries, Excluded: cat.Excluded})
}

type crawlDoc struct {
	Started  string   `json:"started"`
	Complete bool     `json:"complete"`
	Langs    []string `json:"langs"` // absent in caches from before they were recorded: covers none
}

func (s *Store) Crawl() (*lookup.Crawl, error) {
	var d crawlDoc
	ok, err := s.readJSON(crawlFile, &d)
	if err != nil || !ok {
		return nil, err
	}
	return &lookup.Crawl{Started: d.Started, Complete: d.Complete, Langs: d.Langs}, nil
}

func (s *Store) PutCrawl(c lookup.Crawl) error {
	langs := c.Langs
	if langs == nil {
		langs = []string{} // the contract writes [], never null
	}
	return s.writeJSON(crawlFile, crawlDoc{Started: c.Started, Complete: c.Complete, Langs: langs})
}

// -- file access ------------------------------------------------------------------------------

// readJSON decodes name into v. ok is false when the file does not exist.
func (s *Store) readJSON(name string, v any) (ok bool, err error) {
	data, err := s.root.ReadFile(name)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := json.Unmarshal(data, v); err != nil {
		return false, fmt.Errorf("%s: %w", name, err)
	}
	return true, nil
}

func (s *Store) writeJSON(name string, v any) error {
	var buf bytes.Buffer
	if err := contract.Encode(&buf, v); err != nil {
		return err
	}
	return s.writeFile(name, buf.Bytes())
}

// writeFile writes to a uniquely named temp file beside name and renames it into place, so
// an interrupted crawl never leaves half a page, and concurrent writers never share a temp
// file. The temp file is removed if anything fails.
func (s *Store) writeFile(name string, data []byte) (err error) {
	dir := path.Dir(name)
	if err := s.root.MkdirAll(dir, dirPerm); err != nil {
		return err
	}
	var suffix [8]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return err
	}
	tmp := path.Join(dir, ".tmp-"+hex.EncodeToString(suffix[:]))
	f, err := s.root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, filePerm)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, s.root.Remove(tmp))
		}
	}()
	if _, err = f.Write(data); err != nil {
		return errors.Join(err, f.Close())
	}
	if err = f.Close(); err != nil {
		return err
	}
	return s.root.Rename(tmp, name)
}
