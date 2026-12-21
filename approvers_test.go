package main

import (
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/google/go-github/v93/github"
)

func TestDeduplicateUsers(t *testing.T) {
	testCases := []struct {
		name     string
		input    []string
		expected []string
	}{
		{
			name:     "with_duplicate_user",
			input:    []string{"first", "second", "first"},
			expected: []string{"first", "second"},
		},
		{
			name:     "differs_only_in_case",
			input:    []string{"alice", "bob", "Alice", "ALICE"},
			expected: []string{"alice", "bob"},
		},
		{
			name:     "without_duplicate_user",
			input:    []string{"first", "second"},
			expected: []string{"first", "second"},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			actual := deduplicateUsers(testCase.input)
			if !reflect.DeepEqual(testCase.expected, actual) {
				t.Fatalf(
					"unequal depulicated: expected %v actual %v",
					testCase.expected,
					actual,
				)
			}
		})
	}
}

// One person listed twice with different case must not meet a minimum of 2.
func TestSameApproverDifferentCaseCountsOnce(t *testing.T) {
	approvers := deduplicateUsers([]string{"alice", "Alice", "bob"})
	comment := func(user string) *github.IssueComment {
		return &github.IssueComment{User: &github.User{Login: new(user)}, Body: new("approved")}
	}
	got, err := approvalFromComments([]*github.IssueComment{comment("alice"), comment("ALICE")}, approvers, 2, false, nil)
	if err != nil || got.status != approvalStatusPending {
		t.Fatalf("got %s, error %v; want Pending", got.status, err)
	}
}

func TestCheckApproverEntries(t *testing.T) {
	testCases := []struct {
		entries  []string
		wantErrs int
	}{
		{[]string{"alice", "org-team", "team.name", "a_b", "my-app[bot]"}, 0},
		{[]string{"alice bob"}, 1},
		{[]string{"alice\nbob", "@carol", "org/team"}, 3},
		{nil, 1},
	}
	for _, tc := range testCases {
		if got := checkApproverEntries(tc.entries); len(got) != tc.wantErrs {
			t.Errorf("%q: got %d errors %v, want %d", tc.entries, len(got), got, tc.wantErrs)
		}
	}
}

func TestRetrieveApproversExcludesInitiatorFromTeams(t *testing.T) {
	f, apprv := newFakeEnv(t, nil)
	f.teams = map[string][]string{"devs": {"Alice", "bob"}}
	got, _, excluded, err := retrieveApprovers(waitCtx(t), apprv.client, "owner", "owner", "repo", []string{"devs", "carol", "alice"}, "alice", true)
	if err != nil || !slices.Equal(got, []string{"bob", "carol"}) || !excluded {
		t.Fatalf("got %v excluded=%t, want [bob carol] excluded=true", got, excluded)
	}
}

func TestLoadEnvironmentReportsAllFormatErrorsBeforeAPICalls(t *testing.T) {
	keepWords(t)
	f := setFakeEnv(t, map[string]string{
		envVarApprovers:              "alice bob",
		envVarMinimumApprovals:       "-1",
		envVarFailOnDenial:           "sometimes",
		envVarPollingIntervalSeconds: "0",
	})
	_, _, err := loadEnvironment(waitCtx(t))
	if err == nil {
		t.Fatal("want an error")
	}
	for _, want := range []string{`approver "alice bob"`, `minimum-approvals must be a whole number of 0 or more, got "-1"`, `fail-on-denial must be true or false`, `polling-interval-seconds must be a whole number of 1 or more`} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q lacks %q", err, want)
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.requests) != 0 {
		t.Fatalf("got requests %v, want none", f.requests)
	}
}

func TestLoadEnvironmentRejectsUnreachableMinimum(t *testing.T) {
	testCases := []struct {
		name    string
		env     map[string]string
		wantErr string
	}{
		{"case duplicate", map[string]string{envVarApprovers: "login1,Login1", envVarMinimumApprovals: "2"}, "minimum-approvals is 2 but there are only 1 approver(s) (login1)"},
		{"initiator excluded", map[string]string{envVarApprovers: "login1", "GITHUB_ACTOR": "LOGIN1", envVarExcludeWorkflowInitiatorAsApprover: "true"}, "no approvers left after excluding the workflow initiator LOGIN1"},
		{"only commas", map[string]string{envVarApprovers: " , ,"}, "input approvers has no names"},
		{"empty", map[string]string{envVarApprovers: ""}, "input approvers has no names"},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			keepWords(t)
			setFakeEnv(t, tc.env)
			_, _, err := loadEnvironment(waitCtx(t))
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("got error %v, want %q", err, tc.wantErr)
			}
		})
	}
}

// Outside action.yaml's default, an unset exclude flag used to be a parse error.
func TestUnsetExcludeInitiatorMeansFalse(t *testing.T) {
	keepWords(t)
	setFakeEnv(t, map[string]string{"GITHUB_ACTOR": "login1"})
	setOrUnset(t, envVarExcludeWorkflowInitiatorAsApprover, "")
	apprv, _, err := loadEnvironment(waitCtx(t))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(apprv.issueApprovers, []string{"login1"}) {
		t.Fatalf("got approvers %v, want the initiator kept", apprv.issueApprovers)
	}
}

func TestLoadEnvironmentAcceptsValidInputs(t *testing.T) {
	keepWords(t)
	setFakeEnv(t, map[string]string{envVarApprovers: " login1 , login2,", envVarMinimumApprovals: " 2 ", envVarFailOnDenial: "true"})
	apprv, interval, err := loadEnvironment(waitCtx(t))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(apprv.issueApprovers, []string{"login1", "login2"}) || apprv.minimumApprovals != 2 || interval != defaultPollingInterval {
		t.Fatalf("got approvers %v, minimum %d, interval %s", apprv.issueApprovers, apprv.minimumApprovals, interval)
	}
}

func TestNonTeamApproverMustBeAssignable(t *testing.T) {
	f, apprv := newFakeEnv(t, nil)
	f.teams = map[string][]string{"devs": {"outsider"}}
	f.assignable = []string{"Alice"}
	got, _, _, err := retrieveApprovers(waitCtx(t), apprv.client, "owner", "owner", "repo", []string{"devs", "alice", "release-team", "my-app[bot]"}, "", false)
	if err == nil || !strings.Contains(err.Error(), `approver "release-team" isn't a team in owner that the token can read, nor a user who can be assigned issues in owner/repo`) {
		t.Fatalf("got error %v, want release-team rejected", err)
	}
	// Team members and bots aren't checked; alice matches Alice.
	if !slices.Equal(got, []string{"outsider", "alice", "my-app[bot]"}) {
		t.Fatalf("got approvers %v", got)
	}
}

func TestAssigneeListFailureFailsClosed(t *testing.T) {
	f, apprv := newFakeEnv(t, nil)
	f.assignableStatus = http.StatusInternalServerError
	if _, _, _, err := retrieveApprovers(waitCtx(t), apprv.client, "owner", "owner", "repo", []string{"alice"}, "", false); err == nil || !strings.Contains(err.Error(), "couldn't list who can be assigned issues in owner/repo") {
		t.Fatalf("got %v, want the list failure", err)
	}
}

func TestRunRejectsUnknownApproverBeforeCreatingIssue(t *testing.T) {
	keepWords(t)
	var f *fakeAPI
	out := captureStdout(t, func() {
		f = runWithFake(t, map[string]string{envVarApprovers: "release-team"}, func(f *fakeAPI) { f.assignable = []string{} })
	})
	if got := f.writes(); len(got) != 0 {
		t.Fatalf("got writes %v, want no issue", got)
	}
	if !strings.Contains(out, `::error::approver "release-team" isn't a team in owner`) {
		t.Fatalf("output lacks the approver error:\n%s", out)
	}
}

// The check uses the repository the issue is opened in, not the workflow's.
func TestAssignableCheckUsesTargetRepo(t *testing.T) {
	f, apprv := newFakeEnv(t, nil)
	f.assignable = []string{}
	if _, _, _, err := retrieveApprovers(waitCtx(t), apprv.client, "owner", "other", "target", []string{"alice"}, "", false); err == nil || !strings.Contains(err.Error(), "other/target") {
		t.Fatalf("got %v, want a check against other/target", err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !slices.Contains(f.requests, "GET /repos/other/target/assignees") {
		t.Fatalf("got requests %v", f.requests)
	}
}

// GitHub rejects the whole issue if one assignee can't be assigned, so only
// approvers who can be are assigned; everyone stays an approver.
func TestAssigneesAreApproversWhoCanBeAssigned(t *testing.T) {
	many := make([]string, 11)
	for i := range many {
		many[i] = fmt.Sprintf("user%d", i)
	}
	testCases := []struct {
		name          string
		entries       []string
		teams         map[string][]string
		assignable    []string
		wantApprovers []string
		wantAssignees []string
		wantLookups   int
	}{
		{"user and bot", []string{"login1", "my-app[bot]"}, nil, nil, []string{"login1", "my-app[bot]"}, []string{"login1"}, 1},
		{"bots only", []string{"my-app[bot]"}, nil, nil, []string{"my-app[bot]"}, nil, 0},
		{"team member without access", []string{"devs"}, map[string][]string{"devs": {"outsider", "bob"}}, nil, []string{"outsider", "bob"}, []string{"bob"}, 1},
		{"user and team share one lookup", []string{"login1", "devs"}, map[string][]string{"devs": {"bob"}}, nil, []string{"login1", "bob"}, []string{"login1", "bob"}, 1},
		{"case differs", []string{"Login1"}, nil, nil, []string{"Login1"}, []string{"Login1"}, 1},
		{"more than GitHub allows", many, nil, many, many, many[:maxAssignees], 1},
	}
	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			f, apprv := newFakeEnv(t, nil)
			f.teams, f.assignable = tc.teams, tc.assignable
			approvers, assignees, _, err := retrieveApprovers(waitCtx(t), apprv.client, "owner", "owner", "repo", tc.entries, "", false)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(approvers, tc.wantApprovers) || !slices.Equal(assignees, tc.wantAssignees) {
				t.Fatalf("got approvers %v assignees %v, want %v and %v", approvers, assignees, tc.wantApprovers, tc.wantAssignees)
			}
			f.mu.Lock()
			defer f.mu.Unlock()
			if got := countPrefix(f.requests, "GET /repos/owner/repo/assignees"); got != tc.wantLookups {
				t.Fatalf("listed assignees %d times, want %d", got, tc.wantLookups)
			}
		})
	}
}

func countPrefix(requests []string, prefix string) int {
	n := 0
	for _, r := range requests {
		if strings.HasPrefix(r, prefix) {
			n++
		}
	}
	return n
}

// Team members are checked against the repository the issue is opened in.
func TestTeamAssigneesUseTargetRepo(t *testing.T) {
	f, apprv := newFakeEnv(t, nil)
	f.teams = map[string][]string{"devs": {"bob"}}
	_, assignees, _, err := retrieveApprovers(waitCtx(t), apprv.client, "owner", "other", "target", []string{"devs"}, "", false)
	if err != nil || !slices.Equal(assignees, []string{"bob"}) {
		t.Fatalf("got assignees %v, error %v", assignees, err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !slices.Equal(f.requests[1:], []string{"GET /users/devs", "GET /repos/other/target/assignees"}) {
		t.Fatalf("got requests %v", f.requests)
	}
}

// Assigning only notifies, so a failed lookup for team members leaves them unassigned.
func TestTeamAssigneeLookupFailureAssignsNobody(t *testing.T) {
	f, apprv := newFakeEnv(t, nil)
	f.teams = map[string][]string{"devs": {"bob"}}
	f.assignableStatus = http.StatusInternalServerError
	approvers, assignees, _, err := retrieveApprovers(waitCtx(t), apprv.client, "owner", "owner", "repo", []string{"devs"}, "", false)
	if err != nil || !slices.Equal(approvers, []string{"bob"}) || assignees != nil {
		t.Fatalf("got approvers %v assignees %v, error %v; want bob approving, nobody assigned", approvers, assignees, err)
	}
}

func TestAssignableListFollowsPages(t *testing.T) {
	f, apprv := newFakeEnv(t, nil)
	f.assignable = make([]string, 150)
	for i := range f.assignable {
		f.assignable[i] = fmt.Sprintf("user%d", i)
	}
	f.assignable[149] = "alice"
	if _, assignees, _, err := retrieveApprovers(waitCtx(t), apprv.client, "owner", "owner", "repo", []string{"alice"}, "", false); err != nil || !slices.Equal(assignees, []string{"alice"}) {
		t.Fatalf("got assignees %v, error %v; want alice from page 2", assignees, err)
	}
}

func TestRetrieveApproversExcludesInitiator(t *testing.T) {
	testCases := []struct {
		entries      []string
		initiator    string
		want         []string
		wantExcluded bool
	}{
		{[]string{"my-app[bot]", "bob"}, "My-App[bot]", []string{"bob"}, true},
		{[]string{"alice", "bob"}, "alice-x", []string{"alice", "bob"}, false},
	}
	for _, tc := range testCases {
		_, apprv := newFakeEnv(t, nil)
		got, _, excluded, err := retrieveApprovers(waitCtx(t), apprv.client, "owner", "owner", "repo", tc.entries, tc.initiator, true)
		if err != nil || !slices.Equal(got, tc.want) || excluded != tc.wantExcluded {
			t.Errorf("initiator %s: got %v excluded=%t, error %v; want %v excluded=%t", tc.initiator, got, excluded, err, tc.want, tc.wantExcluded)
		}
	}
}

// Any org member can create a team, so a team named after a listed user must
// not silently replace that user with its members.
func TestTeamNamedAfterUserIsRejected(t *testing.T) {
	f, apprv := newFakeEnv(t, nil)
	f.teams = map[string][]string{"alice": {"mallory"}}
	f.users = map[string]string{"alice": "User"}
	got, _, _, err := retrieveApprovers(waitCtx(t), apprv.client, "owner", "owner", "repo", []string{"alice", "bob"}, "", false)
	if err == nil || !strings.Contains(err.Error(), `approver "alice" is both a team in owner and a GitHub user`) {
		t.Fatalf("got error %v, want alice rejected as ambiguous", err)
	}
	if slices.Contains(got, "mallory") {
		t.Fatalf("got approvers %v, want mallory not added", got)
	}
}

func TestRunRejectsTeamNamedAfterUserBeforeCreatingIssue(t *testing.T) {
	keepWords(t)
	var f *fakeAPI
	out := captureStdout(t, func() {
		f = runWithFake(t, map[string]string{envVarApprovers: "alice"}, func(f *fakeAPI) {
			f.teams = map[string][]string{"alice": {"mallory"}}
			f.users = map[string]string{"alice": "User"}
		})
	})
	if got := f.writes(); len(got) != 0 {
		t.Fatalf("got writes %v, want no issue", got)
	}
	if !strings.Contains(out, `::error::approver "alice" is both a team in owner and a GitHub user`) {
		t.Fatalf("output lacks the ambiguity error:\n%s", out)
	}
}

// An organization can't comment, so a team slug matching one is still a team.
func TestTeamNamedAfterOrganizationIsATeam(t *testing.T) {
	f, apprv := newFakeEnv(t, nil)
	f.teams = map[string][]string{"platform": {"bob"}}
	f.users = map[string]string{"platform": "Organization"}
	got, _, _, err := retrieveApprovers(waitCtx(t), apprv.client, "owner", "owner", "repo", []string{"platform"}, "", false)
	if err != nil || !slices.Equal(got, []string{"bob"}) {
		t.Fatalf("got approvers %v, error %v; want [bob]", got, err)
	}
}

func TestTeamUserCheckFailureFailsClosed(t *testing.T) {
	f, apprv := newFakeEnv(t, nil)
	f.teams = map[string][]string{"devs": {"bob"}}
	f.usersStatus = http.StatusInternalServerError
	if _, _, _, err := retrieveApprovers(waitCtx(t), apprv.client, "owner", "owner", "repo", []string{"devs"}, "", false); err == nil || !strings.Contains(err.Error(), `couldn't check whether team "devs" in owner is also a GitHub user`) {
		t.Fatalf("got %v, want the user check failure", err)
	}
}

// Only 404 and 403 mean "not a team the token can read"; GITHUB_TOKEN gets
// one of those. Anything else must not fall back to treating it as a username.
func TestTeamLookupStatus(t *testing.T) {
	testCases := []struct {
		status  int
		wantErr string
	}{
		{http.StatusNotFound, ""},
		{http.StatusForbidden, ""},
		{http.StatusInternalServerError, `couldn't look up whether "alice" is a team in owner`},
		{http.StatusUnauthorized, `couldn't look up whether "alice" is a team in owner`},
	}
	for _, tc := range testCases {
		f, apprv := newFakeEnv(t, nil)
		f.teamStatus = tc.status
		got, _, _, err := retrieveApprovers(waitCtx(t), apprv.client, "owner", "owner", "repo", []string{"alice"}, "", false)
		switch {
		case tc.wantErr == "" && (err != nil || !slices.Equal(got, []string{"alice"})):
			t.Errorf("status %d: got %v, error %v; want alice as a user", tc.status, got, err)
		case tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)):
			t.Errorf("status %d: got %v, error %v; want %q", tc.status, got, err, tc.wantErr)
		}
	}
}
