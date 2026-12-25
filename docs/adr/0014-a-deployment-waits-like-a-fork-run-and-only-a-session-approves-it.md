# 14. A deployment waits like a fork Run, and only a session approves it

Status: accepted, 2026-12-25

## Context

An environment can hold a Job until somebody reviews it or a timer runs out. Cloudzilla already has one thing that
waits: a Run from a fork pull request. A Job can also dispatch Runs and call the API with its Workflow token, and a
personal access token stored as a secret is readable by every writer.

## Decision

- **One waiting state.** A held Job is `waiting`, and its Run is `waiting` when nothing else in it is queued or running.
  It is released through the fork Run's path: lock the Run, record the decision, advance. `no_secrets` tells the two
  apart, because a fork Run never reaches an environment.
- **The gate sits between `waiting` and `queued`.** Secrets are read inside the claim, which takes `queued` Jobs only,
  so passing the gate is the only way to an environment's secrets.
- **Rules are read when they are applied**, not when the Run starts. A Job that is already `queued` keeps its pass.
- **Only a signed-in session decides.** There is no API route, and access tokens and the Workflow token are refused.
- **An unknown environment fails the Job.** It is not created on first use.

## Considered options

- **A new `held` status** would have to be taught to every filter, count, badge and commit status that knows `waiting`.
- **An API route with a scope of its own** is what scripts would want. A reviewer's token stored as a secret could then
  approve the Workflow that reads it. It can be added later; taking it back could not.
- **Creating environments from the Workflow file**, as GitHub does, turns a typo into an environment without rules.

## Consequences

Chat bots and scripts can't approve a deployment. Whoever tightens a rule in an emergency also has to cancel the Runs
that are queued. A later feature that holds a Job, such as a custom check, can use the same gate.
