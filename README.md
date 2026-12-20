
# Manual Workflow Approval

[![ci](https://github.com/GlueOps/manual-approval/actions/workflows/ci.yaml/badge.svg)](https://github.com/GlueOps/manual-approval/actions/workflows/ci.yaml)

> **Forked from [trstringer/manual-approval](https://github.com/trstringer/manual-approval)** by Thomas Stringer and its contributors, under the MIT license.
> This fork builds the action from source at a pinned commit, so pinning `GlueOps/manual-approval@<commit-sha>` pins every line of code that runs.
> The usage docs below are still upstream's and are being rewritten for v2.

Pause a GitHub Actions workflow and require manual approval from one or more approvers before continuing.

This is a very common feature for a deployment or release pipeline, and while [this functionality is available from GitHub](https://docs.github.com/en/actions/managing-workflow-runs/reviewing-deployments), it requires the use of environments, and if you want to use this for private repositories, then you need GitHub Enterprise. This action provides manual approval without the use of environments and is freely available to use on private repositories.

*Note: This approval duration is subject to the broader 35 day timeout for a workflow, as well as usage costs. So keep that in mind when figuring out how quickly an approver must respond. See [limitations](#limitations) for more information.*

The way this action works is the following:

1. Workflow comes to the `manual-approval` action.
1. `manual-approval` will create an issue in the containing repository and assign it to the `approvers`.
1. If and once all approvers respond with an approved keyword, the workflow will continue.
1. If any of the approvers responds with a denied keyword, then the workflow will exit with a failed status.

* Approval keywords - "approve", "approved", "lgtm", "yes"
* Denied keywords - "deny", "denied", "no"

These are case insensitive with optional punctuation either a period or an exclamation mark.

In all cases, `manual-approval` will close the initial GitHub issue.

🖥️ Supported Runners: Linux runners that can build Docker images (the runner builds this action from its Dockerfile at job setup), on amd64 or arm64.

🚫 Unsupported
- Windows, macOS, and other non-Linux runners.
- ARC runners in Kubernetes mode, which can't build Dockerfile actions.

# v1.9.x → v1.10.0
🚨 Update: Approval Issue Content Handling 🚨  
Starting from v1.10.0, the behaviour for issue contents has changed:
- The issue-body and issue-body-file-path are now added as comments on the issue instead of being set as the issue’s main description/body.
- The issue title is now exactly what is provided as input, instead of being appended to or wrapped in a predefined string.

## Usage

```yaml
steps:
  - uses: trstringer/manual-approval@v1
    with:
      secret: ${{ github.TOKEN }}
      approvers: user1,user2,org-team1
      minimum-approvals: 1
      issue-title: "Deploying v1.3.5 to prod from staging"
      issue-body: "Please approve or deny the deployment of version v1.3.5."
      issue-body-file-path: relative/file_path/wrt/repo/root
      exclude-workflow-initiator-as-approver: false
      fail-on-denial: true
      additional-approved-words: ''
      additional-denied-words: ''
      polling-interval-seconds: 10
      allow-comment-reasons: false
```

* `approvers` is a comma-delimited list of all required approvers. An approver can either be a user or an org team. (*Note: Required approvers must have the ability to be set as approvers in the repository. If you add an approver that doesn't have this permission then you would receive an HTTP/402 Validation Failed error when running this action*)
* `minimum-approvals` is an integer that sets the minimum number of approvals required to progress the workflow. Defaults to ALL approvers (`0` also means all).
* Before opening the issue, the action checks the inputs and fails with every problem it finds: an approver that isn't a username or team slug (for example names separated by spaces or newlines instead of commas), no approvers left after team expansion and initiator exclusion, a `minimum-approvals` below 0 or above the number of unique approvers, or a boolean or number input it can't parse. Empty approver entries, such as a trailing comma, are ignored.
* `issue-title` is a string that will be used as the title of the approval-issue.
* `issue-body` is a string that will be added as comments on the approval-issue.
* `issue-body-file-path` is a string that is the file path, this file's content will be added as comments on the approval-issue. If both issue-body and issue-body-file-path are given, then the file contents are considered for issue comments. 
- `issue-labels` is a comma seperated list of labels in string format, these labels will be used as is in the approval issue (after stripping leading and lagging whitespaces and tabs and new lines).
* `exclude-workflow-initiator-as-approver` is a boolean that indicates if the workflow initiator (determined by the `GITHUB_ACTOR` environment variable) should be filtered from the final list of approvers. This is optional and defaults to `false`. Set this to `true` to prevent users in the `approvers` list from being able to self-approve workflows.
* `fail-on-denial` is a boolean that indicates if the workflow should fail if any approver denies the approval. This is optional and defaults to `true`. Set this to `false` to allow the workflow to continue if any approver denies the approval.
* `additional-approved-words` is a comma separated list of strings to expand the dictionary of words that indicate approval. This is optional and defaults to an empty string.
* `additional-denied-words` is a comma separated list of strings to expand the dictionary of words that indicate denial. This is optional and defaults to an empty string.
* Words are matched literally (not as regular expressions), ignoring case and any trailing `.` or `!` in the comment. Empty entries are ignored. The action fails before opening the issue if a word is only punctuation, contains a line break, or matches both an approve and a deny word (including the built-in ones).
* `polling-interval-seconds` is an integer that sets the number of seconds to wait between polling the GitHub API for approval status. This is optional and defaults to `10` seconds. Increase this value if you want to reduce API calls, or decrease it for faster response times.

* `allow-comment-reasons` allows an approver to put only the approval or denial keyword (with optional punctuation) on the first line and any explanation on later lines. It defaults to `false`, preserving the existing requirement that the whole comment contain only the decision keyword and optional punctuation.

> [!Note]
> 1. If You are using issue-body-file-path then please make sure the file is reachable; for example, if the file is in your repo, then please checkout to your repo in the same job as the approval issue.
> 2. When using issue-body, the content string is passed as an arguent which is limited by github at 10kb. For content >= 10kb, use files for passing the issue body. 

> [!CAUTION]
> When using a file please make sure that the file size remains under 125 KB (a safe limit, to stay under the threshold). If the file size is huge, then the file content will be broken into multiple chunks, each representing an issue comment. With this many API requests the API rate limit is exceeded, and the actions will be temporarily blocked, resulting in an error message like: `403 You have exceeded a secondary rate limit and have been temporarily blocked from content creation. Please retry your request again later.`
>
> 5 MB is a crude estimate, as secondary rate limits apply to a user, so your user (usually the bot using an app token for authentication) will not be able to do anything for some time. Primary limits might still reset quickly, but secondary limits will need some cool-off time.


The file method works unless the file itself is so big that after breaking it into chunks of 65k characters, it exceeds the API limit.

### Outputs

* `approval-status` is how the approval ended: `approved`, `denied`, `timed-out` (no decision before `timeout-minutes`), `cancelled` (the workflow was cancelled) or `error` (the GitHub API failed on 6 polls in a row). `timed-out`, `cancelled` and `error` always fail the step, even with `fail-on-denial: false`, so gate later steps on `== 'approved'`, not `!= 'denied'`.
* `approved-by` is a comma-separated list of the approvers whose approvals counted, in the order they approved; empty unless `approval-status` is `approved`. The run log lists each counted approval (or the denial) with its comment link and GitHub time.
* `approval-comment` is the full comment that met the required number of approvals, including any explanation. The action logs this comment. The output is empty when there is no approval or the comment exceeds 64 KiB (UTF-8). When using the comment in a script, pass it through an environment variable.

### Creating Issues in a different repository

```yaml
steps:
  - uses: trstringer/manual-approval@v1
    with:
      secret: ${{ github.TOKEN }}
      approvers: user1,user2,org-team1
      minimum-approvals: 1
      issue-title: "Deploying v1.3.5 to prod from staging"
      issue-body: "Please approve or deny the deployment of version v1.3.5."
      exclude-workflow-initiator-as-approver: false
      additional-approved-words: ''
      additional-denied-words: ''
      target-repository: repository-name
      target-repository-owner: owner-id
```
- If either of `target-repository` or `target-repository-owner` is missing or is an empty string, then the issue will be created in the same repository where this step is used.

### Using Custom Words

GitHub has a rich library of emojis, and these all work in additional approved words or denied words.  Some values GitHub will store in their text version - i.e. `:shipit:`. Other emojis, GitHub will store in their Unicode emoji form, like ✅.
For a seamless experience, it is recommended that you add the custom words to a GitHub comment, and then copy it back out of the comment into your actions configuration YAML.

## Org team approver

If you want to have `approvers` set to an org team, then you need to take a different approach. The default [GitHub Actions automatic token](https://docs.github.com/en/actions/security-guides/automatic-token-authentication#permissions-for-the-github_token) does not have the necessary permissions to list out team members. If you would like to use this, then you need to generate a token from a GitHub App with the correct set of permissions. Apart from this, the GH app will also need the Issue: Read & Write role.

Create an Organization GitHub App with **read-only access to organization members**. Once the app is created, add a repo secret with the app ID. In the GitHub App settings, generate a private key and add that as a secret in the repo as well. You can get the app token by using the [`actions/create-github-app-token`](https://github.com/actions/create-github-app-token) GitHub Action:

*Note: The GitHub App tokens expire after 1 hour, which implies the duration for the approval cannot exceed 60 minutes, or the job will fail due to bad credentials. See [docs](https://docs.github.com/en/rest/apps/apps#create-an-installation-access-token-for-an-app).*

```yaml
jobs:
  myjob:
    runs-on: ubuntu-latest
    steps:
      - name: Generate token
        id: generate_token
        uses: actions/create-github-app-token@v2
        with:
          app-id: ${{ secrets.APP_ID }}
          private-key: ${{ secrets.APP_PRIVATE_KEY }}
      - name: Wait for approval
        uses: trstringer/manual-approval@v1
        with:
          secret: ${{ steps.generate_token.outputs.token }}
          approvers: myteam
          minimum-approvals: 1
```

## Timeout

Set the `timeout-minutes` input to stop waiting after that many minutes (a whole number from 1 to 50400). Unset means no timeout: the action waits until the job is cancelled or hits its own timeout.

```yaml
steps:
  - uses: GlueOps/manual-approval@<release-commit-sha> # v2.0.0 or later
    with:
      secret: ${{ github.TOKEN }}
      approvers: user1,user2
      timeout-minutes: 60
```

- The deadline starts when the issue is created, and the issue shows when it expires.
- At the deadline the action checks the issue once more, so a decision made just before it still counts. Comments posted or edited after the deadline (by GitHub's clock) don't count.
- With no decision, `approval-status` is `timed-out`, the issue is closed with a comment, and the step fails, whatever `fail-on-denial` says.
- A step or job `timeout-minutes` cancels the job instead, which reports `cancelled`. If you set one, make it a few minutes longer than the input. Jobs default to 360 minutes on every runner type, and GitHub-hosted jobs can't run longer than that.
- Tokens expire: a GitHub App installation token after an hour, `GITHUB_TOKEN` after 24 hours. With a longer wait, polls start failing and the action ends with `error`, not `timed-out`.
- Self-hosted jobs can't run longer than 5 days (7200 minutes), so a larger value only helps if the whole workflow run allows it.

## Permissions

For the action to create a new issue in your project, please ensure that the action has write permissions on issues. You may have to add the following to your workflow:

```yaml
permissions:
  issues: write
```

For more information on permissions, please look at the [GitHub documentation](https://docs.github.com/en/actions/using-jobs/assigning-permissions-to-jobs).

## Limitations

* While the workflow is paused, it will still continue to consume a concurrent job allocation out of the [max concurrent jobs](https://docs.github.com/en/actions/learn-github-actions/usage-limits-billing-and-administration#usage-limits).
* A paused job is still running compute/instance/virtual machine and will continue to incur costs.
* Expirations (also mentioned elsewhere in this document):
  * A job (including a paused job) will be failed [after 6 hours, and a workflow will be failed after 35 days](https://docs.github.com/en/actions/learn-github-actions/usage-limits-billing-and-administration#usage-limits).
  * GitHub App tokens expire after 1 hour, which implies the duration for the approval cannot exceed 60 minutes, or the job will fail due to bad credentials. See [docs](https://docs.github.com/en/rest/apps/apps#create-an-installation-access-token-for-an-app).
* Adding a GH team instead of a user won't circumvent the issue of having a maximum of 10 assignees, GitHub doesn't allow assigning an issue to a team, only to a user.

## Development

See [AGENTS.md](AGENTS.md) for the repo layout, the `make` targets (all run in Docker), and the rules for contributing.
