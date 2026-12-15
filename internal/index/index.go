package index

import (
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/kevin-burns/staxdocs/contract"
)

const (
	k1            = 1.5
	b             = 0.75
	titleWeight   = 0.5
	pathWeightEN  = 1.0
	headingRepeat = 2
	snippetLen    = 240
)

// Input is one stored page and the date it was retrieved.
type Input struct {
	Page      contract.Page
	Retrieved string // YYYY-MM-DD
}

// Doc is one scored document: term frequencies and length.
type Doc struct {
	TF  map[string]int
	Len int
}

// Field is a set of documents with their document frequencies.
type Field struct {
	Docs []Doc
	DF   map[string]int
	Avg  float64
}

type PageRef struct {
	Title, URL, Retrieved string
}

type SectionRef struct {
	Page                     int
	Anchor, Heading, Snippet string
	Level                    int
}

// Index is everything `find` needs, persisted by the store after `index`.
type Index struct {
	Lang     string
	Pages    []PageRef
	Sections []SectionRef
	Section  Field // one doc per section with markdown
	Title    Field // one doc per page
	Path     Field // one doc per page
}

// Hit is one ranked section.
type Hit struct {
	Score                                   float64
	Title, URL, Heading, Retrieved, Snippet string
	Level                                   int
}

func newDoc(tokens []string) Doc {
	d := Doc{TF: map[string]int{}, Len: len(tokens)}
	for _, t := range tokens {
		d.TF[t]++
	}
	return d
}

func newField(docs []Doc) Field {
	f := Field{Docs: docs, DF: map[string]int{}}
	total := 0
	for _, d := range docs {
		total += d.Len
		for t := range d.TF {
			f.DF[t]++
		}
	}
	if len(docs) > 0 {
		f.Avg = float64(total) / float64(len(docs))
	}
	if f.Avg == 0 {
		f.Avg = 1
	}
	return f
}

// Build indexes pages of one URL locale.
func Build(lang string, pages []Input) *Index {
	ix := &Index{Lang: lang}
	var sectionDocs, titleDocs, pathDocs []Doc
	for i, in := range pages {
		p := in.Page
		ix.Pages = append(ix.Pages, PageRef{Title: p.Title, URL: p.URL, Retrieved: in.Retrieved})
		titleDocs = append(titleDocs, newDoc(Tokens(p.Title, lang)))
		pathDocs = append(pathDocs, newDoc(PathTokens(p.URL, lang)))
		for _, s := range p.Sections {
			if s.Markdown == "" {
				continue // nothing to cite
			}
			var toks []string
			head := Tokens(s.Heading, lang)
			for range headingRepeat {
				toks = append(toks, head...)
			}
			toks = append(toks, Tokens(s.Markdown, lang)...)
			sectionDocs = append(sectionDocs, newDoc(toks))
			ix.Sections = append(ix.Sections, SectionRef{
				Page: i, Anchor: s.Anchor, Heading: s.Heading, Level: s.Level, Snippet: Snippet(s.Markdown),
			})
		}
	}
	ix.Section, ix.Title, ix.Path = newField(sectionDocs), newField(titleDocs), newField(pathDocs)
	return ix
}

// bm25 scores every doc of f. Each product is converted on its own so the compiler cannot
// fuse multiply-adds (arm64 does), which would round differently from the Python reference.
func bm25(terms []string, f Field) []float64 {
	n := float64(len(f.Docs))
	scores := make([]float64, len(f.Docs))
	for i, d := range f.Docs {
		s := 0.0
		for _, q := range terms {
			tf, ok := d.TF[q]
			if !ok {
				continue
			}
			df := float64(f.DF[q])
			idf := math.Log(1 + (n-df+0.5)/(df+0.5))
			tfq := float64(tf)
			num := float64(float64(float64(1.0*idf)*tfq) * (k1 + 1))
			lenNorm := float64(float64(b*float64(d.Len)) / f.Avg)
			den := float64(tfq + float64(k1*float64((1-b)+lenNorm)))
			s = float64(s + float64(num/den))
		}
		scores[i] = s
	}
	return scores
}

// Rank is contract §7.2.
func (ix *Index) Rank(query string, limit int) []Hit {
	seen := map[string]bool{}
	var terms []string
	for _, t := range Tokens(query, ix.Lang) {
		if !seen[t] {
			seen[t] = true
			terms = append(terms, t)
		}
	}
	sort.Strings(terms) // byte order of UTF-8 = code point order, as Python's sorted()
	pathWeight := 0.0
	if ix.Lang == "en" {
		pathWeight = pathWeightEN
	}
	title, path := bm25(terms, ix.Title), bm25(terms, ix.Path)
	pageScore := make([]float64, len(ix.Pages))
	for i := range ix.Pages {
		pageScore[i] = float64(float64(titleWeight*title[i]) + float64(pathWeight*path[i]))
	}
	type scored struct {
		score float64
		i     int
	}
	var hits []scored
	for i, s := range bm25(terms, ix.Section) {
		p := ix.Sections[i].Page
		if float64(s+pageScore[p]) > 0 {
			hits = append(hits, scored{float64(s + pageScore[p]), i})
		}
	}
	sort.SliceStable(hits, func(a, c int) bool {
		x, y := hits[a], hits[c]
		if x.score != y.score {
			return x.score > y.score
		}
		ux, uy := ix.Pages[ix.Sections[x.i].Page].URL, ix.Pages[ix.Sections[y.i].Page].URL
		if ux != uy {
			return ux < uy
		}
		return ix.Sections[x.i].Anchor < ix.Sections[y.i].Anchor
	})
	if len(hits) > limit {
		hits = hits[:limit]
	}
	out := make([]Hit, 0, len(hits))
	for _, h := range hits {
		s := ix.Sections[h.i]
		p := ix.Pages[s.Page]
		url := p.URL
		if s.Anchor != "_top" {
			url += "#" + s.Anchor
		}
		out = append(out, Hit{Score: Round4(h.score), Title: p.Title, URL: url, Heading: s.Heading,
			Level: s.Level, Retrieved: p.Retrieved, Snippet: s.Snippet})
	}
	return out
}

// Round4 rounds by correct decimal rounding of the binary value, as Python's round(x, 4).
func Round4(x float64) float64 {
	v, _ := strconv.ParseFloat(strconv.FormatFloat(x, 'f', 4, 64), 64)
	return v
}

var collapseRE = regexp.MustCompile(`[ \t\n\r\f]+`)

// Snippet is contract §7.2: ASCII whitespace collapsed and trimmed, cut at 240 code points.
func Snippet(markdown string) string {
	text := strings.Trim(collapseRE.ReplaceAllString(markdown, " "), " \t\n\r\f")
	if utf8.RuneCountInString(text) <= snippetLen {
		return text
	}
	head := string([]rune(text)[:snippetLen])
	if i := strings.LastIndexByte(head, ' '); i >= 0 {
		head = head[:i]
	}
	return head + " …"
}
