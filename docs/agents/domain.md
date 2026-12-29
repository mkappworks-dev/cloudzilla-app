# Domain docs

Before exploring an area, read [`GLOSSARY.md`](../../GLOSSARY.md) and the ADRs in [`docs/adr/`](../adr/) that touch it.

- **Vocabulary.** When your output names a domain concept (an issue title, a refactor proposal, a hypothesis, a test
  name), use the term as `GLOSSARY.md` defines it, not a synonym it avoids. If the concept isn't there, either the
  project doesn't use that word (reconsider) or there is a real gap (note it for `/domain-modeling`).
- **ADR conflicts.** If your output contradicts an ADR, say so rather than silently overriding it:

  > _Contradicts ADR-NNNN (<title>), but worth reopening because…_
