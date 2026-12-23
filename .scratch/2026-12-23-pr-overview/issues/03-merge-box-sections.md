# Merge box with Stack and Requirements sections

Created: 2026-12-23
Category: enhancement
Status: done
Blocked by: 01

Spec: [../spec.md](../spec.md).

## Scope

- `mergeability_box.templ` and `merge_stack.templ`: a labelled Stack section (numbered rail, state marks, own row
  highlighted, "stays open" line) and a Requirements section, in one card with the actions in the footer.
- Rows that pass fold into one "N requirements met" line in every state; blockers and notes stay in view.
- The conflict commands fold behind "Resolve on your machine", open when the viewer has no Resolve conflicts button.
- The confirm dialog, restack and update-branch actions and every state keep their behaviour.
- `docs/pr-merge.md` and `docs/stacked-prs.md` (Merge box) describe the sections.

## Acceptance criteria

- [x] A pull request outside a Stack has no Stack section or section labels, and its passing rows fold
- [x] The box tests for every state still pass; new ones pin the Stack and Requirements labels
- [x] Checked at 1440, 820 and 390 in light and dark against the mock
- [x] `make generate-templ`, `make lint` and the component tests pass
