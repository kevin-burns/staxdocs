# Homebrew cask for staxdocs

## The tap

The tap is `github.com/kevin-burns/homebrew-tap`. It is public.

Today it holds one formula, `Formula/tgreach.rb`. The author wrote that formula by hand from
the release binaries. The tap has no `Casks/` directory.

## One tap, a formula and a cask

A tap can hold formulas in `Formula/` and casks in `Casks/` at the same time. The two
directories do not conflict. `tgreach.rb` stays where it is. GoReleaser writes
`Casks/staxdocs.rb`. No change to `tgreach.rb` is needed.

## Where each setting came from

- Build, archive, checksum, draft-release and changelog settings follow the author's other
  Go CLI releases.
- The release workflow is `.github/workflows/release.yml`. It builds a draft release with
  `GITHUB_TOKEN` only.
- Those releases have no `homebrew_casks:` stanza. There is no tap token
  variable to copy. This file does not invent one.

## State now

`.goreleaser.yaml` has a `homebrew_casks` stanza for `kevin-burns/homebrew-tap`, directory
`Casks`, with `skip_upload: true`. A release renders `dist/homebrew/Casks/staxdocs.rb` and
pushes nothing. (The path is the GoReleaser v2 default. It is not verified here. Check it
after the first snapshot run.) No `repository.token` is set, because no secret exists yet.

## Expected cask

GoReleaser generates the cask. Do not write it by hand. The shape is:

    cask "staxdocs" do
      desc "Unofficial CLI and MCP server to search and read the STACKIT product docs (EN and DE), with JSON output for agents"
      homepage "https://github.com/kevin-burns/staxdocs"
      version "X.Y.Z"

      on_macos do
        on_intel { url ".../staxdocs_X.Y.Z_darwin_amd64.tar.gz"; sha256 "..." }
        on_arm   { url ".../staxdocs_X.Y.Z_darwin_arm64.tar.gz"; sha256 "..." }
      end
      on_linux do ... end   # same, for linux archives

      binary "staxdocs"
    end

The generated cask has an `on_linux` block for the Linux archives. Windows archives are not
part of a cask.

The release is a draft, so asset URLs return 404 until you publish it. A cask for a private
or draft release cannot download. Publish the release before the cask lands in the tap.

## Linux: tested

Tested 2026-12-15 with a snapshot build (`goreleaser release --snapshot --clean
--skip=publish`):

- GoReleaser 2.16.0 writes an `on_linux` block with the amd64 and arm64 archives.
- In the `homebrew/brew` Docker image (Homebrew 4.6.20, linux/amd64), a local tap with that
  cask, its URL pointed at the local archive, installed with plain
  `brew install local/test/staxdocs`. No `--cask` was needed. Homebrew linked the binary to
  `/home/linuxbrew/.linuxbrew/bin/staxdocs`, and `staxdocs --version` ran.
- Not tested: linux/arm64, and an install from the real release URL.

## macOS: quarantine

Homebrew quarantines cask downloads. From 0.1.1 the macOS binaries are signed and notarised
(`packaging/macos-signing.md`), so macOS runs them with the quarantine flag set, and the cask
has no step for it.

Up to 0.1.1, the cask had a `postflight_steps` block (`custom_block` in `.goreleaser.yaml`)
that removed the quarantine flag. It was needed for 0.1.0, which is not signed. Tested
2026-12-16 with v0.1.0 and Homebrew 7.0.21:

- macOS arm64: Homebrew copies the quarantine flag onto the install, the step removes it, and
  `staxdocs --version` runs.
- Linux arm64 and amd64, in fresh `homebrew/brew` containers, from the real release URL: the
  cask installs and `staxdocs --version` runs. The step does not run on Linux.

## Steps for Kevin

1. Tag `vX.Y.Z`. Push the tag. `release.yml` builds a draft release.
2. Make `kevin-burns/staxdocs` public. The cask downloads from the release, so the repo must
   be public first: `gh repo edit kevin-burns/staxdocs --visibility public
   --accept-visibility-change-consequences`.
3. Review the draft on GitHub. Publish it.
4. Create a fine-grained token with `contents: write` on `kevin-burns/homebrew-tap` only.
5. Store the token as a repository secret in `kevin-burns/staxdocs`. Choose the name.
6. Add `repository.token: "{{ .Env.<NAME> }}"` to the cask stanza. Add the same name under
   `env:` in `release.yml`. Set `skip_upload: false`.
7. Or skip steps 4 to 6 and write the cask by hand. Do not copy a snapshot cask: a local
   build does not have the checksums of the release archives. Start from
   `dist/homebrew/Casks/staxdocs.rb` of a snapshot. Set `version` to `X.Y.Z`. Copy each
   `sha256` from `checksums.txt` of the published release. Put the file in `Casks/` of the
   tap. Run `brew style --fix` on the file. Open a pull request on the tap: its `main`
   only takes pull requests.
8. Install on a clean machine. Run `brew install kevin-burns/tap/staxdocs`. Run
   `staxdocs --version`. On macOS, also run `staxdocs find bucket` once: macOS must not block
   the binary.
9. Check that `brew install kevin-burns/tap/tgreach` still works.

The tap is public and the staxdocs repo is private until launch.
