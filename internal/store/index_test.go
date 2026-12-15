package store

import (
	"bytes"
	"encoding/gob"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/kevin-burns/staxdocs/contract"
	"github.com/kevin-burns/staxdocs/internal/index"
)

func goldenIndex(t *testing.T, lang string) *index.Index {
	t.Helper()
	root, err := os.OpenRoot("../../testdata/golden/extract")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := root.Close(); err != nil {
			t.Error(err)
		}
	}()
	files, err := fs.Glob(root.FS(), lang+"-*.json")
	if err != nil || len(files) == 0 {
		t.Fatalf("no golden pages for %s: %v", lang, err)
	}
	var in []index.Input
	for _, f := range files {
		b, err := root.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var p contract.Page
		if err := json.Unmarshal(b, &p); err != nil {
			t.Fatal(err)
		}
		in = append(in, index.Input{Page: p, Retrieved: "2026-12-15"})
	}
	return index.Build(lang, in)
}

func TestIndexRoundTripRanksIdentically(t *testing.T) {
	s, _ := open(t)
	for _, lang := range []string{"en", "de"} {
		if ix, err := s.Index(lang); ix != nil || err != nil {
			t.Fatalf("absent %s index = %v, %v", lang, ix, err)
		}
		built := goldenIndex(t, lang)
		if err := s.PutIndex(built); err != nil {
			t.Fatal(err)
		}
		got, err := s.Index(lang)
		if err != nil || got == nil {
			t.Fatalf("Index(%s) = %v, %v", lang, got, err)
		}
		for _, q := range []string{"rotate notes keys", "limits plans", "notebook", "schlüssel rotieren", "zzzz-nothing"} {
			want, have := built.Rank(q, 10), got.Rank(q, 10)
			if !slices.Equal(want, have) {
				t.Errorf("%s %q: rank differs after round trip:\nwant %+v\ngot  %+v", lang, q, want, have)
			}
		}
		if lang == "en" && len(built.Rank("rotate notes keys", 10)) == 0 {
			t.Error("test is vacuous: the query finds nothing")
		}
	}
}

func TestIndexLanguagesAreSeparateFiles(t *testing.T) {
	s, dir := open(t)
	if err := s.PutIndex(goldenIndex(t, "en")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "index-en.gob")); err != nil {
		t.Error(err)
	}
	if ix, err := s.Index("de"); ix != nil || err != nil {
		t.Errorf("de index appeared from an en write: %v, %v", ix, err)
	}
}

func TestIndexStaleOrForeignIsAbsent(t *testing.T) {
	s, dir := open(t)
	if err := s.PutIndex(goldenIndex(t, "en")); err != nil {
		t.Fatal(err)
	}
	good := []byte(read(t, dir, "index-en.gob"))
	tests := map[string][]byte{
		"text":        []byte("this is not a gob file"),
		"empty":       {},
		"truncated":   good[:len(good)/2],
		"header only": good[:40],
	}
	for name, data := range tests {
		t.Run(name, func(t *testing.T) {
			if err := os.WriteFile(filepath.Join(dir, "index-en.gob"), data, filePerm); err != nil {
				t.Fatal(err)
			}
			if ix, err := s.Index("en"); ix != nil || err != nil {
				t.Errorf("Index = %v, %v; want absent", ix, err)
			}
		})
	}
}

// writeWithHeader stores ix under a chosen header, through the same encoder PutIndex uses.
func writeWithHeader(s *Store, lang string, h indexHeader, ix *index.Index) error {
	var buf bytes.Buffer
	enc := gob.NewEncoder(&buf)
	if err := enc.Encode(h); err != nil {
		return err
	}
	if err := enc.Encode(ix); err != nil {
		return err
	}
	return s.writeFile("index-"+lang+".gob", buf.Bytes())
}

func TestIndexOtherFormatOrMagicIsAbsent(t *testing.T) {
	s, _ := open(t)
	good := goldenIndex(t, "en")
	if err := writeWithHeader(s, "en", indexHeader{Magic: indexMagic, Format: indexFormat}, good); err != nil {
		t.Fatal(err)
	}
	if ix, err := s.Index("en"); ix == nil || err != nil {
		t.Fatalf("control: a correct header must load, got %v, %v", ix, err)
	}
	for name, h := range map[string]indexHeader{
		"other format": {Magic: indexMagic, Format: indexFormat + 1},
		"foreign":      {Magic: "other-tool", Format: indexFormat},
	} {
		if err := writeWithHeader(s, "en", h, good); err != nil {
			t.Fatal(err)
		}
		if ix, err := s.Index("en"); ix != nil || err != nil {
			t.Errorf("%s = %v, %v; want absent", name, ix, err)
		}
	}
	// A header for the right format but the wrong language's index is not served either.
	if err := writeWithHeader(s, "de", indexHeader{Magic: indexMagic, Format: indexFormat}, good); err != nil {
		t.Fatal(err)
	}
	if ix, err := s.Index("de"); ix != nil || err != nil {
		t.Errorf("en index filed under de = %v, %v; want absent", ix, err)
	}
}

func TestIndexUnknownLang(t *testing.T) {
	s, _ := open(t)
	if _, err := s.Index("fr"); err == nil {
		t.Error("Index(fr) accepted")
	}
	if err := s.PutIndex(&index.Index{Lang: "../x"}); err == nil {
		t.Error("PutIndex with a path-like lang accepted")
	}
}

func TestDropIndexDeletesOnlyThatLang(t *testing.T) {
	s, dir := open(t)
	for _, lang := range []string{"en", "de"} {
		if err := s.PutIndex(goldenIndex(t, lang)); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.DropIndex("en"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "index-en.gob")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("index-en.gob still there: %v", err)
	}
	if ix, err := s.Index("de"); ix == nil || err != nil {
		t.Errorf("de index = %v, %v; want kept", ix, err)
	}
	if err := s.DropIndex("en"); err != nil {
		t.Errorf("dropping an absent index = %v, want nil", err)
	}
	if err := s.DropIndex("../x"); err == nil {
		t.Error("DropIndex with a path-like lang accepted")
	}
}
