---
title: Reproduced share ZIP and state integrity review findings
author: K.naleini
date: 2026-11-29
branch: main
touches:
  - BACKLOG.md
  - AGENTS.md
  - opencode.json
---

## Decided
- BACKLOG items 23-26 record second-review findings, requested startup quick help, and narrowly scoped sharing ideas.
- Prioritize share ZIP read-time authorization, state sidecar exposure, malformed state loading, and concurrent state writers before interface additions.
- Reproductions ran through temporary Go overlay tests, leaving no new test file in the repo.
## Tried and ruled out
- A planning-time check alone is insufficient for ZIP authorization and size: replacing an allowed file with a symlink to an unselected sibling changed streamed bytes, and growing a file emitted more than planned.
- State-file identity checks alone are insufficient for the .tmp sidecar when an explicit state path is inside the served directory.
- Treating a successful main-browser login as proof for admin rate limiting is incorrect because the two doors use different secrets.
## Watch out
- loadShareStore can panic on a valid JSON array containing null and retain partially decoded records after a JSON error.
- A second process sharing a state path can overwrite a persisted revocation with its stale snapshot; Flush writes even when clean.
- Theme redirects accept a leading slash followed by backslash, which a browser interprets as an external authority.
- cleanShareRel trims significant filename spaces; root files matching API route names are shadowed.
