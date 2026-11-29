---
title: Bootstrap state parent before lock acquisition
author: K.naleini
date: 2026-11-29
branch: main
touches:
  - state_lock_unix.go
  - state_lock_windows.go
  - ui_test.go
---

## Decided
The default state file lives under a per-user ServeIt config directory that may not exist on first launch. Both Unix and Windows lock acquisition now create the state file parent with mode 0700 before opening the lock, so a fresh downloaded binary starts without manual directory setup.

## Tried and ruled out
Creating the directory only during snapshot writes is too late: the initial lock must be acquired before the first read or write. The regression test uses a missing nested parent to exercise that first-run path.

## Watch out
Explicit state-file paths still honor their parent and filesystem permissions. A genuine permission or read-only filesystem error should remain visible to the operator.
