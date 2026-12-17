package igapi

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	// defaultGitHubAPIBase is the base URL for the GitHub REST API.
	defaultGitHubAPIBase = "https://api.github.com"

	// ghPagesBranch is the branch GitHub Pages serves, and ghPagesImageDir
	// the directory on it where images are hosted.
	ghPagesBranch   = "gh-pages"
	ghPagesImageDir = "ig-images"

	// conflictAttempts is how often one write to gh-pages is tried before a
	// conflict is given up on, and conflictBackoff the pause after the first
	// conflict; it doubles after each further one (0.5s, 1s, 2s, 4s).
	conflictAttempts = 5
	conflictBackoff  = 500 * time.Millisecond
)

// errConflict marks a commit gh-pages could not be moved to: the branch moved
// between reading its head and updating it, because another writer — another
// channel's bot, or the site deploy — committed in between.
var errConflict = errors.New("conflict")

// ImageHoster uploads and cleans up images on GitHub Pages for Instagram to fetch.
type ImageHoster struct {
	repoOwner   string
	repoName    string
	githubToken string
	httpClient  *http.Client
	apiBase     string              // overridable for testing
	baseURL     string              // see SetBaseURL; empty means the github.io address
	sleep       func(time.Duration) // overridable for testing
}

// ParseRepo splits an "owner/name" repository reference, the shape GitHub uses
// everywhere including GITHUB_REPOSITORY. Configuration carries the repo as one
// value so it can be passed through from ${{ github.repository }} unmodified;
// this is where it becomes the two fields the API needs.
func ParseRepo(repo string) (owner, name string, err error) {
	owner, name, found := strings.Cut(repo, "/")
	if !found || owner == "" || name == "" || strings.Contains(name, "/") {
		return "", "", fmt.Errorf("malformed repository %q: want \"owner/name\"", repo)
	}
	return owner, name, nil
}

// NewImageHoster creates a new GitHub Pages image hoster.
func NewImageHoster(repoOwner, repoName, githubToken string) *ImageHoster {
	return &ImageHoster{
		repoOwner:   repoOwner,
		repoName:    repoName,
		githubToken: githubToken,
		httpClient:  &http.Client{Timeout: 30 * time.Second},
		apiBase:     defaultGitHubAPIBase,
		sleep:       time.Sleep,
	}
}

// SetAPIBase overrides the GitHub API base URL (for testing).
func (h *ImageHoster) SetAPIBase(base string) {
	h.apiBase = base
}

// SetBaseURL sets the address the gh-pages branch is served at, for a Pages
// site with a custom domain: "https://parlinfo.ch". Without it the URLs handed
// to Instagram are on github.io, which GitHub answers with a redirect once a
// custom domain is set, and whether Instagram follows a redirect when it
// fetches an image is not something to depend on.
//
// It has to be an absolute https URL without query or fragment; Instagram
// fetches nothing else, and a typo here would otherwise only show up as a
// failed post.
func (h *ImageHoster) SetBaseURL(base string) error {
	u, err := url.Parse(base)
	if err != nil {
		return fmt.Errorf("malformed base URL %q: %w", base, err)
	}
	// ContainsAny rather than the parsed fields: a bare "?" or "#" parses to
	// an empty query or fragment, and the image path would end up inside it.
	if u.Scheme != "https" || u.Host == "" || strings.ContainsAny(base, "?#") {
		return fmt.Errorf("malformed base URL %q: want \"https://host\" with an optional path", base)
	}
	h.baseURL = strings.TrimRight(base, "/")
	return nil
}

// PagesBaseURL returns the address the gh-pages branch is served at, without
// a trailing slash: the one given to SetBaseURL, else the repository's
// github.io address. GitHub Pages domains are always lowercase.
func (h *ImageHoster) PagesBaseURL() string {
	if h.baseURL != "" {
		return h.baseURL
	}
	return fmt.Sprintf("https://%s.github.io/%s", strings.ToLower(h.repoOwner), h.repoName)
}

// UploadImages commits JPEG images to the gh-pages branch and returns their public URLs.
// All of them go up in one commit, under the ig-images/ directory, so a post
// either has every image hosted or none: a lost race leaves nothing behind.
// names[i] corresponds to images[i].
func (h *ImageHoster) UploadImages(images [][]byte, names []string) ([]string, error) {
	if len(images) != len(names) {
		return nil, fmt.Errorf("images and names length mismatch: %d vs %d", len(images), len(names))
	}
	if len(images) == 0 {
		return nil, nil
	}

	// Blobs are content-addressed and belong to no branch, so they are made
	// once, outside the retry: only the commit that points at them can lose
	// a race, and redoing that is three small requests.
	entries := make([]treeEntry, len(images))
	urls := make([]string, len(images))
	for i, imgData := range images {
		path := ghPagesImageDir + "/" + names[i]
		sha, err := h.createBlob(imgData)
		if err != nil {
			return nil, fmt.Errorf("uploading %s: %w", names[i], err)
		}
		entries[i] = treeEntry{Path: path, Mode: "100644", Type: "blob", SHA: &sha}
		urls[i] = fmt.Sprintf("%s/%s", h.PagesBaseURL(), path)
	}

	message := fmt.Sprintf("upload %s for Instagram carousel", strings.Join(names, ", "))
	if err := h.commitTree(entries, message); err != nil {
		return nil, fmt.Errorf("uploading %s: %w", strings.Join(names, ", "), err)
	}
	return urls, nil
}

// CleanupImages removes previously uploaded images from the gh-pages branch,
// all in one commit.
func (h *ImageHoster) CleanupImages(names []string) error {
	if len(names) == 0 {
		return nil
	}
	// A tree entry with a null SHA removes that path from the base tree.
	entries := make([]treeEntry, len(names))
	for i, name := range names {
		entries[i] = treeEntry{Path: ghPagesImageDir + "/" + name, Mode: "100644", Type: "blob"}
	}
	message := fmt.Sprintf("cleanup %s after Instagram publish", strings.Join(names, ", "))
	if err := h.commitTree(entries, message); err != nil {
		return fmt.Errorf("deleting %s: %w", strings.Join(names, ", "), err)
	}
	return nil
}

// retryOnConflict runs one write to gh-pages, again after a pause for as long
// as it reports errConflict. Every channel's bot commits to that one branch and
// they run side by side, so a conflict is expected now and then; without the
// retry it would fail the post, or leave an image behind after cleanup.
func (h *ImageHoster) retryOnConflict(write func() error) error {
	backoff := conflictBackoff
	var err error
	for attempt := 1; attempt <= conflictAttempts; attempt++ {
		if err = write(); !errors.Is(err, errConflict) {
			return err
		}
		if attempt < conflictAttempts {
			log.Printf("⚠️  gh-pages conflict (attempt %d of %d), retrying in %v", attempt, conflictAttempts, backoff)
			h.sleep(backoff)
			backoff *= 2
		}
	}
	return fmt.Errorf("still conflicting after %d attempts: %w", conflictAttempts, err)
}

// treeEntry is one path of a tree created with the Git Data API. SHA nil is
// sent as null, which deletes the path from the base tree.
type treeEntry struct {
	Path string  `json:"path"`
	Mode string  `json:"mode"`
	Type string  `json:"type"`
	SHA  *string `json:"sha"`
}

// commitTree applies entries to the tip of gh-pages as one commit, retrying
// when another writer moved the branch first.
func (h *ImageHoster) commitTree(entries []treeEntry, message string) error {
	return h.retryOnConflict(func() error { return h.commitTreeOnce(entries, message) })
}

// commitTreeOnce reads the branch head, builds a commit on it and moves the
// branch to that commit without force. GitHub refuses the move unless it is a
// fast-forward, so a commit another bot or the site deploy made in between is
// never overwritten: the move fails with errConflict and is redone on the new
// head.
func (h *ImageHoster) commitTreeOnce(entries []treeEntry, message string) error {
	var ref struct {
		Object struct {
			SHA string `json:"sha"`
		} `json:"object"`
	}
	if err := h.call(http.MethodGet, "git/ref/heads/"+ghPagesBranch, nil, &ref, http.StatusOK); err != nil {
		return fmt.Errorf("reading %s head: %w", ghPagesBranch, err)
	}
	head := ref.Object.SHA

	var commit struct {
		Tree struct {
			SHA string `json:"sha"`
		} `json:"tree"`
	}
	if err := h.call(http.MethodGet, "git/commits/"+head, nil, &commit, http.StatusOK); err != nil {
		return fmt.Errorf("reading commit %s: %w", head, err)
	}

	var tree struct {
		SHA string `json:"sha"`
	}
	treeReq := map[string]interface{}{"base_tree": commit.Tree.SHA, "tree": entries}
	if err := h.call(http.MethodPost, "git/trees", treeReq, &tree, http.StatusCreated); err != nil {
		return fmt.Errorf("creating tree: %w", err)
	}

	var created struct {
		SHA string `json:"sha"`
	}
	commitReq := map[string]interface{}{"message": message, "tree": tree.SHA, "parents": []string{head}}
	if err := h.call(http.MethodPost, "git/commits", commitReq, &created, http.StatusCreated); err != nil {
		return fmt.Errorf("creating commit: %w", err)
	}

	refReq := map[string]interface{}{"sha": created.SHA, "force": false}
	err := h.call(http.MethodPatch, "git/refs/heads/"+ghPagesBranch, refReq, nil, http.StatusOK)
	if lostRace(err) {
		return fmt.Errorf("moving %s to %s: %w: %w", ghPagesBranch, created.SHA, err, errConflict)
	}
	if err != nil {
		return fmt.Errorf("moving %s to %s: %w", ghPagesBranch, created.SHA, err)
	}
	return nil
}

// lostRace reports whether a ref update was refused because another writer got
// to the branch first.
//
// GitHub answers that with a 422 in one of two wordings: "Update is not a fast
// forward" when the other commit was there before the request, and "Reference
// cannot be updated" when both updates arrive together. The second is not
// documented; on 16 December 2026 it was the answer to four of the bots'
// updates, each while another channel was writing. 409 is accepted too, as the
// Contents API used it. Any other 422 is a request that would be refused again.
func lostRace(err error) bool {
	var apiErr *apiError
	if !errors.As(err, &apiErr) {
		return false
	}
	if apiErr.status == http.StatusConflict {
		return true
	}
	body := strings.ToLower(apiErr.body)
	return apiErr.status == http.StatusUnprocessableEntity &&
		(strings.Contains(body, "fast forward") || strings.Contains(body, "reference cannot be updated"))
}

// createBlob stores content in the repository and returns its SHA.
func (h *ImageHoster) createBlob(content []byte) (string, error) {
	var blob struct {
		SHA string `json:"sha"`
	}
	req := map[string]string{"content": encodeBase64(content), "encoding": "base64"}
	if err := h.call(http.MethodPost, "git/blobs", req, &blob, http.StatusCreated); err != nil {
		return "", fmt.Errorf("creating blob: %w", err)
	}
	return blob.SHA, nil
}

// apiError is a GitHub API answer with an unexpected status.
type apiError struct {
	method, path string
	status       int
	body         string
}

func (e *apiError) Error() string {
	return fmt.Sprintf("%s %s returned status %d: %s", e.method, e.path, e.status, e.body)
}

// call sends one request to /repos/{owner}/{repo}/{path}, with payload as its
// JSON body when not nil, and decodes the answer into out when not nil. Any
// status but want is an *apiError.
func (h *ImageHoster) call(method, path string, payload, out interface{}, want int) error {
	endpoint := fmt.Sprintf("%s/repos/%s/%s/%s", h.apiBase, h.repoOwner, h.repoName, path)

	var body io.Reader
	if payload != nil {
		jsonPayload, err := json.Marshal(payload)
		if err != nil {
			return fmt.Errorf("marshaling payload: %w", err)
		}
		body = bytes.NewReader(jsonPayload)
	}
	req, err := http.NewRequest(method, endpoint, body)
	if err != nil {
		return fmt.Errorf("creating request: %w", err)
	}
	h.setHeaders(req)

	resp, err := h.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("%s %s: %w", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()

	respBody, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != want {
		return &apiError{method: method, path: path, status: resp.StatusCode, body: string(respBody)}
	}
	if out != nil {
		if err := json.Unmarshal(respBody, out); err != nil {
			return fmt.Errorf("parsing %s %s response: %w", method, path, err)
		}
	}
	return nil
}

// setHeaders sets common headers for GitHub API requests.
func (h *ImageHoster) setHeaders(req *http.Request) {
	req.Header.Set("Authorization", "Bearer "+h.githubToken)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
}

// encodeBase64 encodes bytes to base64 string (standard encoding).
func encodeBase64(data []byte) string {
	return base64.StdEncoding.EncodeToString(data)
}
