package store

import (
	"bytes"
	"encoding/gob"
	"errors"
	"fmt"
	"io/fs"

	"github.com/kevin-burns/staxdocs/internal/index"
)

// indexMagic and indexFormat head every index file. Bump indexFormat when index.Index
// changes meaning (gob would happily decode a renamed field into nothing); a file with a
// different magic or version is treated as absent and rebuilt by `index`.
const (
	indexMagic  = "staxdocs-index"
	indexFormat = 1
)

type indexHeader struct {
	Magic  string
	Format int
}

func indexName(lang string) (string, error) {
	if lang != "en" && lang != "de" {
		return "", fmt.Errorf("unknown lang %q", lang)
	}
	return "index-" + lang + ".gob", nil
}

// Index returns the prebuilt index for lang, or (nil, nil) when there is none: no file, or
// one written by another format version, or one that is not an index at all.
func (s *Store) Index(lang string) (*index.Index, error) {
	name, err := indexName(lang)
	if err != nil {
		return nil, err
	}
	data, err := s.root.ReadFile(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	// Any decode failure means a stale, foreign or truncated file. The index is a rebuildable
	// cache, so all of those read as absent rather than as an error.
	dec := gob.NewDecoder(bytes.NewReader(data))
	var h indexHeader
	if dec.Decode(&h) != nil || h.Magic != indexMagic || h.Format != indexFormat {
		return nil, nil
	}
	var ix index.Index
	if dec.Decode(&ix) != nil || ix.Lang != lang {
		return nil, nil
	}
	return &ix, nil
}

// PutIndex stores ix as the index for ix.Lang.
func (s *Store) PutIndex(ix *index.Index) error {
	name, err := indexName(ix.Lang)
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	enc := gob.NewEncoder(&buf)
	if err := enc.Encode(indexHeader{Magic: indexMagic, Format: indexFormat}); err != nil {
		return err
	}
	if err := enc.Encode(ix); err != nil {
		return err
	}
	return s.writeFile(name, buf.Bytes())
}

// DropIndex deletes the prebuilt index for lang. Having none is not an error.
func (s *Store) DropIndex(lang string) error {
	name, err := indexName(lang)
	if err != nil {
		return err
	}
	if err := s.root.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
