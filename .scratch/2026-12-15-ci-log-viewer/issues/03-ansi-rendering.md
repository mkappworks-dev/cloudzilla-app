# ANSI rendering

Created: 2026-12-15
Category: enhancement
Status: ready-for-agent
Blocked by: —

Spec: [../spec.md](../spec.md)

## What to build

Extend `view.ParseANSI` (`internal/view/ansi.go`) beyond 8 foreground hues and bold.

- Attributes: dim (2), italic (3), underline (4) and their resets (22, 23, 24).
- Backgrounds 40–47 and 100–107 map to `bg-*` token classes at low opacity (for example `bg-destructive/20`), so the
  text stays readable in both themes.
- 256-colour (`38;5;n`, `48;5;n`) and 24-bit (`38;2;r;g;b`) map to the nearest existing token class by hue; greys go to
  `text-muted-foreground`. No arbitrary colour is emitted, because Tailwind only scans `internal/view/**/*.templ`, so every class `ParseANSI` can emit must also appear in a `.templ` file,
  and add a test that every emitted class is present in the
  built CSS input.
- `\r` inside a line keeps the text after the last `\r` (a progress bar shows its final state); a trailing `\r\n` is
  trimmed.
- Every other escape is still dropped and a stray ESC still removed (existing tests stay green).

## Acceptance criteria

- [ ] Table-driven tests in `internal/view/ansi_test.go` for each attribute, background, 256 and 24-bit code and `\r`
- [ ] No class emitted by `ParseANSI` is missing from the generated CSS (test)
- [ ] A sample log with all of them reads correctly in light and dark at 1440
- [ ] `ESC[2J`, `ESC[?25l` and a lone `ESC` are still dropped
