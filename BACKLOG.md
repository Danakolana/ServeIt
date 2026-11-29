# Backlog

Do not start these until the owner explicitly says to begin implementation.
Each item below is the full brief. Ship them as written, and keep the UI simple, minimal, and sharp.

## 1. Terminal startup should look intentional

**Status: done.**

When the process starts, the terminal is the product’s front door. QR codes, URLs, credentials, and any other useful startup facts should read as one designed panel, not a debug dump.

- Group related lines: what is being served (`--dir`), port, whether file-browser auth is on, admin URL, and the admin username.
- Show the admin password only in that panel, labeled, and only when it was generated or supplied at startup. Do not scatter it in a second log line.
- Render QR codes so they sit with the URL they encode. Label each code in plain language (`Files`, `Admin`) and keep the blocks aligned.
- Add only information that helps the next action: LAN URL to open, admin URL, how to stop the process, and auth state. Skip noise.
- Plain ASCII is fine. The result should still look orderly in a normal terminal, including narrow widths.
- Startup logging from the standard library should not break the panel apart.

## 2. QR codes for the useful LAN address only

**Status: done.**

Today every up, non-loopback IPv4 interface gets its own file QR and admin QR. On a typical machine that includes a `192.168.x.x` LAN address and a `172.x.x.x` address from Docker, a VM, or another virtual NIC. The `172` code is the one people scan by mistake.

- Prefer `192.168.0.0/16`. Print QR codes and the primary URL for those addresses only.
- If no `192.168` address exists, fall back to loopback (`127.0.0.1`) so local use still has a code.
- Do not print QR codes for `172.16.0.0/12`, link-local, or other virtual ranges.
- The text panel may mention that other interfaces were skipped, in one short line, without extra QR codes.
- The owner observed two codes, one in the `192.168` range and one in `172`. After this change, a normal home LAN should show the `192.168` code only. (The spoken “198” range means `192.168`.)

## 3. Sortable columns on listings that deserve it

**Status: done.**

The file tables are the working surface: name, size, and modified time. If a listing is long enough to scan, those columns should sort.

- Main file browser, super-admin picker, and guest share page.
- Clicking a column header sorts by that column. A second click reverses it. The active column and direction are visible.
- Name sort is case-insensitive. Size sort is numeric. Modified sort is by timestamp.
- Directories can stay grouped above files unless the user has chosen size or date; pick one rule and use it on every table.
- Sorting is local to the current page. It must not drop the admin selection, and it must not refetch in a way that loses checked rows.
- Keep the control as the existing header text. No extra toolbar.

## 4. Choose files, then download them together

**Status: done.**

The user-facing file browser (and the guest share page, which is the same job for a visitor) only downloads one click at a time. A person should be able to tick several files in the current list, press one download action, and leave the rest to the server.

- Selection is for the current directory listing. State the count and the total size before the download starts.
- One primary action starts the transfer. After that, the panel owns the work: the user should not have to click each file or keep the tab focused on every response.
- Large files are the normal case. Do not buffer a whole archive in memory. Stream a zip, stored (no recompression), or an equally simple single-response archive, writing file bytes as they are read.
- Show clear progress or a clear “preparing / downloading” state, and a failure if a chosen path disappears mid-request.
- Empty selection does nothing. Selecting a folder means that folder’s contents are part of the archive; say so in the UI in one line.
- The main browser respects normal auth. A guest archive contains only paths already allowed by that share.
- Stay inside the current minimal layout: a checkbox column, a small action bar, and the existing type. No second visual system.

## 5. A small pass on the existing UI

**Status: done.**

The pages should stay simple, minimal, and polished. This is a refinement of the current browser, admin, and guest screens, not a redesign.

- Tighten spacing, type, and the header so the three pages feel like one product.
- Keep the light background, short labels, and the current density. Do not add illustrations, gradients, or extra chrome.
- Check the admin share cards and the file tables at a narrow width. Actions must remain reachable.
- Do not block items 1–4 on this pass, and do not restyle ahead of the selection and sort controls those items add.

## 6. Benchmark and improve multi-file LAN download throughput

**Status: implemented. Two-device LAN measurement remains pending.**

The archive already stores file bytes without compression and streams them, which is a good baseline for large files. For folder downloads, the browser's `?plan=1` request walks the full tree and the download request walks it again. The ZIP writer also flushes the HTTP response after every file. Both costs can matter when a folder contains thousands of small files.

- Benchmark a representative large file and a folder with many small files over loopback and a real LAN. Record time to first byte, total throughput, memory use, and request count.
- Remove the per-file flush if the benchmark shows it improves throughput while the transfer still starts promptly. Let the HTTP server buffer writes normally, or flush at a measured interval.
- Avoid the second full tree walk for the plan when it materially delays download start. Keep the selection count and size accurate enough for the UI, and preserve the current streaming, stored ZIP format and path checks.
- Keep single-file downloads on the direct file-serving path so the HTTP server can use its optimized file transfer behavior.
- Re-run the same benchmarks and retain only changes with a clear improvement and no meaningful memory regression.

Implementation: the ZIP writer no longer flushes after each file. The browser reuses its folder plan for the size display and makes a lightweight `?check=1` request before submitting the archive form, avoiding another full tree walk. The check still rejects missing selected paths and expired or unauthorized shares. Direct single-file links are unchanged.

Loopback probe (`PERF_PROBE=1 go test -run TestPerformanceProbe -v`): 2,000 files of 4 KiB each, three runs, median values. Click-to-first-byte fell from 35.2 ms to 14.8 ms; total click-to-complete fell from 108.9 ms to 70.4 ms; effective throughput rose from 74.1 to 114.5 MiB/s. Both flows used two requests; the preflight changed from a full plan to a lightweight check. Total Go allocation fell from about 76.9 to 72.2 MB per run. A 32 MiB single-file ZIP probe was noisy and did not show a clear gain. These numbers are local loopback results, not a physical LAN measurement.

## 7. Make every valid filename downloadable

**Status: implemented.**

The main browser currently mishandles several ordinary filesystem names. `http.ServeFile` redirects a request ending in `/index.html` to its directory, so an `index.html` file cannot be downloaded directly. Main-browser links also leave `#`, `?`, and percent sequences with URL semantics instead of encoding them as filename bytes. A symlink whose resolved target is a directory is rendered as a downloadable file.

- Serve direct files in both the main browser and guest shares with `os.Open` plus `http.ServeContent`, retaining HEAD, Range, modification time, MIME detection, and the current attachment filename.
- Add one path-to-URL helper that percent-encodes each path segment while preserving `/` separators. Use it for main listing links and breadcrumbs. Keep query-parameter paths encoded as query data.
- Classify an allowed symlink using its resolved target so a symlink to a directory receives directory navigation, sorting, and selection behavior.
- Handler tests cover nested `index.html`, spaces, Unicode, `#`, `?`, `%41`, literal `%`, and symlinked directories. They assert the rendered URL and the bytes returned by following it.

## 8. Protect open-mode servers from accidental exposure and DNS rebinding

**Status: core protections implemented; IPv6 and state-file alias follow-up implemented. Priority: critical.**

No password is the default. ServeIt now validates Host headers, supports an explicit listen address and hidden-file policy, and prints an open-mode warning. The remaining work is to expand platform-specific coverage and test the edge cases below.

- Validate the request Host before routing. Accept configured IP literals, loopback names, the machine hostname, and explicit names supplied by a repeatable `--allow-host` option. Reject other hosts consistently, including requests for files, search, shares, and admin APIs. **Implemented.**
- Replace the fixed IPv4-only bind with an explicit `--listen` address and support IPv6 listeners and bracketed IPv6 URLs. Preserve a predictable default and show every reachable address accurately at startup. **Implemented for private IPv6 addresses, bracketed URLs, and explicit IPv6 listen values; platform-specific display coverage remains.**
- Hide any path segment beginning with `.` by default. Enforce this in direct file access, listings, search, share creation and browsing, ZIP planning, checks, and archive generation. Add `--show-hidden` as an explicit opt-in. **Implemented.**
- Continue reserving the share-state file even when hidden files are enabled. On case-insensitive filesystems, identify the actual state file with filesystem identity (`os.SameFile` or an equivalent resolved comparison) rather than a case-sensitive spelling check. **Implemented for the active state path and aliases.**
- Print a concise startup warning when the full browser has no password. State whether hidden files are excluded and show the opt-in flag. **Implemented.**
- Add DNS-rebinding-style Host tests and table-driven hidden-path tests, including nested dot directories, alternate state-file casing, symlinks, search, and ZIP requests.

## 9. Separate durable share state from the served directory

**Status: state isolation, pruning, shutdown flushing, and bounded activity coalescing implemented; broader durability tests remain. Priority: high.**

Older releases wrote state inside the served root. Existing shares loaded from a read-only USB drive or mount failed on every view because activity persistence could not create and rename the temporary file; invalid JSON also aborted startup, and every view rewrote the complete file while expired and revoked records accumulated forever. Activity writes are now coalesced while durable mutations remain synchronous.

- Add an explicit `--state-file` option and environment equivalent. Choose a writable per-user default keyed by the canonical served root, with a documented compatibility or one-time migration path for existing state files. **Implemented with `SERVEIT_STATE_FILE`, per-user root-keyed defaults, and legacy-file migration.**
- Keep share creation and revocation durable before reporting success. Coalesce page-view, download-count, and idle-expiry writes over a short bounded interval, flush them during graceful shutdown, and document the maximum counter/activity loss after a crash. **Implemented with a 250 ms bounded activity flush and shutdown flush.**
- Never mutate the in-memory record permanently when persistence fails. Return a distinct internal/storage error and show an accurate 5xx response instead of “not found.” **Implemented for synchronous share creation and revocation; coalesced activity writes report failures through the logger and shutdown result.**
- If the state JSON is corrupt, atomically quarantine it with a timestamped backup name, start with an empty store, and print a warning containing the recovery path. Do not overwrite the only corrupt copy. **Implemented.**
- Prune revoked and long-expired shares using a documented retention window so the file and admin response stay bounded. **Implemented with a 30-day retention window.**
- Test read-only roots, unwritable state destinations, interrupted writes, corrupt JSON recovery, restart persistence, migration, and pruning. **Pruning, persistence failure, and coalesced activity coverage implemented.**

## 10. Harden authentication and HTTP trust boundaries

**Status: security baseline, CSP, and focused boundary tests implemented; broader proxy integration remains. Priority: high.**

The browser and admin doors now support separate credentials, constant-time checks, bounded failure throttling, same-origin mutation checks, and a restrictive script policy. Broader authentication and proxy test coverage remains.

- Always generate a separate admin password unless the owner explicitly supplies one. Do not reuse the browser password implicitly. **Implemented.**
- Support `SERVEIT_PASSWORD`, `SERVEIT_ADMIN_PASSWORD`, and restrictive password-file options. Define and test precedence without printing supplied secrets outside the existing startup credential panel. **Implemented.**
- Compare credentials in constant time and add bounded per-client authentication rate limiting for the browser and admin doors. Avoid global sleeps that let one client stall everyone else. **Implemented.**
- Require `application/json` for admin JSON mutations. Add Origin checks for authenticated state-changing browser requests where applicable. **Implemented and covered by mutation-boundary tests.**
- Ignore forwarded scheme and host headers by default. Honor them only behind an explicitly configured trusted proxy, then validate their syntax before generating share URLs. **Unconfigured forwarded headers are ignored; canonical URLs use the explicit public URL or the validated request host.**
- Add a Content Security Policy. Use per-response nonces for the existing embedded scripts/styles or move them to dedicated embedded asset routes; do not weaken the policy with unrestricted inline script execution. **Implemented for embedded scripts with per-response nonces.**
- Add authentication, rate-limit, Content-Type, proxy-spoofing, and CSP tests. **Implemented with focused rate-limit, content-type, forwarded-header, Host, and CSP coverage.**

## 11. Correct share activity, countdowns, and admin polling cost

**Status: download counting, server baselines, lazy QR generation, conditional polling, and focused activity tests implemented. Priority: medium.**

Download counters now exclude HEAD and Range requests, countdowns use server-provided baselines, and QR generation is lazy. Broader activity tests and lighter polling remain.

- Define a download as an initial successful GET. Do not count HEAD requests, and prevent video seeking or resume ranges from inflating the counter. Document the chosen resume behavior and test it with multiple Range requests. **Implemented for successful non-Range GETs; HEAD and Range requests are not counted.**
- Send server-derived remaining seconds to both pages. Decrement from that baseline with a monotonic browser timer; refresh the baseline after server activity instead of depending on the wall clock of the phone or computer. **Implemented and covered by template serialization tests.**
- Remove QR image generation from the share-list response. Generate or cache a QR only when the user opens its modal, using a small authenticated endpoint. **Implemented.**
- Document that revocation blocks new requests but does not recall bytes already sent on an established transfer. Do not add per-chunk store locking merely to terminate active transfers. **Documented in the security model.**
- Keep the 15-second list refresh lightweight and add tests for counters, Range/HEAD behavior, remaining-time serialization, and lazy QR generation. **Conditional ETags now make unchanged polling return 304; counter, countdown, and lazy-QR tests are covered.**

## 12. Make releases reproducible, least-privileged, and installable with Go

**Status: release workflow hardened and CI verification added; install and publishing verification remain. Priority: high before the next release.**

The module path now matches the GitHub repository. The release workflow still needs hardening: it publishes without first running tests or vet, grants `contents: write` to build jobs, interpolates the manual tag input directly into shell source, and references actions by mutable major-version tags.

- Verify `go install github.com/Danakolana/ServeIt@<new-tag>` in a clean environment. **Added to the release verification job.**
- Add a verification job that runs `go test ./...`, `go vet ./...`, and the supported cross-build matrix before publishing. The release job must depend on it. **Test and vet verification implemented; cross-build verification remains in the build matrix.**
- Give the workflow read-only permissions by default and grant `contents: write` only to the publishing job. **Implemented.**
- Pass manual inputs through environment variables, validate release tags against the intended version format, and ensure a manual release builds the commit identified by that tag. **Implemented.**
- Pin third-party actions to reviewed full commit SHAs with version comments. Include checkout, Go setup, artifact upload/download, and release publishing actions. **Implemented.**
- Test the workflow with a non-publishing pull-request or local workflow check, then publish the next patch release and verify all binaries plus `SHA256SUMS`. **Added a read-only pull-request/push CI workflow with test, race, vet, build, and cross-build jobs.**

## 13. Reduce filesystem work on large shares and searches

**Status: search cancellation, pooled ZIP buffering, lock-light share authorization, and benchmark instrumentation implemented; physical LAN coverage remains. Priority: medium.**

Path safety still calls `EvalSymlinks` repeatedly for ordinary entries, and ZIP walking can resolve the same descendant several times. Share activity authorization and persistence now use a versioned lock-light update, searches stop on cancellation, and ZIP streaming uses a pooled copy buffer. Path-resolution caching and benchmark coverage remain.

- Resolve the served root and selected share roots once. Use `Lstat`/`DirEntry.Type` to take the fast path for ordinary descendants, resolving actual symlinks before allowing them. Preserve the invariant that a symlink cannot escape the served root or its selected share root.
- Remove filesystem calls and persistence I/O from the share-store critical section. Copy the immutable authorization data under lock, validate outside it, then reacquire and recheck revocation/expiry before recording activity. **Implemented with versioned optimistic updates and serialized state writes.**
- Check `r.Context()` during search walking and stop promptly when the client disconnects or starts a replacement search. **Implemented.**
- Benchmark a reusable 256 KiB to 1 MiB ZIP copy buffer against the existing 32 KiB behavior for one large file and thousands of small files. Retain it only if throughput improves without material memory growth. **Implemented with a pooled 256 KiB buffer; benchmark coverage remains.**
- Extend the performance probe to report path-resolution calls, concurrent share latency, cancellation delay, allocations, first-byte time, and throughput. Include a real two-device LAN run. **The probe now reports all listed local metrics; the two-device LAN run still requires another device.**

## 14. Introduce a server object and focused security tests

**Status: named limits, logger consistency, and focused boundary tests improved; Server refactor remains. Priority: medium after tasks 7–13.**

Process-wide roots, passwords, templates, and the share store make tests mutate global state and prevent safe parallel execution. Main/share JavaScript and CSS also duplicate download and listing behavior, increasing the chance that a security or correctness fix reaches only one page.

- Move configuration, canonical root, templates, authentication, and share storage into a `Server` type with methods for handlers. Keep `main` responsible only for flags, construction, startup output, signals, and serving.
- Parse all templates through one constructor and expose shared embedded CSS/JavaScript from dedicated routes or template components with one implementation of sorting and multi-download behavior.
- Add table-driven tests for `cleanShareRel`, URL construction, authorization, case variants, backslashes, traversal, symlink boundaries, hidden paths, and state-file aliases. Run independent server instances in parallel where useful. **Added path and share-authorization boundary tables; Host, hidden-path, URL, symlink, and state-alias coverage is also present.**
- Replace mixed `fmt.Printf`/`log.Printf` handler diagnostics with one injected logger. Preserve concise user-facing startup output. **Touched handler diagnostics now use `log.Printf`.**
- Move user-visible limits such as search results, selected items, ZIP entries, and maximum lifetime into clearly named constants. Keep related validation messages and boundary tests tied to those constants. **Share limits are now named constants.**
- Treat variable shadowing, `utf8.RuneCountInString`, and terminal-width library choices as cleanup within touched code, not reasons for a standalone refactor.

## 15. Shut down gracefully without cutting off active downloads

**Status: implemented. Priority: high.**

ServeIt now handles SIGINT and SIGTERM explicitly. The first signal drains active requests and flushes share state; a second signal forces connections closed.

- Use `signal.NotifyContext` or equivalent handling for SIGINT and SIGTERM. On the first signal, stop accepting new connections and begin `http.Server.Shutdown` while existing requests continue. **Implemented.**
- Allow active downloads to finish without an arbitrary short deadline. A second signal should call `Server.Close` and force an immediate exit so the operator can always stop a stuck transfer. **Implemented.**
- Flush pending share-store activity before the graceful exit completes. Report flush or shutdown errors through the common logger and return a nonzero exit status when appropriate. **Implemented.**
- Print one concise shutdown message stating that active transfers are draining and that a second Ctrl+C forces exit. Do not interleave routine request noise with the startup or shutdown panels. **Implemented.**
- Add an integration test with a deliberately slow streaming response: confirm the first signal rejects new work but lets the active response finish, and confirm a second signal aborts it. Cover SIGTERM and persistence flushing without sending real signals to the main test process.

## 16. Optional label on a guest link

**Status: implemented.**

A guest page currently introduces itself with one fixed notice. The person who created the link should be able to say what the selection is, in the same short voice as the rest of the UI.

- On the create-share form, add two optional fields: a title and one sentence. Both may be left blank.
- When either is set, show it on the guest page above the file list. When both are blank, keep the current notice unchanged.
- Cap the title at 80 characters and the sentence at 240. Reject anything longer at creation time. Store both on the share record.
- The share URL stays a random token. Do not accept a custom path, slug, or link name.
- Show the title on the admin share card when one was set, so the card is recognizable without reading the item list. Omit it when blank.

## 17. Copy a guest link as Markdown

**Status: implemented.**

The admin share card already copies the raw URL. The same card should also copy one Markdown link, for pasting into a chat or note.

- Add one button, “Copy as Markdown”, beside the existing Copy action.
- The copied text is a single line: `[title](url)` when the share has a title from item 16, otherwise `[Shared files](url)`.
- No modal, preview, or format picker. Reuse the existing copy feedback.

## 18. Say why a guest link is gone

**Status: implemented.**

An expired link and a revoked link currently return the same plain-text error: “This share link has expired or was revoked.” A guest should see which of those two happened, on a page that belongs to the product.

- Render a small page in the active theme. Expired says the link has expired. Revoked says the link was revoked. One sentence each. No file list, no countdown, no retry that implies the link might still work.
- Unknown tokens stay “not found”. Do not use the expired or revoked page for a token that was never issued.
- Use the same two messages for the guest download and ZIP endpoints, so a failed download does not contradict the page.
- Keep the response status: gone for expired and revoked, not found for an unknown token.

## 19. Keyboard selection in the file list

**Status: implemented.**

The file tables already sort and already support multi-select with the pointer. The same list should be usable from the keyboard, without a new command system.

- On the main browser, the admin picker, and the guest page: `j` and `k` move a visible row highlight, Space toggles that row’s checkbox, and Enter opens a directory or follows the file’s existing link.
- Ignore these keys while focus is in an input, select, button, or other control.
- The highlight is local to the current listing. Sorting and paging the selection must not clear checked rows.
- No shortcut overlay and no second toolbar. If a hint fits the existing selection bar, one short line is enough.

## 20. Keep multi-select reachable on a phone

**Status: implemented.**

Guest links are opened from a QR code, usually on a phone. Classic, the default theme, puts the selection bar at the top of the table, so it scrolls away. Modern and Harbor already pin a dock; this item brings the default theme up to that job and makes the controls easier to hit.

- On a narrow viewport, keep the selection count and the Download action on screen while the listing scrolls. Use the existing bar or the existing dock. Do not invent a third action pattern.
- On all three listing pages, checkbox and primary-action hit areas are at least 44px on narrow viewports.
- Do not add a grid view, file-type filters, or a second visual system. Sorting by name, size, and modified time already exists and stays as it is.

## 21. Show when someone opens the QR

**Status: implemented.**

The QR dialog is the moment a link is handed to someone in the room. It should confirm that the other person got in, using the view count ServeIt already stores.

- While the dialog is open and the link has no page views, show one quiet line: “Waiting for someone to open it.”
- When the view count is at least one, change that line to “Opened” and include the count. Keep the count current while the dialog stays open.
- Check only while the dialog is open, then stop. Reuse the existing share list. Do not add a log, an IP address, or a name.
- A link that was already opened shows “Opened” immediately. Closing the dialog removes the extra check.

## 22. Validate and address the cross-platform review

**Status: implemented for the code and CI gates that can be verified on Linux. Windows console layout, Finder ZIP extraction, and live 8.3 alias behavior still need the affected operating system. Priority: high before the next release.**

This item records the findings in the external ServeIt review against the current source. Its code patches are suggestions, not approved implementations. Keep the existing Host, path-containment, state-file, and ZIP security invariants while making these changes. Items 8–14 already track some related work; use this item for the new platform-specific acceptance checks rather than treating completed work there as undone.

### First: make platform failures observable (review P5)

- Run the test and vet suites in CI on Linux, Windows, and macOS, while retaining SHA-pinned actions and the existing cross-builds. Add a small build/start/HTTP smoke test on each OS with a temporary served directory and a free port. Test a visible file, admin auth, guest-link creation, and hidden-path rejection. Do not assume a fixed port or pipe `curl` into a command that can fail on a broken pipe.
- Keep race testing where supported. If a Windows test cannot create a symlink because of privileges, skip only that symlink-dependent case with an explicit reason; still test the other path boundaries. Require a green platform matrix before tagging a release and add that gate to `RELEASING.md`.

### Then: fix confirmed correctness and exposure issues (P1, P2, P3, P6, P11)

- **Guest URLs:** When an admin request arrives through a validated, reachable non-loopback Host, prefer that origin for its guest links; preserve `--public-url` precedence and the request's actual HTTP/TLS scheme. Add tests for `10.x`, `172.16–31.x`, IPv6, localhost fallback, and explicit public URLs. For startup QR discovery, distinguish physical and virtual interfaces instead of excluding every non-`192.168` IPv4 address. Rank a usable primary route and physical private interfaces before virtual ones; never silently advertise loopback as a guest-reachable address. Update the conflicting range claims in README and completed item 2 when the new behavior is implemented.
- **Windows password files:** POSIX permission bits reported by Go do not represent Windows ACLs, so the current `Mode().Perm()` check rejects ordinary Windows files. Keep the restrictive check on Unix; define and test Windows behavior separately and document that file ACLs control access there. Cover both password-file flags.
- **Accidental root exposure:** In unauthenticated mode, refuse a filesystem/drive root or the user's home directory unless the user explicitly opts in; check filesystem identity, not just spelling. Respect macOS/Windows hidden attributes as well as dot-prefixed names in listings, search, direct access, shares, and ZIPs, including hidden ancestors and symlink targets. Test `--show-hidden` and ensure it never exposes the reserved share-state file. Document the behavior and the dedicated-share-folder recommendation.
- **Host changes:** Refresh or safely validate IP-literal Hosts after interface changes, and cover the local hostname and `.local` spelling where applicable. Keep arbitrary DNS names rejected unless explicitly allowed. Test a network change without restart and preserve DNS-rebinding and admin-Origin checks. Do not adopt a blanket Host-header relaxation without these tests.
- **Idle timer:** A HEAD request to a guest page currently calls `Touch`, inflating page views and extending idle expiry. Skip activity updates for HEAD, test HEAD versus GET, and add `X-Robots-Tag: noindex` to guest responses. GET-based previews cannot be reliably distinguished from visits.

### Verify on the affected OS before choosing a fix (P4, P7, P8, P9)

- **Windows paths:** Test 8.3 aliases, alternate data streams, reserved device names, and trailing dot/space requests against direct files, shares, search, and ZIP selection. Reject unsafe Windows path segments before filesystem access and check the actual target's hidden status. The review's resolved-path patch alone does not establish 8.3 alias safety. Test that reserved-device requests fail promptly.
- **Windows state writes:** Exercise repeated create/revoke/activity flushes while another process scans or holds the state file. If transient sharing violations are reproduced, retry only those errors with a bounded delay and retain durable mutation and atomic replacement guarantees. Do not retry permission or disk failures indiscriminately.
- **macOS ZIP:** Open a streamed multi-file ZIP with Finder Archive Utility and verify it with `unzip -t` and `ditto`. Keep stored, streaming ZIPs if compatible. Only if an incompatibility is reproduced should the archive format change, with throughput, memory, README, and ZIP tests updated together. Test extraction of Persian filenames on Windows and macOS and document or handle name collisions and Windows-invalid names if observed.
- **Windows console:** Confirm terminal width and QR layout in Windows Terminal and legacy consoles. Replace the hard-coded width if it causes poor layout; test Unicode QR scanability before adding an ASCII mode. Document how to run from PowerShell if double-click startup errors disappear too quickly. The review's claim that QR columns always stack is an estimate, not a measured result.

### Small confirmed fixes and documentation, after the platform gate

- Bound/prune the per-IP authentication limiter without scanning the full map on every attempt; test memory growth and shared-proxy lockout behavior. Add an explicit HTTP idle timeout and sensible maximum header size. Pass the response writer to `http.MaxBytesReader`; use a typed sentinel instead of comparing download-error text; return `[]` rather than `null` for empty nonblank search results.
- Make `j`/`k` shortcuts work with non-Latin keyboard layouts in both `static/app.js` and `static/keys.js`, without breaking input focus or other shortcuts. Add `dir="auto"` to file names and breadcrumbs in the Classic templates, matching Modern and Harbor.
- Explain that startup QR payloads can contain Basic Auth credentials and that plain HTTP is used unless a TLS reverse proxy and `--public-url` are configured. Decide separately whether credential-free QR login or built-in TLS is needed. Note that bearer share tokens and state are sensitive on disk, especially where POSIX mode bits do not apply.
- Add a security contact/reporting route and dependency-update policy after the maintainer chooses them. Add a LICENSE only after the owner chooses its terms. Consider a `--version` flag and extra release targets as release usability work, not fixes for this review.

### Evidence-gated or optional follow-ups

- Measure search traversal and state-file identity checks on large trees before introducing indexes or caches; those changes can make access control stale. Keep `Server` extraction and template deduplication under item 14, and avoid a large refactor as a prerequisite for the platform fixes.
- Treat inline previews, an IPv6-default listener, native TLS, ZIP-name normalization, and broad console redesign as product choices. The current code already supports an explicit IPv6 listener and a TLS proxy via `--public-url`.
- CI selects the latest `1.24.x` patch through `GO_VERSION`, while `go.mod` declares the minimum required version. Check actual build versions and vulnerability results before raising the minimum or adding a scanner.

Implementation: CI tests, vets, and race-tests on Linux, Windows, and macOS. Guest links prefer a validated non-loopback request host, then a ranked physical private address, and keep `--public-url` first. Windows password files rely on ACLs. Serving `/` or the home directory requires `--allow-sensitive-root`. Dot names and platform hidden attributes are excluded unless `--show-hidden` is set, and the state file stays reserved. IP-literal Hosts are rechecked against current interfaces, and `hostname.local` is accepted. HEAD does not extend idle expiry. Guest responses send `X-Robots-Tag: noindex`. The auth limiter is scoped per door and pruned. The server sets an idle timeout and a maximum header size. `j` and `k` follow the physical key as well as the typed character. Classic names use `dir="auto"`. A license and a dedicated security contact still wait for the maintainer; report issues through the GitHub repository until then. Finder extraction, Windows console QR layout, and live 8.3 alias checks still need those systems.

## 23. Close newly reproduced share and state boundaries

**Status: implemented with regression tests. Priority: critical before the next release.**

These cases were found in a second repo-wide review. The reproductions used a temporary Go overlay and left no test file in the repository. Each fix needs a permanent regression test. Preserve streaming and the existing selected-file and served-root boundaries.

- **Recheck ZIP entries when opened.** `collectZipEntries` validates a guest's selected path, but `streamStoredZip` later opens `entry.rel` again. In a reproduction, replacing `shared/a.txt` with a symlink to an unselected `private.txt` between those steps put the private bytes in the guest ZIP. A local process must be able to change the served tree for this to happen. Revalidate the opened file's identity and resolved location against the live share selection, or retain safe handles through the transfer. Test replacements with symlinks and renames after planning and during streaming. Apply the same check to individual guest downloads.
- **Enforce ZIP limits during transfer.** The 10 GiB cap is checked against sizes at planning time. A file that grows after planning is streamed without a byte limit; a one-byte planned file was reproduced as a 21-byte archive entry. Bound the bytes actually copied, fail a changed entry clearly, and test growth and replacement without buffering whole files.
- **Protect state sidecars.** `isShareStatePath` hides the active JSON file by identity, but not its `.tmp` sibling when `--state-file` points inside the served root. A reproduction downloaded that sibling directly. Reserve the active state file, temporary file, and quarantine/backup names in browsing, search, shares, and ZIPs, including aliases. Prefer an out-of-root state location and test the explicit in-root override.
- **Load state transactionally.** A valid JSON array containing `null` currently panics in `loadShareStore`/`prune`. A JSON type error can leave partially decoded shares in memory even after the file is quarantined. Decode into a temporary value, validate record shape and bounds, then install it only on full success. Quarantine malformed data and start with an empty store without a panic; test both cases.
- **Prevent concurrent writers from undoing revocation.** Two processes using the same state path can hold separate snapshots. A reproduction revoked a link in one store, then `Flush` in the other restored the active record on disk. Use an exclusive state lock or a conflict-aware persistence protocol, with clear startup behavior when the state is already owned. Test two processes and restart after revocation. Avoid rewriting a clean snapshot during shutdown.
- **Reject special files.** On Unix, a FIFO passes share selection and ZIP planning as if it were a regular file; opening it can block a request. Accept regular files and directories only in listings, direct downloads, share selection, and archive traversal. Test FIFOs and other special file modes without blocking the suite.

## 24. Fix newly reproduced correctness and HTTP edge cases

**Status: implemented with regression tests. Priority: high after item 23.**

- **Preserve exact filenames.** `cleanShareRel` trims whitespace from the entire requested path. With both `note` and `note ` present, requesting `note%20` returned the bytes of `note` in a reproduction. Treat spaces as filename data; reject traversal and invalid paths without silently changing a valid name. Cover leading/trailing spaces through browsing, shares, search, selection, and ZIP. This completes the valid-filename promise in item 7.
- **Make served files reachable when names collide with routes.** A root file named `search` is shadowed by `/search`; `admin` is shadowed by `/admin` and gets an auth challenge. Test all reserved routes and nested folders. Give file links a separate, unambiguous download path or another route design that preserves existing bookmarks and auth.
- **Close a theme redirect ambiguity.** `safeThemeReturn` accepts a path beginning `/\`; the `/theme` response emits it as a `Location`, while browser URL parsing treats it as an external authority. Reject backslashes and other nonlocal redirect forms, then test the browser interpretation as well as the raw header.
- **Keep authentication throttles independent.** A successful browser login deletes the same IP's limiter entry used by admin auth. Repeated wrong admin passwords followed by a correct browser login never reach the admin block in a reproduction. Separate the two authentication scopes and test mixed attempts, including the existing shared-proxy behavior in item 22.
- **Make expiry visible without a mutation.** The admin share list ETag changes on store writes, but a link also becomes expired just by time passing. A request with the prior ETag returned `304` after expiry in a reproduction. Ensure time-based status is refreshed; preserve lightweight polling and test expiry with no intervening activity.
- **Report shutdown persistence failure.** `serveWithSignalChannel` logs a failed final `shareStore.Flush` but returns success. Propagate that failure as a nonzero process exit, and test it with an unwritable state destination. This finishes the error-reporting requirement in item 15.
- **Handle empty configured passwords explicitly.** A file containing only a newline is accepted as an empty browser password, leaving it unprotected despite the explicit `--password-file` choice. Reject an empty secret from an explicitly supplied file; define the same behavior for explicit environment credentials and test both doors.
- **Search a symlinked served root.** Serving files works when `--dir` itself is a symlink, but recursive search walks the unresolved alias and rejects matches against `resolvedRoot`. Walk the canonical root while emitting stable relative links; test listing, search, and download from the same symlinked root.
- **Tie guest countdowns to successful activity.** In Modern/Harbor, the guest page resets its displayed idle timer after `S.zip` returns even when the save picker was canceled or the request failed; Classic does the same before starting a ZIP. Update the local countdown only after a successful server response, and refresh from the server when needed. Keep browser and server expiry messages consistent.
- **Repair the screenshot tooling.** `scripts/capture-docs.sh` posts to the admin create-share endpoint without its required `X-ServeIt-Request` header, so the script cannot generate the share screenshot. Add the header and a small self-check before publishing updated screenshots. Keep demo tooling out of release-critical CI.

## 25. Show a short CLI guide when ServeIt starts

**Status: implemented in the startup panel; visual platform checks remain. Priority: medium.**

The startup panel now explains the Files → Admin → expiring guest link workflow, shows `--dir`, `--port`, and `--listen`, and points to `--help`. It stays within the existing panel so URLs and QR codes remain grouped. The README explains the guide. Confirm layout at narrow widths on Windows and macOS, then refresh the startup screenshot; the Linux rendering is covered by a focused test.

## 26. Small features that fit selective LAN sharing

**Status: implemented. Download all, expiry presets, share-this-folder, and an optional one-download link are in the admin and guest pages. Priority: low after correctness and platform work.**

- Add a prominent **Download all** action to a guest link that contains several files or folders. Reuse the existing selected-path ZIP endpoint and limits, so a phone visitor does not have to tick every row.
- Add three clear expiry presets in the admin create-link form, such as “15 minutes,” “1 hour,” and “Today,” while retaining the current idle and hard-limit controls for precise choices. Show the actual expiry before creation.
- Offer a **Share this folder** shortcut from the admin folder view that preselects the current folder and opens the existing expiry controls. Keep the exact selected path visible before the link is created.
- Explore an optional **one-use link** for handing a file to one recipient. Define “use” as a completed initial download and handle concurrent requests atomically; do not count HEAD or failed requests. Ship only if that simple model remains clear to users.
