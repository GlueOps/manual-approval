package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"github.com/google/go-github/v93/github"
)

// GitHub usernames, app bots ("name[bot]") and team slugs; periods are allowed
// because team names are converted to slugs below.
var approverEntryPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*(\[bot\])?$`)

// checkApproverEntries rejects entries that can't be a username or team slug,
// such as names separated by spaces or newlines instead of commas.
func checkApproverEntries(entries []string) []error {
	if len(entries) == 0 {
		return []error{fmt.Errorf("input approvers has no names; list usernames or team slugs, separated by commas")}
	}
	var errs []error
	for _, entry := range entries {
		if !approverEntryPattern.MatchString(entry) {
			errs = append(errs, fmt.Errorf("approver %q isn't a GitHub username or team slug; use bare names without @, spaces or org/, separated by commas", entry))
		}
	}
	return errs
}

// GitHub keeps at most 10 assignees on an issue.
const maxAssignees = 10

// retrieveApprovers expands teams and, if asked, drops the workflow initiator.
// An entry that isn't a team the token can read is kept only if that user can
// be assigned issues in the issue's repository: otherwise whoever owns a
// matching login could approve. excluded reports whether the initiator was
// dropped. assignees are the approvers the issue can be assigned to: GitHub
// rejects the whole issue if one assignee can't be assigned.
func retrieveApprovers(ctx context.Context, client *github.Client, org, targetOwner, targetRepo string, entries []string, initiator string, excludeInitiator bool) (approvers, assignees []string, excluded bool, err error) {
	var errs []error
	var assignable map[string]bool
	for _, entry := range entries {
		users, lookupErr := expandGroupFromUser(ctx, client, org, entry)
		if lookupErr != nil {
			return nil, nil, false, fmt.Errorf("couldn't look up whether %q is a team in %s: %s", entry, org, describeAPIError(lookupErr))
		}
		if users != nil {
			if ambiguous := checkNotAlsoUser(ctx, client, org, entry); ambiguous != nil {
				errs = append(errs, ambiguous)
				continue
			}
		}
		if users == nil {
			// App bots skip the check: an App can only comment where it's installed.
			if !strings.HasSuffix(entry, "[bot]") {
				if assignable == nil {
					if assignable, err = listAssignable(ctx, client, targetOwner, targetRepo); err != nil {
						return nil, nil, false, fmt.Errorf("couldn't list who can be assigned issues in %s/%s: %s", targetOwner, targetRepo, describeAPIError(err))
					}
				}
				if !assignable[strings.ToLower(entry)] {
					errs = append(errs, fmt.Errorf("approver %q isn't a team in %s that the token can read, nor a user who can be assigned issues in %s/%s; for a team, give the token organization Members: read", entry, org, targetOwner, targetRepo))
					continue
				}
			}
			users = []string{entry}
		}
		for _, user := range users {
			if excludeInitiator && strings.EqualFold(user, initiator) {
				fmt.Printf("Not adding %s as an approver: they started this workflow\n", user)
				excluded = true
				continue
			}
			approvers = append(approvers, user)
		}
	}
	approvers = deduplicateUsers(approvers)
	if len(errs) > 0 {
		return approvers, nil, excluded, errors.Join(errs...)
	}

	for _, approver := range approvers {
		var reason string
		switch {
		case strings.HasSuffix(approver, "[bot]"):
			reason = "apps can't be assigned issues"
		case len(assignees) == maxAssignees:
			reason = fmt.Sprintf("GitHub allows %d assignees per issue", maxAssignees)
		default:
			// Only team members can reach here unchecked. Assigning only notifies,
			// so a failed lookup leaves them unassigned rather than failing the run.
			if assignable == nil {
				if assignable, err = listAssignable(ctx, client, targetOwner, targetRepo); err != nil {
					fmt.Printf("::warning::Not assigning the approval issue: couldn't list who can be assigned issues in %s/%s: %s\n", targetOwner, targetRepo, describeAPIError(err))
					return approvers, nil, excluded, nil
				}
			}
			if assignable[strings.ToLower(approver)] {
				assignees = append(assignees, approver)
				continue
			}
			reason = fmt.Sprintf("they can't be assigned issues in %s/%s", targetOwner, targetRepo)
		}
		fmt.Printf("Not assigning %s (still an approver): %s\n", approver, reason)
	}
	return approvers, assignees, excluded, nil
}

// listAssignable returns the lowercased logins that can be assigned issues in
// the repository. GitHub and Forgejo both count owners and team access here;
// Forgejo's collaborator check doesn't.
func listAssignable(ctx context.Context, client *github.Client, owner, repo string) (map[string]bool, error) {
	logins := map[string]bool{}
	opts := &github.ListOptions{PerPage: 100}
	for {
		users, resp, err := client.Issues.ListAssignees(ctx, owner, repo, opts)
		if err != nil {
			return nil, err
		}
		for _, u := range users {
			logins[strings.ToLower(u.GetLogin())] = true
		}
		if resp.NextPage == 0 {
			return logins, nil
		}
		opts.Page = resp.NextPage
	}
}

// expandGroupFromUser returns the team's members, or nil if userOrTeam isn't a
// team the token can read. Only 404 and 403 mean that (GITHUB_TOKEN can't read
// teams; Forgejo has no lookup by name). Any other failure is returned: treating
// a team that failed to load as a username would let a same-named user approve.
func expandGroupFromUser(ctx context.Context, client *github.Client, org, userOrTeam string) ([]string, error) {
	fmt.Printf("Attempting to expand user %s/%s as a group (may not succeed)\n", org, userOrTeam)

	// GitHub replaces periods in the team name with hyphens. If a period is
	// passed to the request it would result in a 404. So we need to replace
	// and occurrences with a hyphen.
	formattedUserOrTeam := strings.ReplaceAll(userOrTeam, ".", "-")

	users, _, err := client.Teams.ListTeamMembersBySlug(ctx, org, formattedUserOrTeam, &github.TeamListTeamMembersOptions{})
	if err != nil {
		if isNotFoundOrForbidden(err) {
			fmt.Printf("%v\n", err)
			return nil, nil
		}
		return nil, err
	}

	userNames := make([]string, 0, len(users))
	for _, user := range users {
		userNames = append(userNames, user.GetLogin())
	}
	return userNames, nil
}

// isNotFoundOrForbidden reports a plain 404 or 403. Rate limits also come as
// 403 but are their own error types, so they don't match.
func isNotFoundOrForbidden(err error) bool {
	if _, ok := errors.AsType[*github.RateLimitError](err); ok {
		return false
	}
	if _, ok := errors.AsType[*github.AbuseRateLimitError](err); ok {
		return false
	}
	e, ok := errors.AsType[*github.ErrorResponse](err)
	return ok && e.Response != nil && (e.Response.StatusCode == http.StatusNotFound || e.Response.StatusCode == http.StatusForbidden)
}

// checkNotAlsoUser fails if a team slug is also the login of a GitHub user:
// any org member can create a team, so a team named after a listed user would
// otherwise silently replace that user with the team's members. Organizations
// can't comment, so a slug that matches an organization's login is fine.
func checkNotAlsoUser(ctx context.Context, client *github.Client, org, entry string) error {
	user, resp, err := client.Users.Get(ctx, entry)
	switch {
	case err == nil && user.GetType() == "Organization":
		return nil
	case err == nil:
		return fmt.Errorf("approver %q is both a team in %s and a GitHub user, so it's unclear who may approve; rename the team or list its members instead", entry, org)
	case resp != nil && resp.StatusCode == http.StatusNotFound:
		return nil
	default:
		return fmt.Errorf("couldn't check whether team %q in %s is also a GitHub user: %s", entry, org, describeAPIError(err))
	}
}

// GitHub logins are case-insensitive; keep the first spelling of each.
func deduplicateUsers(users []string) []string {
	seen := make(map[string]bool)
	uniqUsers := []string{}
	for _, user := range users {
		key := strings.ToLower(user)
		if !seen[key] {
			seen[key] = true
			uniqUsers = append(uniqUsers, user)
		}
	}
	return uniqUsers
}
