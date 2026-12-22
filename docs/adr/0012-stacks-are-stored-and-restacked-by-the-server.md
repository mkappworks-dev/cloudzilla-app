# 12. Stacks are stored, and the server restacks a Child when its Parent merges

Status: accepted, 2026-12-15

A Stack is a server record (an ordered list of Pull requests), not something derived from "this PR's base branch is that
PR's head branch". Deriving it would need no new state, as Gerrit derives dependencies from parentage, but a renamed
branch or moved base would silently split a Stack, and `cz stack` needs a record to name. The base-branch rule is still
enforced, and a Pull request opened on another open one's head branch joins its Stack, so hand-built stacks keep
working.

When a Parent merges or is closed, the server moves the Child's base and replays the Child's own commits onto the new
tip, then does the same for each member above, rewriting their branches. Moving the base alone leaves a squash-merged
Parent's old commits in the Child's diff. A conflict or a branch protected against force pushes moves only the base and
marks the Child Needs restack.
