# 03: Language stats follow .gitattributes

Created: 2027-01-01
Category: enhancement
Status: done
Blocked by: 02

Spec: [../spec.md](../spec.md) (Language stats)

## Files

- `internal/service/language_service.go`, `internal/service/code_service_walk.go`, `internal/view/components/languages_bar.templ`, `docs/code-browser.md`

## Acceptance criteria

- [x] Each of the three attributes works, set and unset, from a nested file too
- [x] An unknown language name never reaches a page
- [x] A commit that changes only `.gitattributes` changes the stats and the stored main language
- [x] The benchmark on 100,000 files is in the PR
