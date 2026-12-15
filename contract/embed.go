// Package contract is the Go side of the staxdocs contract (contract/README.md): the JSON
// shapes, their byte-exact encoding, and the shared ranking data embedded from this folder.
// The folder is owned by neither implementation; this is its only Go file besides
// contract.go, because go:embed reaches only files below the package.
package contract

import _ "embed"

// StopwordsJSON is contract/stopwords.json, the stopword lists of ranking (§7.1).
//
//go:embed stopwords.json
var StopwordsJSON []byte

// SchemaJSON is contract/staxdocs.schema.json, the JSON shapes of §4.2. MCP mode publishes
// the result shapes from it as the output schemas of its tools (§4.4).
//
//go:embed staxdocs.schema.json
var SchemaJSON []byte
