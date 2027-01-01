<!-- Write in plain English: one fact in each sentence, 25 words at most, active voice.
Rules: CONTRIBUTING.md, "Writing Documentation". -->

## Summary

<!-- The smallest visual that makes the change clear: pseudocode, a call tree,
a file tree, Mermaid or a diff. One line of prose at most. -->

## Evidence

- **Before:** <failing test, output or screenshot>
- **After:** <passing test, output or screenshot>

## Merge Danger

**Door:** <one-way or two-way>

**Blast Radius:** <one word>

## Checklist

Tick what applies; strike through what does not (`- [ ] ~~item~~`) so a reviewer can tell "not applicable" from
"forgot".

- [ ] `make lint` and `npm run fmt:check` pass with no issues
- [ ] `go test ./...` passes
- [ ] If `.templ` files were changed, `make generate-templ` was re-run and generated `*_templ.go` files are committed
      alongside their sources
- [ ] If the UI changed, the matching mocks in `mockups/` (and `shell.js`, `index.html` or `COVERAGE.md` where affected)
      were updated with classes copied from the templ, and checked under `make mockups` at 1440, 820 and 390, in light
      and dark
- [ ] If templates were added outside `internal/view/`, `tailwind/input.css` has an `@source` for them
- [ ] If a new page was added, it's registered in `internal/router/router.go`
- [ ] If a route must be reachable before setup is complete, it's in the path check in `internal/middleware/setup.go`
- [ ] If schema changed, a new sequential SQL migration was added under `internal/db/migrations/` and `make migrate` was
      run
- [ ] PR title follows Conventional Commits (`feat:`, `fix:`, `chore:`, `docs:`, `tech:`, `test:`, `refactor:`, `perf:`,
      `build:`, `ci:`)
- [ ] PR is focused on a single concern
