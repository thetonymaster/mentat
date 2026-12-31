# Releasing Mentat

Pushing a `vMAJOR.MINOR.PATCH` tag publishes a GitHub release with `mentat` and
`mentatctl` for Linux and macOS (amd64 and arm64).

## Automatic releases

Merging to `main` is enough. When `ci` passes there, `.github/workflows/auto-tag.yml` asks
Cocogitto for the next version. If one is due, it moves the `Unreleased` notes in
`CHANGELOG.md` under that version, commits and tags that, pushes both, and starts
`release.yml` on the tag. It then does the same for the skills plugin, with its own
changelog, `mentat--v*` tags and `plugin-release.yml`.

For each of the two, it does not tag when:

- no `feat:`, `fix:` or breaking commit landed since its last tag (for the plugin, only
  commits that touch `plugins/mentat` count);
- its changelog has no `Unreleased` notes. The run shows a warning; the next merge that
  adds notes releases everything since the last tag;
- `main` moved on while `ci` ran. The newer commit has its own run.

If a tag was pushed but its workflow did not start, start it yourself:

```bash
gh workflow run release.yml --ref v0.1.0
gh workflow run plugin-release.yml --ref mentat--v0.1.0
```

To stop automatic releases, run `gh workflow disable auto-tag.yml`.

## Cut a release by hand

Use this for a pre-release, or while automatic releases are off. You need [Task](https://taskfile.dev) and [Cocogitto](https://docs.cocogitto.io)
(`brew install go-task cocogitto`).

1. On an up-to-date `main`, see which version comes next:

   ```bash
   task version
   ```

2. Bump. This moves the `Unreleased` notes in `CHANGELOG.md` under the new version,
   commits that as `chore(version): vX.Y.Z`, and tags the commit:

   ```bash
   task release
   ```

3. Publish by pushing the commit and the tag together. `task release` prints the exact
   command:

   ```bash
   git push --atomic origin main v0.1.0
   ```

For a pre-release, run `task release -- --pre rc.1`. It publishes the `Unreleased` notes
and leaves them in place for the final version.

## How the version is calculated

Cocogitto reads the Conventional Commits since the last tag:

| Commits since the last tag | Bump |
| --- | --- |
| a breaking change (`feat!:`) | minor while on v0, major from v1 |
| `feat:` | minor |
| `fix:` | patch |
| only `docs:`, `chore:`, `test:`, ... | none |

A commit that does not follow the convention is ignored, so a squash-merged PR needs a
conventional title to count.

## What the pipeline does

`.github/workflows/release.yml` stops at the first failure, before anything is published:

1. **preflight**: the tagged commit is on `main`, and the changelog has notes for the tag.
2. **ci**: the whole of `ci.yml`, including e2e.
3. **publish**: GoReleaser builds the archives and `checksums.txt` and creates the
   release, then the archives get a build-provenance attestation.

Overlapping releases are safe. If two people run `task release` at once, the second
`git push --atomic` is rejected whole. Two runs for one tag publish one after the other,
and the second fails because the files already exist. Different tags publish
independently.

If your push was rejected, discard the local bump and look at what the other release left
to publish. The reset also drops any other unpushed work on `main`.
Replace `<tag>` with the one `task release` printed, such as `v0.1.0` or `v0.1.0-rc.1`.

```bash
git tag -d <tag> && git fetch origin && git reset --hard origin/main
task version
```

Run `task release` again only if `task version` prints a new version.

## Release the skills plugin

The Claude Code plugin in `plugins/mentat` has its own version, changelog and
`mentat--vX.Y.Z` tags. Releasing it does not release the binaries, or the reverse. Merges to `main` release it
[automatically](#automatic-releases); to do it by hand:

1. `task plugin-version` prints the next version. Only commits that touch
   `plugins/mentat` count.
2. `task plugin-release` moves the notes in `plugins/mentat/CHANGELOG.md`, sets the version
   in `plugin.json`, commits and tags.
3. Push with the command it prints, such as
   `git push --atomic origin main mentat--v0.1.0`.

`.github/workflows/plugin-release.yml` then checks the tag, runs `task plugin-check` and
creates a GitHub release with a zip of the plugin.

- Users get an update only when the version in `plugin.json` changes. The marketplace
  serves the files on `main`, so a new install between two releases already gets the
  unreleased text.
- The binaries' version counts every commit, plugin ones included: after a
  `feat(plugin):` commit, `task version` proposes a minor bump. If nothing else changed,
  there is nothing to release: `task release` stops because `CHANGELOG.md` has no notes.

## If it fails

- **Before publish:** nothing was released. Re-run a flaky job. If the fix needs a
  commit, use the next patch version: the Go module proxy may already have cached the
  tag, and moving it would give users a checksum mismatch.
- **At the attestation step:** the release is already public, only the attestation is
  missing. Re-run from the Actions page only after deleting the release; its assets
  already exist and the upload would be rejected.

## Check it

```bash
task release-snapshot                                      # build the archives into dist/, publish nothing
gh attestation verify <archive> --repo thetonymaster/mentat  # verify a download
go version -m mentat                                       # the version a binary was built from
```
