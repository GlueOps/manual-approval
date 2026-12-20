package main

import (
	"reflect"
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
	status, _, err := approvalFromComments([]*github.IssueComment{comment("alice"), comment("ALICE")}, approvers, 2, false, nil)
	if err != nil || status != approvalStatusPending {
		t.Fatalf("got %s, error %v; want Pending", status, err)
	}
}
