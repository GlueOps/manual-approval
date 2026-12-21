# Changelog

## [2.2.0](https://github.com/GlueOps/manual-approval/compare/v2.1.2...v2.2.0) (2026-12-21)


### Features

* **deps:** update actions/create-github-app-token action to v3.4.0 ([#100](https://github.com/GlueOps/manual-approval/issues/100)) ([f044fca](https://github.com/GlueOps/manual-approval/commit/f044fcabd7005588e0276f530564ba0cdfde4ff6))
* **deps:** update actions/setup-go action to v7 ([#33](https://github.com/GlueOps/manual-approval/issues/33)) ([d6a6480](https://github.com/GlueOps/manual-approval/commit/d6a648097e86cc0b3fe92aa48007aa0646274163))
* **deps:** update ossf/scorecard-action action to v2.6.0 ([#28](https://github.com/GlueOps/manual-approval/issues/28)) ([2ee5a25](https://github.com/GlueOps/manual-approval/commit/2ee5a2597c0bd181747fa2b376d2987fc5afd569))


### Dependencies

* update actions/checkout action to v7.0.1 ([#9](https://github.com/GlueOps/manual-approval/issues/9)) ([2e62d81](https://github.com/GlueOps/manual-approval/commit/2e62d81332aa62926b9b46673976a9b158d5ffeb))
* update actions/dependency-review-action action to v5.0.1 ([#10](https://github.com/GlueOps/manual-approval/issues/10)) ([7272e56](https://github.com/GlueOps/manual-approval/commit/7272e561cfdacccb51af3c36a27eccc430e929ef))
* update actions/upload-artifact action to v7.0.2 ([#11](https://github.com/GlueOps/manual-approval/issues/11)) ([afcf30c](https://github.com/GlueOps/manual-approval/commit/afcf30c25d414094b277ffbda0761d8ff09e58b5))
* update github/codeql-action action to v4.39.4 ([c6e3d79](https://github.com/GlueOps/manual-approval/commit/c6e3d79eeb62439a9b9048f8058b8bbeae74dd3c))

## [2.1.2](https://github.com/GlueOps/manual-approval/compare/v2.1.1...v2.1.2) (2026-12-21)


### Bug Fixes

* reject approvers that are both a team and a user ([#165](https://github.com/GlueOps/manual-approval/issues/165)) ([84e60ed](https://github.com/GlueOps/manual-approval/commit/84e60ede229f32926b62c4ae2845cb7a1a6c13e6))

## [2.1.1](https://github.com/GlueOps/manual-approval/compare/v2.1.0...v2.1.1) (2026-12-21)


### Bug Fixes

* assign only approvers GitHub can assign, so bot approvers and team members without access no longer fail issue creation ([73cf26d](https://github.com/GlueOps/manual-approval/commit/73cf26df2f3c2513012126a8c8ef09dd139e1198))
* split long issue bodies within GitHub's comment limit and skip blank bodies ([73cf26d](https://github.com/GlueOps/manual-approval/commit/73cf26df2f3c2513012126a8c8ef09dd139e1198))


### Tests

* cover approve and deny runs, bot approvers, the body file, rate limits and assignee pagination ([73cf26d](https://github.com/GlueOps/manual-approval/commit/73cf26df2f3c2513012126a8c8ef09dd139e1198))

## [2.1.0](https://github.com/GlueOps/manual-approval/compare/v2.0.1...v2.1.0) (2026-12-21)


### Features

* publish a prebuilt image for each release ([#143](https://github.com/GlueOps/manual-approval/issues/143)) ([96ea5ff](https://github.com/GlueOps/manual-approval/commit/96ea5ff238c9ea4cd9a968c6977c656503d28910))

## [2.0.1](https://github.com/GlueOps/manual-approval/compare/v2.0.0...v2.0.1) (2026-12-20)


### Miscellaneous Chores

* stop forcing the release version now that v2.0.0 is out ([#133](https://github.com/GlueOps/manual-approval/issues/133)) ([b11e57e](https://github.com/GlueOps/manual-approval/commit/b11e57ec5ebdc8036b9a63ca878ca0881b3515d7))

## [2.0.0](https://github.com/GlueOps/manual-approval/compare/v1.13.1...v2.0.0) (2026-12-20)


### ⚠ BREAKING CHANGES

* An approvers entry that isn't a team the token can read must be a user who can be assigned issues in the repository the issue is opened in, or the action fails before opening the issue. A team entry used with a token that lacks organization Members: read used to be treated as a username that anyone owning that login could approve as; it is now an error. Give team gates a token with Members: read.
* timeout-minutes under with: now times out the approval: after that many minutes without a decision the action closes the issue and fails with approval-status=timed-out. Upstream ignored this input, so a workflow that still sets it will now stop waiting at that value; remove it to keep waiting with no limit. Values that aren't a whole number from 1 to 50400 fail before the issue is opened.
* The action fails before opening the issue when an approver isn't a GitHub username, app bot or team slug (for example "@alice" or "org/team"), when the approvers list has no names, when no approvers remain after initiator exclusion, or when minimum-approvals is negative. These configurations used to wait forever.
* additional-approved-words and additional-denied-words are matched as literal text, not regular expressions. Empty entries are ignored (a trailing comma used to let a bare "." approve). The action fails before opening the issue if a word is only punctuation, contains a line break, or is both an approve and a deny word, built-in words included.
* API failures during the wait now report approval-status=error and always fail the step, even with fail-on-denial: false. A cancelled run reports approval-status=cancelled. If you branch on approval-status == 'denied', check == 'approved' instead.

### Features

* add approved-by output and log who decided ([#106](https://github.com/GlueOps/manual-approval/issues/106)) ([1057bac](https://github.com/GlueOps/manual-approval/commit/1057bac5fad39ee43ccba4996c279494d9d8e58a))
* add timeout-minutes input ([b526ca9](https://github.com/GlueOps/manual-approval/commit/b526ca9b76887ad68401bbb60d5039a7a54843de))
* reject invalid approvers and minimum-approvals at startup ([b95515f](https://github.com/GlueOps/manual-approval/commit/b95515f332f25de27cf9b5371bee1892a77bd5ba))


### Bug Fixes

* count approvers case-insensitively ([#103](https://github.com/GlueOps/manual-approval/issues/103)) ([1303007](https://github.com/GlueOps/manual-approval/commit/130300744fd65dfb7d3d502f0a8582be29697084))
* match approval words literally and reject blank or conflicting words ([b11e54f](https://github.com/GlueOps/manual-approval/commit/b11e54f1c5ccee156e9f5f04777829d47d7656df))
* reject approvers that aren't a readable team or an assignable user ([ab6edd6](https://github.com/GlueOps/manual-approval/commit/ab6edd62209470e8e2d6d7d2e56e90a46456f82d))
* report API failures as error instead of denied ([811ea7a](https://github.com/GlueOps/manual-approval/commit/811ea7af3455e91722ab480ff66be1b17228e592))


### Documentation

* add a table of how the fork differs from upstream ([#117](https://github.com/GlueOps/manual-approval/issues/117)) ([48d7209](https://github.com/GlueOps/manual-approval/commit/48d72091be89f086e7cb1c53ccbd031249c123c6))
* rewrite the readme for v2 ([#108](https://github.com/GlueOps/manual-approval/issues/108)) ([371f706](https://github.com/GlueOps/manual-approval/commit/371f706fa41153a646e295bc2cc75fd7683427f9))


### Build System

* build the action from source with pinned, vendored dependencies ([#86](https://github.com/GlueOps/manual-approval/issues/86)) ([8790c0a](https://github.com/GlueOps/manual-approval/commit/8790c0a40496b279d8e6d9b8a95404f20eacdfe3))
* **deps:** upgrade to go 1.27 and go-github v93 ([#101](https://github.com/GlueOps/manual-approval/issues/101)) ([7ec59b9](https://github.com/GlueOps/manual-approval/commit/7ec59b9619914859c2df01316b44ee4d5f8c4125))


### Continuous Integration

* add end-to-end timeout and cancel tests ([#110](https://github.com/GlueOps/manual-approval/issues/110)) ([fc78b57](https://github.com/GlueOps/manual-approval/commit/fc78b57e7e5d378595aa05d4a676eca16d1c6984))
* add release-please ([#89](https://github.com/GlueOps/manual-approval/issues/89)) ([0c7cb53](https://github.com/GlueOps/manual-approval/commit/0c7cb53d21719fb4f2734e273ff7117e834ea8d5))
* keep pre-commit hooks pinned by sha and scope workflow tokens ([#124](https://github.com/GlueOps/manual-approval/issues/124)) ([1115eb7](https://github.com/GlueOps/manual-approval/commit/1115eb72f6a7e905ed6e9a46c70a507f6435cdda))
