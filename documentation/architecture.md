# Architecture

`gh-image` has three commands:

```text
gh image [--repo owner/repo] [--evidence-root absolute-dir] absolute-png
gh image init [--repo owner/repo]
gh image check-access [--repo owner/repo]
```

## Authentication boundary

All GitHub requests run as `gh api` subprocesses. The GitHub CLI supplies its existing login. `gh-image` never asks `gh` to print its token and has no credential input, environment variable, keyring, cookie jar, or browser integration.

An explicit `--repo` requires no subprocess before GitHub access. Without it, `internal/repo` reads only `git remote get-url origin` and extracts the GitHub owner and repository.

## Managed release

Each target repository has an ordered series of published prereleases:

| Field | Required value |
|---|---|
| Base tag | `gh-image-evidence` |
| Later tags | `gh-image-evidence-2`, `gh-image-evidence-3`, ... |
| Base title | `Automated screenshot evidence` |
| Later titles | `Automated screenshot evidence (2)`, `(3)`, ... |
| Draft | `false` |
| Prerelease | `true` |
| Latest release | `false` |

`gh image init` first checks repository push permission and reads the release by tag. If the release does not exist, it creates it from the default branch. A concurrent initializer can return HTTP 422; the client then reads and validates the release created by the other process.

`check-access` lists every repository release, selects exact managed-series tags, and requires consecutive ordinals and exact metadata. It never creates or repairs a release. A normal upload creates only the next deterministic member when the latest member contains 1,000 assets.

## Evidence boundary

`internal/upload.OpenEvidence` runs before repository resolution or GitHub access. It requires one absolute PNG below one absolute evidence root. It rejects symlinks in every path component, path escapes, non-regular files, malformed PNG chunks, unsafe dimensions, and files over 10,000,000 bytes. It decodes and re-encodes the image into an immutable in-memory snapshot.

The uploader hashes that snapshot with SHA-256. The release asset name is `<64-lowercase-hex>.png`, so the same bytes have the same URL.

## Upload sequence

1. Read repository metadata and require `permissions.push=true`.
2. List every repository release with exhaustive pagination. Validate the complete, consecutive managed series before a write.
3. List every asset in every managed release with `per_page=100`, `--paginate`, and `--slurp`.
4. Reuse an asset only when its name, `uploaded` state, size, and tag-specific browser URL match.
5. If no match exists and the latest release has capacity, send the PNG to GitHub's documented release-asset endpoint through `gh api --input -`.
6. If the latest release contains 1,000 assets, create or reuse the next deterministic managed prerelease and upload there.
7. If another process wins the same upload, wait only for that exact asset. If another asset fills the last slot, continue with the same immutable bytes on the next managed release.
8. Print Markdown containing the exact tag-specific `https://github.com/<owner>/<repo>/releases/download/<managed-tag>/<digest>.png` URL.

The client has no delete, rename, clobber, or replace request. A matching name with a different size is an error.

## GitHub hosts

Metadata uses `api.github.com` through ordinary `gh api` endpoints. Asset bytes use the documented `uploads.github.com` URL. The returned link is accepted only when it exactly matches the named repository, managed tag, and digest filename on `github.com`.
