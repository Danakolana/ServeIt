package main

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestZipRechecksSymlinkSwapAndGrownFiles(t *testing.T) {
	dir := t.TempDir()
	restoreRoot(t, dir)
	if err := os.Mkdir(filepath.Join(dir, "shared"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "shared", "a.txt"), []byte("visible"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "private.txt"), []byte("SECRET-BYTES"), 0o644); err != nil {
		t.Fatal(err)
	}
	entries, _, err := collectZipEntries([]string{"shared/a.txt"}, func(rel string) bool {
		return rel == "shared/a.txt" || strings.HasPrefix(rel, "shared/")
	})
	if err != nil || len(entries) != 1 {
		t.Fatalf("collect: %v %#v", err, entries)
	}
	if err := os.Remove(filepath.Join(dir, "shared", "a.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "private.txt"), filepath.Join(dir, "shared", "a.txt")); err != nil {
		t.Skip("symlink not permitted: " + err.Error())
	}
	recorder := httptest.NewRecorder()
	started, err := streamStoredZip(recorder, entries, func(rel string) bool {
		return rel == "shared/a.txt" || strings.HasPrefix(rel, "shared/")
	})
	if err == nil || bytes.Contains(recorder.Body.Bytes(), []byte("SECRET-BYTES")) {
		t.Fatalf("swapped symlink was packed, started=%v err=%v", started, err)
	}

	if err := os.Remove(filepath.Join(dir, "shared", "a.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "shared", "a.txt"), bytes.Repeat([]byte("x"), 21), 0o644); err != nil {
		t.Fatal(err)
	}
	entries[0].size = 1
	entries[0].resolved = "shared/a.txt"
	recorder = httptest.NewRecorder()
	if _, err := streamStoredZip(recorder, entries, nil); !errors.Is(err, errEntryChanged) {
		t.Fatalf("grown file err=%v", err)
	}
}

func TestRawRootAliasUsesCanonicalContainment(t *testing.T) {
	physical := t.TempDir()
	alias := physical + "-alias"
	if err := os.Symlink(physical, alias); err != nil {
		t.Skip("symlink not permitted: " + err.Error())
	}
	previousRoot, previousResolved := root, resolvedRoot
	root, resolvedRoot = alias, alias
	t.Cleanup(func() { root, resolvedRoot = previousRoot, previousResolved })
	if err := os.WriteFile(filepath.Join(physical, "visible.txt"), []byte("visible"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := secureResolve("visible.txt"); err != nil {
		t.Fatalf("secureResolve rejected a symlinked root alias: %v", err)
	}
	entries, _, err := collectZipEntries([]string{"visible.txt"}, nil)
	if err != nil || len(entries) != 1 {
		t.Fatalf("collect through root alias: %v %#v", err, entries)
	}
}

func TestStateSidecarsNullRecordsAndExclusiveLock(t *testing.T) {
	dir := t.TempDir()
	statePath := filepath.Join(dir, "custom.json")
	previousRoot, previousResolved, previousPaths := root, resolvedRoot, activeStatePaths
	root, resolvedRoot, activeStatePaths = dir, dir, []string{statePath}
	t.Cleanup(func() {
		root, resolvedRoot, activeStatePaths = previousRoot, previousResolved, previousPaths
	})
	for _, rel := range []string{"custom.json", "custom.json.tmp", "custom.json.lock", "custom.json.corrupt-2026"} {
		if !isShareStatePath(rel) {
			t.Fatalf("state sidecar %s was not reserved", rel)
		}
	}

	if err := os.WriteFile(statePath, []byte("[null]"), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := loadShareStore(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if len(store.shares) != 0 {
		t.Fatalf("null record loaded %#v", store.shares)
	}
	store.Close()
	matches, err := filepath.Glob(statePath + ".corrupt-*")
	if err != nil || len(matches) != 1 {
		t.Fatalf("quarantine=%v err=%v", matches, err)
	}

	partial := []byte(`[{"ID":"ok","Token":"tok"}, 1]`)
	if err := os.WriteFile(statePath, partial, 0o600); err != nil {
		t.Fatal(err)
	}
	store, err = loadShareStore(statePath)
	if err != nil || len(store.shares) != 0 {
		t.Fatalf("partial decode loaded %#v err=%v", store, err)
	}
	store.Close()

	if err := os.WriteFile(statePath, []byte("[]"), 0o600); err != nil {
		t.Fatal(err)
	}
	first, err := loadShareStore(statePath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(first.Close)
	if _, err := loadShareStore(statePath); err == nil || !strings.Contains(err.Error(), "already in use") {
		t.Fatalf("second store err=%v", err)
	}
	created, err := first.Create(nil, 15, 60, "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Revoke(created.ID); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := first.Flush(); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(statePath)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("clean shutdown rewrote share state")
	}
	first.Close()
	reloaded, err := loadShareStore(statePath)
	if err != nil {
		t.Fatal(err)
	}
	defer reloaded.Close()
	if len(reloaded.shares) != 1 || !reloaded.shares[0].Revoked {
		t.Fatalf("revocation did not survive reload: %#v", reloaded.shares)
	}
}

func TestSpecialFilesAreRejectedWithoutBlocking(t *testing.T) {
	dir := t.TempDir()
	restoreRoot(t, dir)
	fifo := filepath.Join(dir, "queue")
	if err := makeFIFO(fifo); err != nil {
		t.Skip("fifo not permitted: " + err.Error())
	}
	done := make(chan error, 1)
	go func() {
		_, _, err := collectZipEntries([]string{"queue"}, nil)
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, errNotRegular) {
			t.Fatalf("fifo selection err=%v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("fifo selection blocked")
	}
	entries, err := readDir(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Name == "queue" {
			t.Fatal("fifo was listed")
		}
	}
}

func TestExactFilenamesAndUnshadowedRoutes(t *testing.T) {
	previousPolicy := windowsPathPolicy
	windowsPathPolicy = false
	t.Cleanup(func() { windowsPathPolicy = previousPolicy })
	got, err := cleanShareRel("note ", false)
	if err != nil || got != "note " {
		t.Fatalf("cleanShareRel(note )=%q %v", got, err)
	}
	windowsPathPolicy = true
	if _, err := cleanShareRel("CON", false); err == nil {
		t.Fatal("reserved Windows device name was accepted")
	}
	if _, err := cleanShareRel("file:stream", false); err == nil {
		t.Fatal("alternate data stream was accepted")
	}
	windowsPathPolicy = false

	dir := t.TempDir()
	restoreRoot(t, dir)
	if runtime.GOOS != "windows" {
		if err := os.WriteFile(filepath.Join(dir, "note "), []byte("spaced"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "note"), []byte("plain"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "search"), []byte("file-search"), 0o644); err != nil {
		t.Fatal(err)
	}
	password = ""
	if err := initTemplates(); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	if err := registerUIRoutes(mux); err != nil {
		t.Fatal(err)
	}
	mux.HandleFunc("/search", withAuth(searchHandler))
	mux.HandleFunc("/d/", withAuth(browseHandler))
	mux.HandleFunc("/", withAuth(browseHandler))

	if runtime.GOOS != "windows" {
		spaced := httptest.NewRecorder()
		mux.ServeHTTP(spaced, httptest.NewRequest(http.MethodGet, "/d/note%20", nil))
		if spaced.Body.String() != "spaced" {
			t.Fatalf("spaced file body=%q status=%d", spaced.Body.String(), spaced.Code)
		}
	}
	search := httptest.NewRecorder()
	mux.ServeHTTP(search, httptest.NewRequest(http.MethodGet, "/search?q=", nil))
	if search.Code != http.StatusOK || !strings.Contains(search.Body.String(), "[") {
		t.Fatalf("search route status=%d body=%s", search.Code, search.Body.String())
	}
	file := httptest.NewRecorder()
	mux.ServeHTTP(file, httptest.NewRequest(http.MethodGet, "/d/search", nil))
	if file.Body.String() != "file-search" {
		t.Fatalf("shadowed file body=%q status=%d", file.Body.String(), file.Code)
	}
	listing := httptest.NewRecorder()
	browseHandler(listing, httptest.NewRequest(http.MethodGet, "/", nil))
	if !strings.Contains(listing.Body.String(), "/d/search") || !strings.Contains(listing.Body.String(), `dir="auto"`) {
		t.Fatal("listing did not link the reserved filename through /d/")
	}
}

func TestThemeRedirectRejectsBackslash(t *testing.T) {
	for _, next := range []string{"/%5Cevil.example", "/%5C%5Cevil.example/path"} {
		recorder := httptest.NewRecorder()
		themeHandler(recorder, httptest.NewRequest(http.MethodGet, "/theme?name=classic&next="+next, nil))
		if got := recorder.Header().Get("Location"); got != "/" {
			t.Fatalf("next %s location=%q", next, got)
		}
	}
}

func TestAuthenticationScopesStayIndependent(t *testing.T) {
	previousPassword, previousAdmin, previousLimiter := password, adminPassword, authLimiterStore
	password, adminPassword = "browser-secret", "admin-secret"
	authLimiterStore = newAuthLimiter()
	t.Cleanup(func() {
		password, adminPassword, authLimiterStore = previousPassword, previousAdmin, previousLimiter
	})
	browser := withAuth(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	admin := withAdminAuth(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	for attempt := 0; attempt < authFailureLimit+1; attempt++ {
		req := httptest.NewRequest(http.MethodGet, "/admin", nil)
		req.RemoteAddr = "192.0.2.40:9"
		admin.ServeHTTP(httptest.NewRecorder(), req)
	}
	validBrowser := httptest.NewRequest(http.MethodGet, "/", nil)
	validBrowser.RemoteAddr = "192.0.2.40:9"
	validBrowser.SetBasicAuth("admin", password)
	if rec := httptest.NewRecorder(); true {
		browser.ServeHTTP(rec, validBrowser)
		if rec.Code != http.StatusNoContent {
			t.Fatalf("browser login status=%d", rec.Code)
		}
	}
	blocked := httptest.NewRequest(http.MethodGet, "/admin", nil)
	blocked.RemoteAddr = "192.0.2.40:9"
	blocked.SetBasicAuth("admin", adminPassword)
	recorder := httptest.NewRecorder()
	admin.ServeHTTP(recorder, blocked)
	if recorder.Code != http.StatusTooManyRequests {
		t.Fatalf("admin limiter cleared by browser login, status=%d", recorder.Code)
	}
}

func TestShareListETagChangesWhenTimeExpiresLink(t *testing.T) {
	store := &ShareStore{shares: []*Share{{ID: "id", Token: "token", ExpiresAt: time.Now().Add(time.Hour), HardExpiresAt: time.Now().Add(2 * time.Hour)}}}
	active := store.listETag(time.Now())
	store.shares[0].ExpiresAt = time.Now().Add(-time.Second)
	if store.listETag(time.Now()) == active {
		t.Fatal("expiry did not change the share-list ETag")
	}
}

func TestGuestHeadDoesNotTouchActivity(t *testing.T) {
	dir := t.TempDir()
	restoreRoot(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	previous := shareStore
	shareStore = &ShareStore{shares: []*Share{{ID: "id", Token: "token", Items: []ShareItem{{Path: "a.txt"}}, ExpiresAt: time.Now().Add(time.Hour), HardExpiresAt: time.Now().Add(2 * time.Hour), IdleTimeoutMinutes: 15}}}
	t.Cleanup(func() { shareStore = previous })
	head := httptest.NewRecorder()
	shareHandler(head, httptest.NewRequest(http.MethodHead, "/s/token/?path=a.txt", nil))
	if head.Code != http.StatusOK || head.Header().Get("X-Robots-Tag") != "noindex" || shareStore.shares[0].PageViews != 0 || shareStore.shares[0].Downloads != 0 {
		t.Fatalf("HEAD status=%d robots=%q views=%d downloads=%d", head.Code, head.Header().Get("X-Robots-Tag"), shareStore.shares[0].PageViews, shareStore.shares[0].Downloads)
	}
	page := httptest.NewRecorder()
	shareHandler(page, httptest.NewRequest(http.MethodGet, "/s/token/", nil))
	if page.Code != http.StatusOK || shareStore.shares[0].PageViews != 1 {
		t.Fatalf("GET status=%d views=%d", page.Code, shareStore.shares[0].PageViews)
	}
}

func TestEmptyExplicitSecretsAreRejected(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "password")
	if err := os.WriteFile(file, []byte("\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := configuredSecret("", file, "SERVEIT_PASSWORD"); err == nil {
		t.Fatal("empty password file was accepted")
	}
	t.Setenv("SERVEIT_ADMIN_PASSWORD", "\n")
	if _, err := configuredSecret("", "", "SERVEIT_ADMIN_PASSWORD"); err == nil {
		t.Fatal("empty admin environment password was accepted")
	}
}

func TestShutdownReportsStateFlushFailure(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	blocked := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(blocked, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	previous := shareStore
	shareStore = &ShareStore{path: filepath.Join(blocked, "state.json"), activityDirty: true}
	t.Cleanup(func() { shareStore = previous })
	server := &http.Server{Handler: http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})}
	signals := make(chan os.Signal, 1)
	signals <- os.Interrupt
	if err := serveWithSignalChannel(server, listener, signals); err == nil {
		t.Fatal("shutdown flush failure was ignored")
	}
}

func TestRequestBaseURLPrefersReachableHost(t *testing.T) {
	previousPublic, previousPort := publicBaseURL, serverPort
	publicBaseURL = ""
	serverPort = "8080"
	t.Cleanup(func() { publicBaseURL, serverPort = previousPublic, previousPort })
	for _, test := range []struct {
		host string
		want string
	}{
		{host: "10.1.1.8:8080", want: "http://10.1.1.8:8080"},
		{host: "172.16.4.4:8080", want: "http://172.16.4.4:8080"},
		{host: "[fd00::10]:8080", want: "http://[fd00::10]:8080"},
	} {
		req := httptest.NewRequest(http.MethodGet, "http://"+test.host+"/admin", nil)
		req.Host = test.host
		if got := requestBaseURL(req); got != test.want {
			t.Fatalf("requestBaseURL(%s)=%s want %s", test.host, got, test.want)
		}
	}
	publicBaseURL = "https://files.example.test"
	if got := requestBaseURL(httptest.NewRequest(http.MethodGet, "http://10.1.1.8/admin", nil)); got != publicBaseURL {
		t.Fatalf("public URL precedence = %s", got)
	}
	publicBaseURL = ""
	local := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/admin", nil)
	local.Host = "127.0.0.1:8080"
	if got := requestBaseURL(local); got == "http://127.0.0.1:8080" && len(mustDiscover()) > 0 && !localOnlyURL(mustDiscover()[0]) {
		t.Fatalf("loopback admin request did not prefer a LAN origin: %s", got)
	}
}

func TestSearchWalksCanonicalRoot(t *testing.T) {
	real := t.TempDir()
	if err := os.WriteFile(filepath.Join(real, "needle.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "linked-root")
	if err := os.Symlink(real, link); err != nil {
		t.Skip("symlink not permitted: " + err.Error())
	}
	previousRoot, previousResolved := root, resolvedRoot
	root, resolvedRoot = link, real
	t.Cleanup(func() { root, resolvedRoot = previousRoot, previousResolved })
	recorder := httptest.NewRecorder()
	searchHandler(recorder, httptest.NewRequest(http.MethodGet, "/search?q=needle", nil))
	if !strings.Contains(recorder.Body.String(), "needle.txt") {
		t.Fatalf("search body=%s", recorder.Body.String())
	}
}

func TestOneUseLinkIsConsumedAtomically(t *testing.T) {
	dir := t.TempDir()
	restoreRoot(t, dir)
	if err := os.WriteFile(filepath.Join(dir, "once.txt"), []byte("once"), 0o644); err != nil {
		t.Fatal(err)
	}
	state := filepath.Join(t.TempDir(), "state.json")
	store := &ShareStore{path: state}
	created, err := store.Create([]ShareItem{{Path: "once.txt", Name: "once.txt"}}, 15, 60, "", "", true)
	if err != nil {
		t.Fatal(err)
	}
	previous := shareStore
	shareStore = store
	t.Cleanup(func() { shareStore = previous })
	first := httptest.NewRecorder()
	shareHandler(first, httptest.NewRequest(http.MethodGet, "/s/"+created.Token+"/?path=once.txt", nil))
	if first.Code != http.StatusOK || first.Body.String() != "once" {
		t.Fatalf("first download status=%d body=%q", first.Code, first.Body.String())
	}
	second := httptest.NewRecorder()
	shareHandler(second, httptest.NewRequest(http.MethodGet, "/s/"+created.Token+"/?path=once.txt", nil))
	if second.Code != http.StatusGone {
		t.Fatalf("second download status=%d body=%s", second.Code, second.Body.String())
	}
}

func TestSensitiveRootAndHostRefresh(t *testing.T) {
	if got := sensitiveRootReason("/"); got != "filesystem root" && got != "home directory" {
		if filepath.Dir(string(filepath.Separator)) == string(filepath.Separator) && got == "" {
			t.Fatalf("filesystem root was allowed: %q", got)
		}
	}
	previous := allowedHosts
	allowedHosts = buildAllowedHosts("127.0.0.1", nil)
	t.Cleanup(func() { allowedHosts = previous })
	hostname, err := os.Hostname()
	if err == nil && !strings.Contains(hostname, ".") && !hostAllowed(hostname+".local") {
		t.Fatalf("hostname.local was rejected")
	}
}

func mustDiscover() []string {
	urls, _ := discoverLANURLs("8080")
	return urls
}

func TestZipRoundTripPreservesUnicodeName(t *testing.T) {
	dir := t.TempDir()
	restoreRoot(t, dir)
	name := "یادداشت.txt"
	if err := os.WriteFile(filepath.Join(dir, name), []byte("سلام"), 0o644); err != nil {
		t.Fatal(err)
	}
	entries, _, err := collectZipEntries([]string{name}, nil)
	if err != nil {
		t.Fatal(err)
	}
	recorder := httptest.NewRecorder()
	if _, err := streamStoredZip(recorder, entries, nil); err != nil {
		t.Fatal(err)
	}
	reader, err := zip.NewReader(bytes.NewReader(recorder.Body.Bytes()), int64(recorder.Body.Len()))
	if err != nil || len(reader.File) != 1 || reader.File[0].Name != name {
		t.Fatalf("zip names err=%v files=%v", err, reader)
	}
	file, err := reader.File[0].Open()
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	body, _ := io.ReadAll(file)
	if string(body) != "سلام" {
		t.Fatalf("zip body=%q", body)
	}
}
