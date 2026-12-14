# Provenance

## Author

KubeGuard has one human author, **Anish S H** (GitHub: AnishCoder2006). Every commit on `main` is
by that author, under one email address and two spellings of the name ("AnishCoder2006" and
"Anish S H"; the second comes from GitHub's web merge). Commits by Dependabot exist only on its own
dependency-update branches, none of which has been merged.

## How it was built

KubeGuard was built with AI coding assistance from **Claude** (Anthropic), used through Claude Code.

- **The human author** chose what to build and in what order, set the requirements and design
  direction, reviewed the changes, ran the system and its tests on a real cluster, decided what to
  keep, and committed and released the work.
- **Claude** wrote a large share of the code, tests and documentation, under that direction and
  review.

Most commits on `main` once carried a `Co-Authored-By: Claude` line, which recorded this. On
2026-12-14 those lines were removed from the commit messages, at the author's request, so that the
repository's contributor list shows only the human author. The code, the files, the authors and the
dates of those commits were not changed. A backup of the history from before that change exists.
This file is the record of the AI assistance from now on.

## Third-party material

Code, text and assets written by others are listed, with their sources and licenses, in
[THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md). The runbooks in `runbooks/` are adapted from
the Kubernetes documentation and stay under CC BY 4.0.

## How to check the work

- `make test` builds every component and runs every unit test from a fresh clone (see
  [TESTING.md](TESTING.md)).
- [docs/results.md](docs/results.md) records each measurement with its date and conditions.
- [docs/decisions.md](docs/decisions.md) and [docs/decisions/](docs/decisions/) record the design
  choices and why they were made.
