package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/go-github/v93/github"
)

// fakeAPI serves issue 1 in owner/repo. list answers comment polls (n starts at 1).
type fakeAPI struct {
	t            *testing.T
	list         func(n int, w http.ResponseWriter, r *http.Request)
	mu           sync.Mutex
	polls        int
	requests     []string
	posted       []string
	failComments int // fail this many comment POSTs first
	hangClose    bool
	issueState   string
}

func (f *fakeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	f.mu.Lock()
	f.requests = append(f.requests, r.Method+" "+r.URL.Path)
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/repos/owner/repo/issues/1/comments":
		f.polls++
		n := f.polls
		f.mu.Unlock()
		f.list(n, w, r)
		return
	case r.Method == http.MethodPost && r.URL.Path == "/repos/owner/repo/issues/1/comments":
		var c github.IssueCommentRequest
		_ = json.NewDecoder(r.Body).Decode(&c)
		f.posted = append(f.posted, c.Body)
		if f.failComments > 0 {
			f.failComments--
			f.mu.Unlock()
			http.Error(w, `{"message":"boom"}`, http.StatusInternalServerError)
			return
		}
		_, _ = fmt.Fprintf(w, `{"id":%d}`, len(f.posted))
	case r.Method == http.MethodPatch && r.URL.Path == "/repos/owner/repo/issues/1":
		f.issueState = "closed"
		if f.hangClose {
			f.mu.Unlock()
			// The server only notices the client hanging up once the body is read.
			_, _ = io.Copy(io.Discard, r.Body)
			<-r.Context().Done()
			return
		}
		_, _ = fmt.Fprint(w, `{}`)
	case r.Method == http.MethodGet && r.URL.Path == "/repos/owner/repo/issues/1":
		// Forgejo-shaped: repository.owner is a string.
		_, _ = fmt.Fprintf(w, `{"number":1,"state":%q,"repository":{"owner":"owner"}}`, f.issueState)
	case r.Method == http.MethodPost && r.URL.Path == "/repos/owner/repo/issues":
		_, _ = fmt.Fprint(w, `{"number":1,"html_url":"https://github.example.com/owner/repo/issues/1"}`)
	case strings.HasPrefix(r.URL.Path, "/orgs/owner/teams/"):
		http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
	default:
		f.t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		http.Error(w, "unexpected", http.StatusNotFound)
	}
	f.mu.Unlock()
}

// state reads the fake's counters under its lock (the race detector can't see
// the HTTP round trip as synchronisation).
func (f *fakeAPI) state() (polls int, posted []string, issueState string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.polls, append([]string(nil), f.posted...), f.issueState
}

// writes returns the non-poll requests in order.
func (f *fakeAPI) writes() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, r := range f.requests {
		if !strings.HasPrefix(r, "GET ") {
			out = append(out, r)
		}
	}
	return out
}

func newFakeEnv(t *testing.T, list func(n int, w http.ResponseWriter, r *http.Request)) (*fakeAPI, *approvalEnvironment) {
	t.Helper()
	f := &fakeAPI{t: t, list: list, issueState: "open"}
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	client, err := github.NewClient(github.WithHTTPClient(server.Client()), github.WithURLs(new(server.URL), nil))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GITHUB_OUTPUT", filepath.Join(t.TempDir(), "output"))
	return f, &approvalEnvironment{
		client: client, targetRepoOwner: "owner", targetRepoName: "repo", approvalIssueNumber: 1,
		issueApprovers: []string{"login1"}, failOnDenial: true,
	}
}

func writeComments(t *testing.T, w http.ResponseWriter, bodies ...string) {
	comments := make([]*github.IssueComment, 0, len(bodies))
	for i, body := range bodies {
		comments = append(comments, &github.IssueComment{ID: new(int64(i + 100)), User: &github.User{Login: new("login1")}, Body: new(body)})
	}
	if err := json.NewEncoder(w).Encode(comments); err != nil {
		t.Error(err)
	}
}

func readOutput(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(os.Getenv("GITHUB_OUTPUT"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func waitCtx(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func TestOutcomeExitCode(t *testing.T) {
	testCases := []struct {
		outcome      outcome
		failOnDenial bool
		want         int
	}{
		{outcomeApproved, true, 0},
		{outcomeApproved, false, 0},
		{outcomeDenied, true, 1},
		{outcomeDenied, false, 0},
		{outcomeCancelled, false, 1},
		{outcomeError, false, 1},
	}
	for _, tc := range testCases {
		if got := tc.outcome.exitCode(tc.failOnDenial); got != tc.want {
			t.Errorf("%s with fail-on-denial=%t: exit %d, want %d", tc.outcome, tc.failOnDenial, got, tc.want)
		}
	}
}

func TestWaitRetriesFailedPolls(t *testing.T) {
	f, apprv := newFakeEnv(t, func(n int, w http.ResponseWriter, r *http.Request) {
		if n < maxFailedPolls {
			http.Error(w, `{"message":"unavailable"}`, http.StatusBadGateway)
			return
		}
		writeComments(t, w, "approved")
	})
	if d := apprv.waitForDecision(waitCtx(t), time.Millisecond); d.outcome != outcomeApproved {
		t.Fatalf("got %s, want approved", d.outcome)
	}
	if polls(f) != maxFailedPolls {
		t.Fatalf("got %d polls, want %d", polls(f), maxFailedPolls)
	}
}

func TestAPIErrorFailsEvenWithoutFailOnDenial(t *testing.T) {
	f, apprv := newFakeEnv(t, func(n int, w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"message":"unavailable"}`, http.StatusInternalServerError)
	})
	apprv.failOnDenial = false
	ctx := waitCtx(t)
	d := apprv.waitForDecision(ctx, time.Millisecond)
	if d.outcome != outcomeError || polls(f) != maxFailedPolls {
		t.Fatalf("got %s after %d polls, want error after %d", d.outcome, polls(f), maxFailedPolls)
	}
	if code := apprv.finish(ctx, d); code != 1 {
		t.Fatalf("got exit %d, want 1", code)
	}
	if out := readOutput(t); !strings.Contains(out, "approval-status=error") {
		t.Fatalf("output %q lacks approval-status=error", out)
	}
	want := []string{"PATCH /repos/owner/repo/issues/1", "POST /repos/owner/repo/issues/1/comments"}
	if got := f.writes(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("got writes %v, want %v (close before comment)", got, want)
	}
	if !strings.Contains(posted(f)[0], "failed with an error") {
		t.Fatalf("closing comment %q doesn't report the error", posted(f)[0])
	}
}

func TestWaitRateLimitIsNotAFailure(t *testing.T) {
	f, apprv := newFakeEnv(t, func(n int, w http.ResponseWriter, r *http.Request) {
		if n <= 2*maxFailedPolls {
			w.Header().Set("X-RateLimit-Limit", "5000")
			w.Header().Set("X-RateLimit-Remaining", "0")
			w.Header().Set("X-RateLimit-Reset", fmt.Sprint(time.Now().Add(-5*time.Second).Unix()))
			http.Error(w, `{"message":"API rate limit exceeded"}`, http.StatusForbidden)
			return
		}
		writeComments(t, w, "approved")
	})
	if d := apprv.waitForDecision(waitCtx(t), time.Millisecond); d.outcome != outcomeApproved {
		t.Fatalf("got %s after %d polls, want approved", d.outcome, polls(f))
	}
}

func TestListCommentsUsesETag(t *testing.T) {
	f, apprv := newFakeEnv(t, func(n int, w http.ResponseWriter, r *http.Request) {
		got := r.Header.Get("If-None-Match")
		switch n {
		case 1:
			w.Header().Set("ETag", `W/"one"`)
			writeComments(t, w)
		case 2:
			if got != `W/"one"` {
				t.Errorf("poll 2 sent If-None-Match %q", got)
			}
			w.WriteHeader(http.StatusNotModified)
		default:
			writeComments(t, w, "approved")
		}
	})
	if d := apprv.waitForDecision(waitCtx(t), time.Millisecond); d.outcome != outcomeApproved || polls(f) != 3 {
		t.Fatalf("got %s after %d polls, want approved after 3", d.outcome, polls(f))
	}
}

func TestListCommentsSkipsETagForFullPage(t *testing.T) {
	_, apprv := newFakeEnv(t, func(n int, w http.ResponseWriter, r *http.Request) {
		if n == 2 && r.Header.Get("If-None-Match") != "" {
			t.Errorf("sent If-None-Match after a full page")
		}
		w.Header().Set("ETag", `W/"full"`)
		writeComments(t, w, make([]string, 100)...)
	})
	ctx := waitCtx(t)
	for range 2 {
		if _, err := apprv.listIssueComments(ctx); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCancelDuringRequestClosesIssue(t *testing.T) {
	started := make(chan struct{})
	f, apprv := newFakeEnv(t, func(n int, w http.ResponseWriter, r *http.Request) {
		close(started)
		<-r.Context().Done()
	})
	ctx, cancel := context.WithCancel(waitCtx(t))
	go func() {
		<-started
		cancel()
	}()
	d := apprv.waitForDecision(ctx, time.Millisecond)
	if d.outcome != outcomeCancelled {
		t.Fatalf("got %s, want cancelled", d.outcome)
	}
	if code := apprv.finish(ctx, d); code != 1 {
		t.Fatalf("got exit %d, want 1", code)
	}
	if got := f.writes(); len(got) != 2 || issueState(f) != "closed" || posted(f)[0] != "Workflow cancelled, closing issue." {
		t.Fatalf("got writes %v, comments %q, state %s", got, posted(f), issueState(f))
	}
}

func TestCleanupIsBoundedAndStillComments(t *testing.T) {
	old := cleanupCallTimeout
	cleanupCallTimeout = 50 * time.Millisecond
	t.Cleanup(func() { cleanupCallTimeout = old })

	f, apprv := newFakeEnv(t, nil)
	f.mu.Lock()
	f.hangClose = true
	f.mu.Unlock()
	start := time.Now()
	if code := apprv.finish(waitCtx(t), decision{outcome: outcomeApproved}); code != 0 {
		t.Fatalf("got exit %d, want 0", code)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("cleanup took %s", elapsed)
	}
	if len(posted(f)) != 1 {
		t.Fatalf("got comments %q, want the approval comment after the hung close", posted(f))
	}
}

func TestFailedClosingCommentStillApproved(t *testing.T) {
	f, apprv := newFakeEnv(t, nil)
	f.mu.Lock()
	f.failComments = 1
	f.mu.Unlock()
	if code := apprv.finish(waitCtx(t), decision{outcome: outcomeApproved}); code != 0 {
		t.Fatalf("got exit %d, want 0", code)
	}
	if out := readOutput(t); !strings.Contains(out, "approval-status=approved") {
		t.Fatalf("output %q lacks approval-status=approved", out)
	}
}

func TestClosedIssueMeansDenial(t *testing.T) {
	f, apprv := newFakeEnv(t, func(n int, w http.ResponseWriter, r *http.Request) {
		writeComments(t, w)
	})
	apprv.closeIssueMeansDenial = true
	f.mu.Lock()
	f.issueState = "closed"
	f.mu.Unlock()
	ctx := waitCtx(t)
	d := apprv.waitForDecision(ctx, time.Millisecond)
	if d.outcome != outcomeDenied || !d.issueClosed || polls(f) != issueStateCheckEvery {
		t.Fatalf("got %+v after %d polls, want closed denial after %d", d, polls(f), issueStateCheckEvery)
	}
	apprv.finish(ctx, d)
	want := []string{"POST /repos/owner/repo/issues/1/comments"}
	if got := f.writes(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("got writes %v, want %v (no second close)", got, want)
	}
	if posted(f)[0] != "Issue was closed without approval. Treating closure as denial and failing workflow." {
		t.Fatalf("got comment %q", posted(f)[0])
	}
}

func TestRunClosesIssueWhenBodyCommentFails(t *testing.T) {
	f := &fakeAPI{t: t, issueState: "open", failComments: 1}
	server := httptest.NewServer(f)
	t.Cleanup(server.Close)
	for k, v := range map[string]string{
		"GITHUB_API_URL":                         server.URL,
		"GITHUB_REPOSITORY":                      "owner/repo",
		"GITHUB_REPOSITORY_OWNER":                "owner",
		"GITHUB_RUN_ID":                          "1",
		"GITHUB_OUTPUT":                          filepath.Join(t.TempDir(), "output"),
		envVarToken:                              "fake-token",
		envVarApprovers:                          "login1",
		envVarIssueBody:                          "extra context",
		envVarExcludeWorkflowInitiatorAsApprover: "false",
		envVarFailOnDenial:                       "false",
	} {
		t.Setenv(k, v)
	}
	setOrUnset(t, "GITHUB_SERVER_URL", "")

	if code := run(waitCtx(t)); code != 1 {
		t.Fatalf("got exit %d, want 1", code)
	}
	want := []string{
		"POST /repos/owner/repo/issues",
		"POST /repos/owner/repo/issues/1/comments",
		"PATCH /repos/owner/repo/issues/1",
		"POST /repos/owner/repo/issues/1/comments",
	}
	if got := f.writes(); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("got writes %v, want %v", got, want)
	}
	if out := readOutput(t); !strings.Contains(out, "approval-status=error") {
		t.Fatalf("output %q lacks approval-status=error", out)
	}
}

func polls(f *fakeAPI) int         { n, _, _ := f.state(); return n }
func posted(f *fakeAPI) []string   { _, p, _ := f.state(); return p }
func issueState(f *fakeAPI) string { _, _, s := f.state(); return s }
