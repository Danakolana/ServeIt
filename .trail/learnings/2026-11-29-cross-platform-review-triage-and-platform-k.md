---
title: Cross-platform review triage and platform security invariants
author: K.naleini
date: 2026-11-29
branch: main
touches:
  - BACKLOG.md
  - AGENTS.md
  - opencode.json
  - go.mod
---

## Decided
- BACKLOG item 22 records a platform-first validation sequence: CI on Windows/macOS/Linux, then guest URL selection, Windows password files, hidden filesystem attributes and risky roots, and dynamic Host handling.
- Preserve the existing Host-header, path-containment, share-state, and streamed stored-ZIP invariants. Treat the external review's patches as sketches, not ready-to-merge code.
- macOS ZIP compatibility, Windows 8.3/device-name behavior, state rename contention, and console rendering need affected-OS evidence before format or behavior changes.
## Tried and ruled out
- Do not infer that go.mod `go 1.24.0` pins CI to an unpatched Go binary: CI uses setup-go `1.24.x`.
- Do not use EvalSymlinks alone as an 8.3 hidden-file defense: it resolves symlinks, not necessarily Windows short-name aliases.
- Do not blindly retry every Windows os.Rename error, or change stored ZIPs to Deflate before reproducing extraction failure.
## Watch out
- Existing BACKLOG item 2 intentionally suppresses non-192.168 IPv4 addresses, so improving LAN selection needs an explicit update to that completed behavior and README.
- Windows os.FileInfo.Mode reports synthetic 0666/0444 bits; Unix group/other permission checks reject normal Windows password files.
- The repo currently has no Windows/macOS test job, only cross-builds. Its symlink tests may need privilege-aware skips on Windows without skipping other path security checks.
