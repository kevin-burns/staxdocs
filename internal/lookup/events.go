package lookup

import (
	"bytes"
	"encoding/json"

	"github.com/kevin-burns/staxdocs/contract"
)

// MarshalJSON writes an event as the Python reference does (contract §5, $defs/event):
// compact, keys in schema order, absent fields left out, except that a progress event always
// carries lang, done, total, failed and eta_seconds (null when unknown), and error and
// partial-index events always carry their message (and hint). eta_seconds is written as
// Python writes a float (0.0, not 0). The Event struct tags are not used.
//
// encoding/json re-escapes <, > and & in a Marshaler's output unless the outer encoder has
// SetEscapeHTML(false): write events with EncodeEvent.
func (e Event) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	progress := e.Type == "progress"
	first := true
	field := func(key string, v any) error {
		if first {
			b.WriteByte('{')
			first = false
		} else {
			b.WriteByte(',')
		}
		if err := enc.Encode(key); err != nil {
			return err
		}
		b.Truncate(b.Len() - 1) // Encode's newline
		b.WriteByte(':')
		if err := enc.Encode(v); err != nil {
			return err
		}
		b.Truncate(b.Len() - 1)
		return nil
	}
	count := func(p *int) int {
		if p == nil {
			return 0
		}
		return *p
	}
	type kv struct {
		key  string
		show bool
		val  any
	}
	var eta *contract.Float
	if e.ETASeconds != nil {
		f := contract.Float(*e.ETASeconds)
		eta = &f
	}
	needsMessage := e.Type == "error" || e.Type == "partial-index"
	for _, f := range []kv{
		{"type", true, e.Type},
		{"lang", progress || e.Lang != "", e.Lang},
		{"done", progress || e.Done != nil, count(e.Done)},
		{"total", progress || e.Total != nil, count(e.Total)},
		{"failed", progress || e.Failed != nil, count(e.Failed)},
		{"eta_seconds", progress || eta != nil, eta},
		{"url", e.URL != "", e.URL},
		{"attempt", e.Attempt != 0, e.Attempt},
		{"message", needsMessage || e.Message != "", e.Message},
		{"hint", e.Type == "partial-index" || e.Hint != "", e.Hint},
	} {
		if f.show {
			if err := field(f.key, f.val); err != nil {
				return nil, err
			}
		}
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// EncodeEvent is one JSON Lines record of stderr (contract §3, §5), without the newline.
func EncodeEvent(e Event) ([]byte, error) { return e.MarshalJSON() }
