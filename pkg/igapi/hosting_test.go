package igapi

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestParseRepo(t *testing.T) {
	// The valid case is what ${{ github.repository }} and GITHUB_REPOSITORY
	// both hand over verbatim. Every rejected case is something a hand-written
	// .env could hold, and each has to fail loudly: a half-parsed repo would
	// upload images to the wrong place, or to nowhere with a green run.
	owner, name, err := ParseRepo("SiiiTschiii/zuerichratsinfo")
	if err != nil {
		t.Fatalf("ParseRepo() unexpected error: %v", err)
	}
	if owner != "SiiiTschiii" || name != "zuerichratsinfo" {
		t.Errorf("ParseRepo() = %q, %q, want %q, %q", owner, name, "SiiiTschiii", "zuerichratsinfo")
	}

	for _, bad := range []string{"", "zuerichratsinfo", "/zuerichratsinfo", "SiiiTschiii/", "a/b/c", "/"} {
		if _, _, err := ParseRepo(bad); err == nil {
			t.Errorf("ParseRepo(%q) = nil error, want error", bad)
		}
	}
}

func TestImageHoster_PagesBaseURL(t *testing.T) {
	h := NewImageHoster("myorg", "myrepo", "token")
	expected := "https://myorg.github.io/myrepo"
	if got := h.PagesBaseURL(); got != expected {
		t.Errorf("PagesBaseURL() = %q, want %q", got, expected)
	}
}

func TestImageHoster_SetBaseURL(t *testing.T) {
	h := NewImageHoster("myorg", "myrepo", "token")
	if err := h.SetBaseURL("https://parlinfo.ch/"); err != nil {
		t.Fatalf("SetBaseURL() = %v, want nil", err)
	}
	// The trailing slash goes, or every image URL would carry two.
	if got, want := h.PagesBaseURL(), "https://parlinfo.ch"; got != want {
		t.Errorf("PagesBaseURL() = %q, want %q", got, want)
	}

	for _, bad := range []string{"", "parlinfo.ch", "http://parlinfo.ch", "https://", "https://parlinfo.ch?x=1", "https://parlinfo.ch#top", "https://parlinfo.ch?", "https://parlinfo.ch/#", "://"} {
		h := NewImageHoster("myorg", "myrepo", "token")
		if err := h.SetBaseURL(bad); err == nil {
			t.Errorf("SetBaseURL(%q) = nil error, want error", bad)
		}
		if got, want := h.PagesBaseURL(), "https://myorg.github.io/myrepo"; got != want {
			t.Errorf("after rejected SetBaseURL(%q): PagesBaseURL() = %q, want %q", bad, got, want)
		}
	}
}

// fakeGit is an in-memory stand-in for the Git Data API calls the hoster
// makes against gh-pages. Before each of the first `racers` ref updates it
// lets another writer commit first, as another channel's bot would, so the
// update is not a fast-forward and is refused.
type fakeGit struct {
	t       *testing.T
	racers  int
	refusal string // the message a lost race is answered with
	status  int    // when set, the answer to every ref update
	head    int    // commits are named c0, c1, ...; trees t0, t1, ...
	parent  map[string]string
	files   map[string]map[string]string // tree -> path -> blob
	blobs   map[string][]byte
	commits []map[string]interface{} // bodies of POST git/commits
	trees   []map[string]interface{} // bodies of POST git/trees
	patches int
}

func newFakeGit(t *testing.T, racers int) (*fakeGit, *httptest.Server) {
	t.Helper()
	g := &fakeGit{
		t: t, racers: racers, refusal: "Update is not a fast forward",
		parent: map[string]string{},
		files:  map[string]map[string]string{"t0": {"index.html": "site"}},
		blobs:  map[string][]byte{},
	}
	server := httptest.NewServer(http.HandlerFunc(g.serve))
	t.Cleanup(server.Close)
	return g, server
}

func (g *fakeGit) tip() map[string]string { return g.files[fmt.Sprintf("t%d", g.head)] }

func (g *fakeGit) serve(w http.ResponseWriter, r *http.Request) {
	const repo = "/repos/testorg/testrepo/"
	if !strings.HasPrefix(r.URL.Path, repo) {
		g.t.Errorf("request outside the repository: %s %s", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusNotFound)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, repo)
	var body map[string]interface{}
	if r.Method != http.MethodGet {
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			g.t.Errorf("%s %s: body is not JSON: %v", r.Method, path, err)
		}
	}
	switch {
	case r.Method == http.MethodGet && path == "git/ref/heads/gh-pages":
		_, _ = fmt.Fprintf(w, `{"object":{"sha":"c%d"}}`, g.head)
	case r.Method == http.MethodGet && strings.HasPrefix(path, "git/commits/"):
		_, _ = fmt.Fprintf(w, `{"tree":{"sha":"t%s"}}`, strings.TrimPrefix(path, "git/commits/c"))
	case r.Method == http.MethodPost && path == "git/blobs":
		if body["encoding"] != "base64" {
			g.t.Errorf("blob encoding = %v, want base64", body["encoding"])
		}
		data, err := base64.StdEncoding.DecodeString(body["content"].(string))
		if err != nil {
			g.t.Errorf("blob content is not base64: %v", err)
		}
		sha := fmt.Sprintf("b%d", len(g.blobs))
		g.blobs[sha] = data
		w.WriteHeader(http.StatusCreated)
		_, _ = fmt.Fprintf(w, `{"sha":%q}`, sha)
	case r.Method == http.MethodPost && path == "git/trees":
		g.trees = append(g.trees, body)
		base := g.files[body["base_tree"].(string)]
		files := map[string]string{}
		for k, v := range base {
			files[k] = v
		}
		for _, e := range body["tree"].([]interface{}) {
			entry := e.(map[string]interface{})
			p := entry["path"].(string)
			if entry["sha"] == nil {
				if _, ok := files[p]; !ok {
					w.WriteHeader(http.StatusUnprocessableEntity)
					return
				}
				delete(files, p)
			} else {
				files[p] = entry["sha"].(string)
			}
		}
		sha := fmt.Sprintf("tree-%d", len(g.trees))
		g.files[sha] = files
		w.WriteHeader(http.StatusCreated)
		_, _ = fmt.Fprintf(w, `{"sha":%q}`, sha)
	case r.Method == http.MethodPost && path == "git/commits":
		g.commits = append(g.commits, body)
		sha := fmt.Sprintf("new-%d", len(g.commits))
		g.files[sha] = g.files[body["tree"].(string)]
		g.parent[sha] = body["parents"].([]interface{})[0].(string)
		w.WriteHeader(http.StatusCreated)
		_, _ = fmt.Fprintf(w, `{"sha":%q}`, sha)
	case r.Method == http.MethodPatch && path == "git/refs/heads/gh-pages":
		g.patches++
		if body["force"] != false {
			g.t.Errorf("ref update force = %v, want false", body["force"])
		}
		if g.status != 0 {
			w.WriteHeader(g.status)
			_, _ = w.Write([]byte(`{"message":"refused"}`))
			return
		}
		if g.racers > 0 {
			g.racers--
			// Another writer's commit lands first, adding a file of its own
			// that a retry built on a stale tree would drop.
			files := map[string]string{}
			for k, v := range g.tip() {
				files[k] = v
			}
			g.head++
			files[fmt.Sprintf("racer_%d.html", g.head)] = "racer"
			g.files[fmt.Sprintf("t%d", g.head)] = files
		}
		sha := body["sha"].(string)
		if g.parent[sha] != fmt.Sprintf("c%d", g.head) {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = fmt.Fprintf(w, `{"message":%q,"status":"422"}`, g.refusal)
			return
		}
		g.head++
		g.files[fmt.Sprintf("t%d", g.head)] = g.files[sha]
		_, _ = fmt.Fprintf(w, `{"object":{"sha":"c%d"}}`, g.head)
	default:
		g.t.Errorf("unexpected request %s %s", r.Method, path)
		w.WriteHeader(http.StatusNotFound)
	}
}

// testHoster is a hoster against server that records its pauses instead of
// taking them.
func testHoster(server *httptest.Server, pauses *[]time.Duration) *ImageHoster {
	h := NewImageHoster("testorg", "testrepo", "ghp_test")
	h.SetAPIBase(server.URL)
	h.sleep = func(d time.Duration) { *pauses = append(*pauses, d) }
	return h
}

// Every image of a carousel lands on gh-pages in one commit, on top of what
// the branch already holds.
func TestImageHoster_UploadImages(t *testing.T) {
	g, server := newFakeGit(t, 0)
	var pauses []time.Duration
	h := testHoster(server, &pauses)

	images := [][]byte{{0xFF, 0xD8, 0xFF, 0xE0}, {0xFF, 0xD8, 0xFF, 0xE1}}
	urls, err := h.UploadImages(images, []string{"img_0.jpg", "img_1.jpg"})
	if err != nil {
		t.Fatalf("UploadImages: %v", err)
	}

	want := []string{
		"https://testorg.github.io/testrepo/ig-images/img_0.jpg",
		"https://testorg.github.io/testrepo/ig-images/img_1.jpg",
	}
	if strings.Join(urls, " ") != strings.Join(want, " ") {
		t.Errorf("urls = %v, want %v", urls, want)
	}
	if len(g.commits) != 1 || g.patches != 1 {
		t.Errorf("made %d commits and %d ref updates, want 1 of each", len(g.commits), g.patches)
	}
	files := g.tip()
	if files["index.html"] != "site" {
		t.Errorf("the site's files did not survive the upload: %v", files)
	}
	for i, name := range []string{"ig-images/img_0.jpg", "ig-images/img_1.jpg"} {
		if got := string(g.blobs[files[name]]); got != string(images[i]) {
			t.Errorf("%s holds %q, want %q", name, got, images[i])
		}
	}
	if len(pauses) != 0 {
		t.Errorf("paused %v without a conflict", pauses)
	}
}

// The URLs handed to Instagram are on the custom domain, while the commit
// still goes to the repository through the API.
func TestImageHoster_UploadImages_CustomBaseURL(t *testing.T) {
	g, server := newFakeGit(t, 0)
	var pauses []time.Duration
	h := testHoster(server, &pauses)
	if err := h.SetBaseURL("https://parlinfo.ch"); err != nil {
		t.Fatal(err)
	}

	urls, err := h.UploadImages([][]byte{[]byte("x")}, []string{"img_0.jpg"})
	if err != nil {
		t.Fatalf("UploadImages() = %v", err)
	}
	if want := "https://parlinfo.ch/ig-images/img_0.jpg"; len(urls) != 1 || urls[0] != want {
		t.Errorf("urls = %v, want [%s]", urls, want)
	}
	if _, ok := g.tip()["ig-images/img_0.jpg"]; !ok {
		t.Errorf("image not committed: %v", g.tip())
	}
}

func TestImageHoster_UploadImages_MismatchedLengths(t *testing.T) {
	h := NewImageHoster("org", "repo", "token")
	_, err := h.UploadImages([][]byte{{1}}, []string{"a.jpg", "b.jpg"})
	if err == nil {
		t.Fatal("expected error for mismatched lengths")
	}
}

// Cleanup removes a post's images in one commit and leaves the rest.
func TestImageHoster_CleanupImages(t *testing.T) {
	g, server := newFakeGit(t, 0)
	var pauses []time.Duration
	h := testHoster(server, &pauses)
	if _, err := h.UploadImages([][]byte{{1}, {2}, {3}}, []string{"a_0.jpg", "a_1.jpg", "other.jpg"}); err != nil {
		t.Fatal(err)
	}

	if err := h.CleanupImages([]string{"a_0.jpg", "a_1.jpg"}); err != nil {
		t.Fatalf("CleanupImages: %v", err)
	}
	files := g.tip()
	if _, ok := files["ig-images/a_0.jpg"]; ok {
		t.Errorf("a_0.jpg still hosted: %v", files)
	}
	if _, ok := files["ig-images/a_1.jpg"]; ok {
		t.Errorf("a_1.jpg still hosted: %v", files)
	}
	if _, ok := files["ig-images/other.jpg"]; !ok || files["index.html"] != "site" {
		t.Errorf("cleanup removed more than its images: %v", files)
	}
	if len(g.commits) != 2 {
		t.Errorf("made %d commits, want 2 (upload, cleanup)", len(g.commits))
	}
}

func TestImageHoster_UploadImages_APIError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"message":"forbidden"}`))
	}))
	defer server.Close()

	h := NewImageHoster("org", "repo", "bad_token")
	h.SetAPIBase(server.URL)

	_, err := h.UploadImages([][]byte{{1}}, []string{"img.jpg"})
	if err == nil {
		t.Fatal("expected error for 403 response")
	}
	if !strings.Contains(err.Error(), "forbidden") {
		t.Errorf("error should mention 'forbidden': %v", err)
	}
}

func TestImageHoster_SetHeaders(t *testing.T) {
	var capturedHeaders http.Header

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedHeaders = r.Header
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	h := NewImageHoster("org", "repo", "ghp_mytoken")
	h.SetAPIBase(server.URL)

	_, _ = h.createBlob([]byte{1})

	if got := capturedHeaders.Get("Authorization"); got != "Bearer ghp_mytoken" {
		t.Errorf("Authorization = %q, want %q", got, "Bearer ghp_mytoken")
	}
	if got := capturedHeaders.Get("X-GitHub-Api-Version"); got != "2022-11-28" {
		t.Errorf("X-GitHub-Api-Version = %q, want %q", got, "2022-11-28")
	}
}

// assertRacersKept checks that the files the given racing commits added are
// still on gh-pages, along with the site: a retry has to build on the tree of
// the head it re-read, not on the one it read first.
func assertRacersKept(t *testing.T, g *fakeGit, racers ...int) {
	t.Helper()
	files := g.tip()
	for _, n := range racers {
		if name := fmt.Sprintf("racer_%d.html", n); files[name] != "racer" {
			t.Errorf("%s, committed by another writer, was lost: %v", name, files)
		}
	}
	if files["index.html"] != "site" {
		t.Errorf("the site's files were lost: %v", files)
	}
}

// Every channel's bot commits to gh-pages side by side, so a commit can lose
// the race for the branch head. It is rebuilt on the new head — keeping the
// other writer's commit — rather than failing the post, and the images are
// not sent again.
func TestImageHoster_UploadRetriesConflict(t *testing.T) {
	g, server := newFakeGit(t, 2)
	var pauses []time.Duration
	h := testHoster(server, &pauses)

	if _, err := h.UploadImages([][]byte{{0xFF, 0xD8}, {0xFF, 0xD9}}, []string{"img_0.jpg", "img_1.jpg"}); err != nil {
		t.Fatalf("UploadImages: %v", err)
	}
	if len(g.blobs) != 2 {
		t.Errorf("created %d blobs, want 2: a retry must not upload the images again", len(g.blobs))
	}
	if g.patches != 3 {
		t.Errorf("made %d ref updates, want 3", g.patches)
	}
	// Each attempt builds on the head it read: c0, then c1 and c2 after the
	// two other writers.
	for i, want := range []string{"c0", "c1", "c2"} {
		if got := g.commits[i]["parents"].([]interface{})[0]; got != want {
			t.Errorf("attempt %d built on %v, want %s", i+1, got, want)
		}
	}
	if g.head != 3 {
		t.Errorf("head = c%d, want c3 (two racers, then this upload)", g.head)
	}
	assertRacersKept(t, g, 1, 2)
	if len(pauses) != 2 || pauses[0] != conflictBackoff || pauses[1] != 2*conflictBackoff {
		t.Errorf("pauses = %v, want [%v %v]", pauses, conflictBackoff, 2*conflictBackoff)
	}
}

// GitHub words a lost race differently when both updates arrive together. The
// body is the one that failed three posts on 16 December 2026.
func TestImageHoster_UploadRetriesReferenceCannotBeUpdated(t *testing.T) {
	g, server := newFakeGit(t, 1)
	g.refusal = "Reference cannot be updated"
	var pauses []time.Duration
	h := testHoster(server, &pauses)

	if _, err := h.UploadImages([][]byte{{0xFF, 0xD8}}, []string{"img_0.jpg"}); err != nil {
		t.Fatalf("UploadImages: %v", err)
	}
	if _, ok := g.tip()["ig-images/img_0.jpg"]; !ok || g.patches != 2 {
		t.Errorf("after %d ref updates gh-pages holds %v, want the image after 2", g.patches, g.tip())
	}
	assertRacersKept(t, g, 1)
}

func TestImageHoster_CleanupRetriesConflict(t *testing.T) {
	g, server := newFakeGit(t, 0)
	var pauses []time.Duration
	h := testHoster(server, &pauses)
	if _, err := h.UploadImages([][]byte{{1}}, []string{"img_0.jpg"}); err != nil {
		t.Fatal(err)
	}
	g.racers = 1

	if err := h.CleanupImages([]string{"img_0.jpg"}); err != nil {
		t.Fatalf("CleanupImages: %v", err)
	}
	if _, ok := g.tip()["ig-images/img_0.jpg"]; ok {
		t.Errorf("image still hosted after a retried cleanup")
	}
	assertRacersKept(t, g, 2)
	if len(pauses) != 1 {
		t.Errorf("pauses = %v, want one", pauses)
	}
}

// A branch that never stops moving ends the attempts with an error that still
// names the conflict, without a pause after the last one, and with nothing
// committed: no half-uploaded carousel is left on gh-pages.
func TestImageHoster_UploadGivesUpOnLastingConflict(t *testing.T) {
	g, server := newFakeGit(t, 1000)
	var pauses []time.Duration
	h := testHoster(server, &pauses)

	_, err := h.UploadImages([][]byte{{0xFF, 0xD8}, {0xFF, 0xD9}}, []string{"img_0.jpg", "img_1.jpg"})
	if err == nil {
		t.Fatal("expected an error")
	}
	if !errors.Is(err, errConflict) || !strings.Contains(err.Error(), "fast forward") {
		t.Errorf("error = %v, want one naming the refused fast-forward", err)
	}
	if g.patches != conflictAttempts {
		t.Errorf("made %d ref updates, want %d", g.patches, conflictAttempts)
	}
	if len(pauses) != conflictAttempts-1 {
		t.Errorf("expected %d pauses, got %d", conflictAttempts-1, len(pauses))
	}
	for path := range g.tip() {
		if strings.HasPrefix(path, "ig-images/") {
			t.Errorf("%s is on gh-pages after a failed upload", path)
		}
	}
}

// Only a lost race is worth another attempt: any other refusal of the ref
// update would be refused again.
func TestImageHoster_UploadDoesNotRetryOtherErrors(t *testing.T) {
	for _, status := range []int{http.StatusUnprocessableEntity, http.StatusForbidden} {
		g, server := newFakeGit(t, 0)
		g.status = status
		var pauses []time.Duration
		h := testHoster(server, &pauses)

		_, err := h.UploadImages([][]byte{{0xFF, 0xD8}}, []string{"img_0.jpg"})
		if err == nil || errors.Is(err, errConflict) {
			t.Errorf("status %d: error = %v, want a non-conflict error", status, err)
		}
		if g.patches != 1 || len(pauses) != 0 {
			t.Errorf("status %d: %d ref updates and %d pauses, want 1 and none", status, g.patches, len(pauses))
		}
	}
}

// A 409 on the ref update counts as a lost race too.
func TestImageHoster_UploadRetries409(t *testing.T) {
	g, server := newFakeGit(t, 0)
	g.status = http.StatusConflict
	var pauses []time.Duration
	h := testHoster(server, &pauses)

	if _, err := h.UploadImages([][]byte{{1}}, []string{"img_0.jpg"}); !errors.Is(err, errConflict) {
		t.Errorf("error = %v, want errConflict", err)
	}
	if g.patches != conflictAttempts {
		t.Errorf("made %d ref updates, want %d", g.patches, conflictAttempts)
	}
}
