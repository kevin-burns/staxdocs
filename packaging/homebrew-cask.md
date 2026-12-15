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
      desc "Unofficial CLI to search and read the STACKIT product docs (EN and DE), with JSON output for agents"
      homepage "https://github.com/kevin-burns/staxdocs"
      version "X.Y.Z"

      on_macos do
        on_intel { url ".../staxdocs_X.Y.Z_darwin_amd64.tar.gz"; sha256 "..." }
        on_arm   { url ".../staxdocs_X.Y.Z_darwin_arm64.tar.gz"; sha256 "..." }
      end
      on_linux do ... end   # same, for linux archives

      binary "staxdocs"
    end

The `on_linux` block is what the earlier version of this file expected. It is not confirmed
(see the next section). Windows archives are not part of a cask.

The release is a draft, so asset URLs return 404 until you publish it. A cask for a private
or draft release cannot download. Publish the release before the cask lands in the tap.

## Open question: Linux

UNVERIFIED: whether Homebrew installs a cask on Linux, and whether GoReleaser writes a
usable `on_linux` block into a cask. This file does not answer it.

Before launch, do one of these:

1. Read the current Homebrew and GoReleaser documentation for casks on Linux.
2. Run `goreleaser release --snapshot --clean`. Read `dist/homebrew/Casks/staxdocs.rb`. Test
   `brew install` on a Linux machine.

If the cask does not work on Linux, use a hand-written formula for Linux, as for `tgreach`.
That is a new decision. Do not make it before the test.

Related, also UNVERIFIED: the install command in the README is
`brew install kevin-burns/tap/staxdocs`. Homebrew may need `--cask` when it installs a cask.
Test the exact command in step 8 below and change the README if it fails. The README
documents Homebrew for macOS only, until the Linux test passes.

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
7. Or skip steps 4 to 6 and copy the cask by hand. Run `goreleaser release --snapshot --clean`.
   Copy `dist/homebrew/Casks/staxdocs.rb` into `Casks/` of the tap. Commit and push.
8. Install on a clean machine. Run `brew install kevin-burns/tap/staxdocs`. Run
   `staxdocs --version`. If Homebrew asks for it, use `brew install --cask
   kevin-burns/tap/staxdocs`.
9. Check that `brew install kevin-burns/tap/tgreach` still works.

The tap is public and the staxdocs repo is private until launch.

## Unsigned macOS binaries

Gatekeeper may quarantine the download. GoReleaser can add a `hooks.post.install` step that
removes the quarantine attribute. That step is not added. Add it only if the problem appears.
