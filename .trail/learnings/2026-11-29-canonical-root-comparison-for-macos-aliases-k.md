---
title: Canonical root comparison for macOS aliases
author: K.naleini
date: 2026-11-29
branch: main
touches:
  - ".github/workflows/ci.yml"
  - boundary_test.go
  - download.go
  - main.go
  - sharing.go
  - fifo_unix_test.go
  - fifo_windows_test.go
---

## Decided
Containment checks must compare EvalSymlinks results against a canonical served root. macOS temporary directories can expose /var while EvalSymlinks returns /private/var; using the raw root causes valid files to look outside the share. The new canonicalServedRoot helper is used only to normalize the configured root and existing state-file parent, while Windows path safety remains enforced by the explicit segment policy and platform hidden-attribute checks.

## Tried and ruled out
Changing each test fixture to pre-resolve its root would hide the production bug and would not help users who pass a symlinked --dir path.

## Watch out
EvalSymlinks is not a complete Windows 8.3 alias defense. Keep the existing Windows path policy and platform-specific acceptance tests; this change only fixes root spelling and state-sidecar matching across platform aliases.
