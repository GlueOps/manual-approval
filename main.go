package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/google/go-github/v93/github"
)

const (
	requestTimeout    = 30 * time.Second
	heartbeatInterval = 5 * time.Minute
	// A poll error ends the wait only after this many failed polls in a row.
	maxFailedPolls = 6
	// With close-issue-means-denial, the issue state is checked on every 11th poll.
	issueStateCheckEvery = 11
)

// After a cancel, the runner sends SIGTERM 7.5s after SIGINT; two calls at this limit fit.
// A variable so tests can shorten it.
var cancelledCallTimeout = 2 * time.Second

// decision is how the wait ended.
type decision struct {
	outcome outcome
	tally   tally
	// issueClosed means someone closed the issue (close-issue-means-denial), so it isn't closed again.
	issueClosed bool
}

// patchIssueState closes or otherwise updates an issue's state without decoding
// the response body into a github.Issue. go-github's Issues.Edit decodes the
// response into github.Issue, which fails against Forgejo because its issue
// response embeds "repository.owner" as a plain string rather than a User object.
func patchIssueState(ctx context.Context, client *github.Client, owner, repo string, number int, state string) error {
	req, err := client.NewRequest(ctx, "PATCH",
		fmt.Sprintf("repos/%s/%s/issues/%d", owner, repo, number),
		&github.UpdateIssueRequest{State: &state},
	)
	if err != nil {
		return err
	}
	_, err = client.Do(req, nil)
	return err
}

const maxApprovalCommentOutputBytes = 64 * 1024

func approvalCommentOutput(body string) string {
	if body == "" {
		return ""
	}
	fmt.Printf("Approving comment: %q\n", body)
	if len(body) > maxApprovalCommentOutputBytes {
		fmt.Printf("Approving comment exceeds %d bytes. Leaving approval-comment output empty.\n", maxApprovalCommentOutputBytes)
		return ""
	}
	return body
}

// waitForDecision polls the issue until an approver decides or ctx is cancelled.
// A failed poll is retried; the wait ends with an error only after maxFailedPolls
// failures in a row. Rate-limit responses wait for the reset and don't count.
func (a *approvalEnvironment) waitForDecision(ctx context.Context, pollingInterval time.Duration) decision {
	failures := 0
	lastHeartbeat := time.Now()
	for polls := 0; ; polls++ {
		d, err := a.poll(ctx, polls)
		if err == nil && d.outcome != "" {
			return d
		}
		if ctx.Err() != nil {
			return decision{outcome: outcomeCancelled}
		}

		wait := pollingInterval
		rateLimited := rateLimitWait(err)
		switch {
		case err == nil:
			failures = 0
		case rateLimited > 0:
			wait = max(rateLimited, pollingInterval)
			fmt.Printf("GitHub API rate limit reached; waiting %s: %v\n", wait.Round(time.Second), err)
		default:
			failures++
			fmt.Printf("Poll failed (%d of %d in a row): %s\n", failures, maxFailedPolls, describeAPIError(err))
			if failures >= maxFailedPolls {
				return decision{outcome: outcomeError}
			}
		}

		if time.Since(lastHeartbeat) >= heartbeatInterval {
			a.heartbeat()
			lastHeartbeat = time.Now()
		}

		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return decision{outcome: outcomeCancelled}
		case <-timer.C:
		}
	}
}

// poll reads the issue once. A zero decision means still pending.
func (a *approvalEnvironment) poll(ctx context.Context, n int) (decision, error) {
	comments, err := a.listIssueComments(ctx)
	if err != nil {
		return decision{}, err
	}

	t, err := approvalFromComments(comments, a.issueApprovers, a.minimumApprovals, a.allowCommentReasons, a.issueBodyCommentIDs)
	if err != nil {
		fmt.Printf("error reading approval from comments: %v\n", err)
		return decision{outcome: outcomeError}, nil
	}
	a.lastTally = t
	switch t.status {
	case approvalStatusApproved:
		return decision{outcome: outcomeApproved, tally: t}, nil
	case approvalStatusDenied:
		return decision{outcome: outcomeDenied, tally: t}, nil
	}

	if a.closeIssueMeansDenial && n%issueStateCheckEvery == issueStateCheckEvery-1 {
		state, err := a.issueState(ctx)
		if err != nil {
			return decision{}, err
		}
		if state == "closed" {
			return decision{outcome: outcomeDenied, issueClosed: true}, nil
		}
	}
	return decision{}, nil
}

func (a *approvalEnvironment) heartbeat() {
	msg := fmt.Sprintf("Still waiting for approval: %d of %d approvals", len(a.lastTally.approvals), a.requiredApprovals())
	if names := a.lastTally.approvers(); len(names) > 0 {
		msg += " (" + strings.Join(names, ", ") + ")"
	}
	msg += ": " + a.approvalIssue.GetHTMLURL()
	if a.lastRate.Limit > 0 {
		msg += fmt.Sprintf(" (API requests left: %d, resets %s)", a.lastRate.Remaining, a.lastRate.Reset.UTC().Format(time.RFC3339))
	}
	fmt.Println(msg)
}

// rateLimitWait returns how long to wait before retrying, or 0 if err isn't a rate limit.
func rateLimitWait(err error) time.Duration {
	if e, ok := errors.AsType[*github.RateLimitError](err); ok {
		return max(time.Until(e.Rate.Reset.Time)+time.Second, time.Nanosecond)
	}
	if e, ok := errors.AsType[*github.AbuseRateLimitError](err); ok {
		if e.GetRetryAfter() > 0 {
			return e.GetRetryAfter()
		}
		// GitHub asks for at least a minute when it gives no Retry-After.
		return time.Minute
	}
	return 0
}

func describeAPIError(err error) string {
	msg := err.Error()
	if e, ok := errors.AsType[*github.ErrorResponse](err); ok && e.Response != nil {
		if id := e.Response.Header.Get("X-GitHub-Request-Id"); id != "" {
			msg += " (request id " + id + ")"
		}
		if e.Response.StatusCode == http.StatusUnauthorized {
			msg += "; the token is expired or revoked"
		}
	}
	return msg
}

func (a *approvalEnvironment) closingComment(d decision) string {
	switch d.outcome {
	case outcomeApproved:
		return fmt.Sprintf("The required number of approvals (%d) has been met; continuing workflow and closing this issue.", a.requiredApprovals())
	case outcomeDenied:
		action := "and failing"
		if !a.failOnDenial {
			action = "but continuing"
		}
		if d.issueClosed {
			return fmt.Sprintf("Issue was closed without approval. Treating closure as denial %s workflow.", action)
		}
		return fmt.Sprintf("Request denied. Closing issue %s workflow.", action)
	case outcomeCancelled:
		return "Workflow cancelled, closing issue."
	default:
		return "The approval check failed with an error. Closing issue and failing workflow; see the workflow run log for details."
	}
}

// logDecision records who decided, for the audit trail in the run log.
// Times are GitHub's.
func logDecision(d decision) {
	describe := func(c *github.IssueComment) string {
		s := fmt.Sprintf("at %s (%s)", c.GetCreatedAt().UTC().Format(time.RFC3339), c.GetHTMLURL())
		if c.UpdatedAt != nil && c.GetUpdatedAt().After(c.GetCreatedAt().Time) {
			s += ", edited " + c.GetUpdatedAt().UTC().Format(time.RFC3339)
		}
		return s
	}
	switch d.outcome {
	case outcomeApproved:
		for i, a := range d.tally.approvals {
			fmt.Printf("Approval %d of %d: %s %s\n", i+1, len(d.tally.approvals), a.approver, describe(a.comment))
		}
	case outcomeDenied:
		if c := d.tally.denial; c != nil {
			fmt.Printf("Denied by %s %s\n", c.User.GetLogin(), describe(c))
		}
	}
}

// finish writes the outputs, closes the issue and returns the exit code.
func (a *approvalEnvironment) finish(ctx context.Context, d decision) int {
	logDecision(d)
	approvingComment, approvedBy := "", ""
	if d.outcome == outcomeApproved && len(d.tally.approvals) > 0 {
		approvingComment = d.tally.approvals[len(d.tally.approvals)-1].comment.GetBody()
		approvedBy = strings.Join(d.tally.approvers(), ",")
	}
	outputs := map[string]string{
		"approval-status":  string(d.outcome),
		"approval-comment": approvalCommentOutput(approvingComment),
		"approved-by":      approvedBy,
	}
	if _, err := a.SetActionOutputs(outputs); err != nil {
		fmt.Printf("error setting action output: %v\n", err)
		d = decision{outcome: outcomeError, issueClosed: d.issueClosed}
	}
	a.closeIssue(ctx, a.closingComment(d), d.issueClosed)
	fmt.Printf("Approval status: %s\n", d.outcome)
	return d.outcome.exitCode(a.failOnDenial)
}

// closeIssue runs even after a cancel signal, and closes before commenting
// because an open issue can still be approved.
func (a *approvalEnvironment) closeIssue(ctx context.Context, comment string, alreadyClosed bool) {
	base := context.WithValue(context.WithoutCancel(ctx), github.BypassRateLimitCheck, true)
	short := cancelledCallTimeout
	// Each call gets requestTimeout, cut to cancelledCallTimeout once a cancel signal arrives.
	callCtx := func() (context.Context, context.CancelFunc) {
		c, cancel := context.WithTimeout(base, requestTimeout)
		stop := context.AfterFunc(ctx, func() { time.AfterFunc(short, cancel) })
		return c, func() { stop(); cancel() }
	}

	if !alreadyClosed {
		c, cancel := callCtx()
		err := patchIssueState(c, a.client, a.targetRepoOwner, a.targetRepoName, a.approvalIssueNumber, "closed")
		cancel()
		if err != nil {
			fmt.Printf("error closing issue: %s\n", describeAPIError(err))
		}
	}
	fmt.Println(comment)
	c, cancel := callCtx()
	defer cancel()
	if _, _, err := a.client.Issues.CreateComment(c, a.targetRepoOwner, a.targetRepoName, a.approvalIssueNumber, github.IssueCommentRequest{Body: comment}); err != nil {
		fmt.Printf("error commenting on issue: %s\n", describeAPIError(err))
	}
}

// printError prints one GitHub Actions error annotation per line of err.
// Escaping stops an input value from starting its own workflow command.
func printError(err error) {
	escape := strings.NewReplacer("%", "%25", "\r", "%0D")
	for line := range strings.SplitSeq(err.Error(), "\n") {
		fmt.Println("::error::" + escape.Replace(line))
	}
}

func newGithubClient() (*github.Client, error) {
	opts := []github.ClientOptionsFunc{github.WithAuthToken(os.Getenv(envVarToken)), github.WithTimeout(requestTimeout)}
	serverUrl, serverUrlPresent := os.LookupEnv("GITHUB_SERVER_URL")
	apiUrl, apiUrlPresent := os.LookupEnv("GITHUB_API_URL")
	switch {
	case apiUrlPresent:
		// Use GITHUB_API_URL as-is (WithEnterpriseURLs would append /api/v3/, breaking Forgejo's /api/v1/).
		opts = append(opts, github.WithURLs(&apiUrl, nil))
	case serverUrlPresent:
		opts = append(opts, github.WithEnterpriseURLs(serverUrl, serverUrl))
	}
	return github.NewClient(opts...)
}

func validateInput() error {
	missingEnvVars := []string{}
	if os.Getenv(envVarRepoFullName) == "" {
		missingEnvVars = append(missingEnvVars, envVarRepoFullName)
	}

	if os.Getenv(envVarRunID) == "" {
		missingEnvVars = append(missingEnvVars, envVarRunID)
	}

	if os.Getenv(envVarRepoOwner) == "" {
		missingEnvVars = append(missingEnvVars, envVarRepoOwner)
	}

	if os.Getenv(envVarToken) == "" {
		missingEnvVars = append(missingEnvVars, envVarToken)
	}

	if len(missingEnvVars) > 0 {
		return fmt.Errorf("missing env vars: %v", missingEnvVars)
	}
	return nil
}

// inputName turns INPUT_FAIL-ON-DENIAL into fail-on-denial for messages.
func inputName(envVar string) string {
	return strings.ToLower(strings.TrimPrefix(envVar, "INPUT_"))
}

// The parse*Input helpers return def when the input is empty or invalid, and
// add invalid values to errs so every problem is reported together.
func parseBoolInput(envVar string, def bool, errs *[]error) bool {
	raw := strings.TrimSpace(os.Getenv(envVar))
	if raw == "" {
		return def
	}
	v, err := strconv.ParseBool(raw)
	if err != nil {
		*errs = append(*errs, fmt.Errorf("input %s must be true or false, got %q", inputName(envVar), raw))
		return def
	}
	return v
}

func parseIntInput(envVar string, def, minimum int, errs *[]error) int {
	raw := strings.TrimSpace(os.Getenv(envVar))
	if raw == "" {
		return def
	}
	v, err := strconv.Atoi(raw)
	if err != nil || v < minimum {
		*errs = append(*errs, fmt.Errorf("input %s must be a whole number of %d or more, got %q", inputName(envVar), minimum, raw))
		return def
	}
	return v
}

// loadEnvironment parses every input before any issue exists. Format problems
// are all reported together, before any API call.
func loadEnvironment(ctx context.Context) (*approvalEnvironment, time.Duration, error) {
	if err := validateInput(); err != nil {
		return nil, 0, err
	}

	var errs []error
	approved := slices.Concat(approvedWords, readList(envVarAdditionalApprovedWords))
	denied := slices.Concat(deniedWords, readList(envVarAdditionalDeniedWords))
	if err := checkWords(approved, denied); err != nil {
		errs = append(errs, err)
	}
	entries := readList(envVarApprovers)
	errs = append(errs, checkApproverEntries(entries)...)
	minimumApprovals := parseIntInput(envVarMinimumApprovals, 0, 0, &errs)
	excludeInitiator := parseBoolInput(envVarExcludeWorkflowInitiatorAsApprover, false, &errs)
	failOnDenial := parseBoolInput(envVarFailOnDenial, true, &errs)
	closeIssueMeansDenial := parseBoolInput(envVarCloseIssueMeansDenial, false, &errs)
	allowCommentReasons := parseBoolInput(envVarAllowCommentReasons, false, &errs)
	pollingInterval := time.Duration(parseIntInput(envVarPollingIntervalSeconds, int(defaultPollingInterval/time.Second), 1, &errs)) * time.Second
	runID, err := strconv.Atoi(os.Getenv(envVarRunID))
	if err != nil {
		errs = append(errs, fmt.Errorf("error getting runID: %w", err))
	}
	if len(errs) > 0 {
		return nil, 0, errors.Join(errs...)
	}
	approvedWords, deniedWords = approved, denied

	targetRepoName := os.Getenv(envVarTargetRepo)
	targetRepoOwner := os.Getenv(envVarTargetRepoOwner)
	repoFullName := os.Getenv(envVarRepoFullName)
	repoOwner := os.Getenv(envVarRepoOwner)
	if targetRepoName == "" || targetRepoOwner == "" {
		parts := strings.SplitN(repoFullName, "/", 2)
		targetRepoOwner = parts[0]
		targetRepoName = parts[1]
	}

	client, err := newGithubClient()
	if err != nil {
		return nil, 0, fmt.Errorf("error connecting to server: %w", err)
	}

	initiator := os.Getenv(envVarWorkflowInitiator)
	approvers, excluded := retrieveApprovers(ctx, client, repoOwner, entries, initiator, excludeInitiator)
	// Team lookups swallow errors, so after a cancel every entry looks like a username.
	if ctx.Err() != nil {
		return nil, 0, ctx.Err()
	}
	note := ""
	if excluded {
		note = fmt.Sprintf(" after excluding the workflow initiator %s (exclude-workflow-initiator-as-approver)", initiator)
	}
	if len(approvers) == 0 {
		return nil, 0, fmt.Errorf("no approvers left%s; add approvers", note)
	}
	if minimumApprovals > len(approvers) {
		return nil, 0, fmt.Errorf("minimum-approvals is %d but there are only %d approver(s) (%s)%s; lower minimum-approvals or add approvers", minimumApprovals, len(approvers), strings.Join(approvers, ", "), note)
	}

	issueTitle := os.Getenv(envVarIssueTitle)
	issueBody := os.Getenv(envVarIssueBody)
	if path := os.Getenv(envVarIssueBodyFilePath); path != "" {
		fileContents, err := os.ReadFile(path)
		if err != nil {
			return nil, 0, fmt.Errorf("error reading issue body file: %w", err)
		}
		issueBody = string(fileContents)
	}

	issueLabels := readList(envVarIssueLabels)
	fmt.Printf("Parsed %d labels\n", len(issueLabels))

	apprv, err := newApprovalEnvironment(client, repoFullName, repoOwner, runID, approvers, minimumApprovals, issueTitle, issueBody, targetRepoOwner, targetRepoName, failOnDenial, closeIssueMeansDenial, allowCommentReasons, issueLabels)
	if err != nil {
		return nil, 0, fmt.Errorf("error creating approval environment: %w", err)
	}
	return apprv, pollingInterval, nil
}

// run returns the exit code. Once the issue exists, every path ends in finish.
func run(ctx context.Context) int {
	apprv, pollingInterval, err := loadEnvironment(ctx)
	if err != nil {
		printError(err)
		return 1
	}

	if err := apprv.createApprovalIssue(ctx); err != nil {
		fmt.Printf("error creating issue: %s\n", describeAPIError(err))
		if apprv.approvalIssueNumber == 0 {
			return 1
		}
		if ctx.Err() != nil {
			return apprv.finish(ctx, decision{outcome: outcomeCancelled})
		}
		return apprv.finish(ctx, decision{outcome: outcomeError})
	}

	outputs := map[string]string{
		"issue-number": fmt.Sprintf("%d", apprv.approvalIssueNumber),
		"issue-url":    apprv.approvalIssue.GetHTMLURL(),
	}
	if _, err := apprv.SetActionOutputs(outputs); err != nil {
		fmt.Printf("error saving output: %v\n", err)
		return apprv.finish(ctx, decision{outcome: outcomeError})
	}

	return apprv.finish(ctx, apprv.waitForDecision(ctx, pollingInterval))
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx)
	stop()
	os.Exit(code)
}
