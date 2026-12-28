# 21. Code navigation matches names from a parser, stored by file content

Status: accepted, 2026-12-28

## Context

People reading code want to go to a definition and find its uses, in the code browser and in reviews. Exact answers need
a compiler, or an index that the project's CI makes. The server is one binary without cgo, reads repositories it doesn't
trust, and since ADR 0020 has commits that only some people may see.

## Decision

- **A parser reads each file and names are matched by spelling.** Scopes inside a file are respected. Across files
  several definitions can match, and the box shows them all, the likeliest first.
- **What a file yields is stored by its content**, not by commit, and only when somebody looks a name up. The next
  commit reads only the files that changed.
- **Every answer starts from a commit the viewer may see**, and keeps only what is in it. The stored rows carry no
  permissions, so nothing in them has to change when a branch becomes private.
- **`gotreesitter` parses, behind `internal/symbols` only.** It is tree-sitter in pure Go, with a limit on time and
  memory for each file. Each grammar is its own package, so the GPL ones aren't linked.

## Considered options

- **SCIP indexes uploaded from CI.** Exact, but nothing works until each repository sets it up, and commits without a
  Run have no answer. It can still be added in front of this.
- **The code search index with patterns for definitions.** It covers the default branch only and takes comments and
  strings for code.
- **tree-sitter in WebAssembly.** Isolated, but it needs a runtime and a compiled grammar for each language.
- **An index for each commit.** Simple to ask, but each push to a large repository would store it all again.

## Consequences

A common name such as `Get` gives several definitions. The library is young and mostly one person's work; its version is
pinned and one package uses it, so it can be replaced. The server binary grows by about 12 MB. The first lookup in a
large repository takes a while to be complete, and its rows take hundreds of megabytes.
