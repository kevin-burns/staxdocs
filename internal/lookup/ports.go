// Package lookup holds the use cases behind every command (contract §4). The CLI and, later,
// MCP mode are thin adapters over Library; neither decides anything this package does not.
// It owns its ports: Fetcher (implemented by internal/fetch) and Store (internal/store).
// It does no I/O of its own.
package lookup

import (
	"context"
	"fmt"

	"github.com/kevin-burns/staxdocs/contract"
	"github.com/kevin-burns/staxdocs/internal/index"
)

// Validators are the conditional-GET headers of a stored page. Empty means absent.
type Validators struct {
	ETag         string
	LastModified string
}

// Response is a successful fetch: Status is 200 or 304 (304 only when validators were sent).
type Response struct {
	URL        string // final URL, after redirects (same host only)
	Status     int
	Body       []byte // empty on 304
	Validators Validators
}

// FetchError is a fetch that failed after retries. Status is 0 for a network error.
type FetchError struct {
	URL    string
	Reason string
	Status int
}

func (e *FetchError) Error() string { return fmt.Sprintf("%s: %s", e.URL, e.Reason) }

// Missing: 403, 404 and 410 mean the sitemap lists a page that is not there (contract §4.3).
func (e *FetchError) Missing() bool { return e.Status == 403 || e.Status == 404 || e.Status == 410 }

// Fetcher gets one URL politely (contract §6): honest User-Agent, retries with backoff on
// 429/5xx/connection errors honouring Retry-After, 3 attempts, a `retry` event per retry.
// Concurrency is the caller's (Library's) business. Safe for concurrent use.
// A non-nil error is always a *FetchError.
type Fetcher interface {
	Get(ctx context.Context, url string, v *Validators) (Response, error)
}

// Stored is one page as persisted, with what is needed to refresh it.
type Stored struct {
	Page         contract.Page
	Retrieved    string // RFC 3339 UTC datetime of the last 200 or 304
	ETag         string // "" when absent
	LastModified string // "" when absent
	Extractor    int    // extract version that produced Page; older ones are re-fetched
}

// Crawl is the state of the last `index` run: Complete means it ran to the end.
type Crawl struct {
	Started  string
	Complete bool
}

// Store persists pages, the catalogue, the crawl state and one prebuilt index per lang.
// Absent things are (nil, nil), not errors. Writes are atomic. Safe for concurrent use.
type Store interface {
	Get(path string) (*Stored, error)
	Put(path string, s Stored) error
	// All returns stored pages whose URL locale is lang (contract §1), sorted by path.
	All(lang string) ([]Stored, error)
	Catalogue() (cat *contract.Catalogue, retrieved string, err error)
	PutCatalogue(cat contract.Catalogue, retrieved string) error
	Crawl() (*Crawl, error)
	PutCrawl(c Crawl) error
	Index(lang string) (*index.Index, error)
	PutIndex(ix *index.Index) error
}

// Event is one stderr status record (contract §5, $defs/event). Nil pointers are omitted.
type Event struct {
	Type       string   `json:"type"`
	Lang       string   `json:"lang,omitempty"`
	Done       *int     `json:"done,omitempty"`
	Total      *int     `json:"total,omitempty"`
	Failed     *int     `json:"failed,omitempty"`
	ETASeconds *float64 `json:"eta_seconds,omitempty"` // progress events need null: see EncodeEvent
	URL        string   `json:"url,omitempty"`
	Attempt    int      `json:"attempt,omitempty"`
	Message    string   `json:"message,omitempty"`
	Hint       string   `json:"hint,omitempty"`
}

// Emit receives events. Implementations must be safe for concurrent use.
type Emit func(Event)
