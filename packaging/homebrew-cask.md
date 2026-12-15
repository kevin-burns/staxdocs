# Homebrew cask for staxdocs

## Where each setting came from

- Build, archive, checksum, draft-release and changelog settings: `~/Developer/li-assist-public/.goreleaser.yaml`
  and `~/Developer/web-projects/c7search/.goreleaser.yaml`.
- Release workflow: `li-assist-public/.github/workflows/release.yml` (draft release, `GITHUB_TOKEN` only).
- Neither project has a `homebrew_casks:` stanza. li-assist's file says it is "deferred until the tap repo
  exists". So there is no tap token variable to copy, and none is invented here.
- The cask stanza uses the tap named in the task, `kevin-burns/homebrew-tap`, directory `Casks`.
  The local checkout `~/Developer/homebrew-tap` has `origin` = `ogham-mcp/homebrew-tap` and only the
  `macalla` cask. Check which owner you want before enabling the upload.

## State now

`.goreleaser.yaml` has `homebrew_casks` with `skip_upload: true`. A release renders `dist/homebrew/Casks/staxdocs.rb`
(path per GoReleaser v2) but pushes nothing. No `repository.token` is set because no secret exists yet.

## Expected cask

Generated, not hand-written; the shape is:

    cask "staxdocs" do
      desc "Unofficial command-line search and reader for docs.stackit.cloud (EN and DE)"
      homepage "https://github.com/kevin-burns/staxdocs"
      version "X.Y.Z"

      on_macos do
        on_intel { url ".../staxdocs_X.Y.Z_darwin_amd64.tar.gz"; sha256 "..." }
        on_arm   { url ".../staxdocs_X.Y.Z_darwin_arm64.tar.gz"; sha256 "..." }
      end
      on_linux do ... end   # same, for linux archives

      binary "staxdocs"
    end

Windows archives are not part of a cask. The release is a draft, so asset URLs return 404 until you publish it
(and a cask for a private or draft release cannot download). Publish the release before the cask lands in the tap.

## Steps for Kevin

1. Tag `vX.Y.Z` and push. release.yml builds a draft release.
2. Review and publish the draft on GitHub.
3. First time only: create the tap repo if it does not exist, and decide the owner (`kevin-burns` or `ogham-mcp`).
4. To let GoReleaser push the cask: create a fine-grained token with contents:write on the tap repo, store it as a
   repository secret (you choose the name), add `repository.token: "{{ .Env.<NAME> }}"` to the cask stanza and the
   same name under `env:` in release.yml, then set `skip_upload: false`.
5. Or by hand: copy `dist/homebrew/Casks/staxdocs.rb` from a local `goreleaser release --snapshot --clean` or from
   the release run into `Casks/` of the tap, commit, push.
6. Check: `brew install --cask kevin-burns/tap/staxdocs && staxdocs --version`.

Unsigned macOS binaries: Gatekeeper may quarantine the download. GoReleaser can add a `hooks.post.install` xattr
removal to the cask if that bites; not added yet.
