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
