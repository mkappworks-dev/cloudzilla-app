# Match pins to advisories: PyPI and RubyGems

Created: 2026-12-15
Category: enhancement
Status: done
Blocked by: 05

See [spec](../spec.md).

## What to build

Add the two remaining comparators to the matcher from ticket 05 so `pip` and `rubygems` pins are checked.

- PEP 440 ordering: epochs, release segments of any length, pre/post/dev releases, local versions ignored for
  comparison. A string that is not a valid PEP 440 version is `unparseable`.
- RubyGems ordering: dotted segments with numeric and alphabetic parts, where a segment containing a letter is a
  pre-release that sorts before the release. An invalid string is `unparseable`.
- Wire both into the OSV range evaluator for `ECOSYSTEM` ranges (PyPI and RubyGems advisories use `ECOSYSTEM`); `pip`
  package names are normalised on both sides (already done at ingest in ticket 03; assert it here).
- Remove the `unsupported` reason for these two managers.
- Tests: boundary and pre-release cases per ordering; real OSV fixtures for one PyPI and one RubyGems advisory; a
  `Gemfile.lock` pin and a `requirements.txt` `==` pin end to end through `ForDependencies`.

## Acceptance criteria

- [x] `pip` and `rubygems` pins match advisories through `ForDependencies`
- [x] Pre-release, post-release and epoch cases order correctly under PEP 440
- [x] Letter segments order correctly under gem ordering
- [x] Invalid versions come back `NotChecked: unparseable`
- [x] `docs/dependency-advisories.md` "Matching" lists all five orders

## Comments

Claude, 2026-12-15: `Gemfile.lock` records a native gem with its platform (`nokogiri (1.15.4-x86_64-linux)`), which is
not a valid `Gem::Version` (`_` is not allowed), so every native gem would come back `unparseable`. Matching drops a
known platform suffix before parsing (`stripGemPlatform`); the displayed version keeps it. The PyPI and RubyGems
fixtures are hand-written from GHSA-h5c8-rqwp-cp95 and GHSA-wq4h-7r42-5hrr.
