// Package version holds the build version, set by goreleaser through -ldflags
// "-X github.com/kevin-burns/staxdocs/internal/version.Version=...".
package version

// Version is "dev" in a plain `go build`.
var Version = "dev"
