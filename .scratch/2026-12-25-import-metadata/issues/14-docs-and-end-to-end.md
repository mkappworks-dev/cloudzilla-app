# 14: Docs, ADR and an end-to-end run

Created: 2026-12-25
Category: enhancement
Status: done
Blocked by: 13

Spec: [../spec.md](../spec.md) (The whole spec)

## What to build

- An ADR: outside authors are ghosts until the account claims them.
- `docs/repo-import.md` rewritten, with `api-reference`, `configuration`, `access-control`, `git-lfs`, `wiki`, `pr-merge`, `notifications`, `repo-mirrors`, `storage`, `deployment` (metrics), README and `GLOSSARY.md` (Import, Outside author, Claim).
- A full import from both fake servers into a scratch server, in the browser.
- The stream's page ticked and set to `done`.

## Files

- `docs/`, `GLOSSARY.md`, `README.md`, `docs/roadmap/streams/06-import-metadata.md`

## Acceptance criteria

- [x] No doc still says that issues, pull requests, wikis or releases are not imported
- [x] Lint, unit and integration tests and `npm run fmt:check` pass
- [x] `/code-review` and `/security-review` findings are fixed or answered
- [x] The end-to-end run covers a restart, a rate-limit wait, a retry and a claim

## Notes

The browser run used the fake GitHub. The fake GitLab is covered by the integration tests only.
