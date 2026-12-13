# 11. Frontend libraries are vendored as prebuilt bundles

Status: accepted, 2026-12-13

The repository has no JavaScript build: `package.json` holds only Prettier, and `cmd/server/frontend/` holds
hand-written scripts and one vendored `alpine.min.js`. A library that needs bundling, such as the CodeMirror 6 editor,
is built once outside the repository's own build and committed as a single minified file with its licence, so
`make build` and a release stay Go-only and the file is served and cached like any other asset. The cost is that an
upgrade is a manual rebuild and a diff nobody reviews line by line, so each bundle has a documented build recipe and a
size cap.
