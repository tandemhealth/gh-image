# Managed release rollover plan

## Problem

GitHub permits at most 1,000 assets on one release. `gh-image` currently uses only
the `gh-image-evidence` release. Once that release is full, a normal screenshot
upload receives HTTP 422 and cannot complete.

The fix must preserve every existing asset and URL. It must also preserve the
content-addressed name, uploaded state, byte size, exact repository, and exact
release-tag checks. No request may delete, replace, rename, or move an asset.

## Decision

Use an automatic, deterministic release series:

- `gh-image-evidence`
- `gh-image-evidence-2`
- `gh-image-evidence-3`
- and so on

The first release keeps its current title. Later releases use the same title with
their ordinal in parentheses. Every member is a published prerelease, is not the
latest release, and targets the repository default branch when created.

An explicit rollover command is rejected. It would require a person or caller to
notice the capacity error and run another command. The active #2386 requirement
requires screenshot setup and upload without a manual step.

## Upload protocol

1. Require repository push access and validate the base managed release.
2. List every repository release with exhaustive pagination. Select only tags
   that exactly match `gh-image-evidence` or `gh-image-evidence-<integer>`.
   Validate every selected member, sort by ordinal, and reject a missing or
   duplicate ordinal before any upload or release creation. Unrelated releases
   do not participate.
3. List every asset in every discovered member. Reuse an exact digest only when
   its state, size, and tag-specific browser URL match.
4. Upload to the last member when it has fewer than 1,000 assets.
5. When the last member has 1,000 assets, create the next deterministic
   prerelease and upload there.
6. If concurrent clients try to create the same member, the loser reads and
   validates the member created by the winner.
7. If an upload receives HTTP 422, reread that member. Wait only when the exact
   digest exists in a pending state. If the digest is absent and the member is
   now full, select or create the next member and retry with the same immutable
   PNG bytes. Otherwise return the original failure.

The client buffers at most one already validated PNG snapshot. The existing
evidence boundary limits that snapshot to 10,000,000 bytes.

## Required tests

- Reuse an exact asset from an earlier release and return its existing URL.
- Reuse an exact asset after the first API page of an earlier release.
- Create the second release only when the first contains 1,000 assets.
- Upload to the second release and return its exact tag-specific URL to the
  command's Markdown formatter.
- Converge when another client creates the same next release.
- Converge when another client uploads the same digest.
- Move to the next release when another client fills the last slot.
- Simulate concurrent different-digest uploads and prove both content-addressed
  assets remain distinct without changing another asset or release.
- Reject a same-name asset with a different size in any managed release.
- Reject malformed or non-consecutive managed release metadata.
- Preserve the existing single-release behavior below capacity.
- Run unit tests with the race detector and run `go vet`.

## Playground delivery

After the reviewed `gh-image` release exists, one reviewed
`tandemhealth/playground` pull request will:

- pin the reviewed uploader release;
- make `just visum screenshot-preflight` validate the complete managed series;
- make `just visum close-task` accept repository-owned URLs from any exact
  `gh-image-evidence` series tag while retaining every existing rejection;
- update the screenshot instructions and the owning skill; and
- run focused preflight, close-gate, feature-validation, and instruction tests.

No `playground` version pin or acceptance change is made before the reviewed
uploader release.

## Post-release validation

After both reviewed pull requests are eligible and the uploader release exists:

1. Upload one inspected synthetic PNG through the pinned CLI.
2. Add its Markdown to #2386 with `--body-file`.
3. Read back the issue HTML and exact asset bytes.
4. Open the issue and asset as an authenticated collaborator and confirm that
   the intended image or link is not broken.
5. Record an unauthenticated request without expecting access to an internal
   repository asset.
6. Upload the retained inspected PNGs for #2137, #1775, and #2384 only when
   their named targets and local evidence still exist.

These are validation steps after reviewed publication. They do not authorize a
manual uploader, a release deletion, or an unreviewed code or release write.

## Publication boundary

This plan does not create a release or publish code. Publication remains the
reviewed `tandemhealth/gh-image` pull request and release required by #2386 AC-8.
The release created automatically by a later screenshot upload is limited to the
named target repository and the deterministic managed series.
