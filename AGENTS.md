# NanoVercel agent workflow

These rules apply to every agent working in this repository, including delegated
and follow-up agents.

## Branching and review

- Never make changes directly on `main` (or another protected/default branch).
- Before editing, check the current branch and working tree. If the checkout is
  on `main`, create a focused branch first.
- Use a descriptive branch name such as `feat/<short-name>`,
  `fix/<short-name>`, `chore/<short-name>`, or `docs/<short-name>`.
- Keep each branch focused on one cohesive change. Do not mix unrelated cleanup
  into a feature or fix.
- Commit only after verification, using a clear imperative commit message.
- Push the branch and open a pull request into `main`; merge through the pull
  request after required checks pass. Do not force-push or bypass review/checks
  unless the user explicitly authorizes it.
- After merging, return the local checkout to a clean, synchronized `main`.

## Safety and data handling

- Preserve existing user changes. Inspect `git status` and the diff before
  editing, committing, merging, or resolving conflicts.
- Never commit secrets or generated credentials, including `.env` files,
  private keys, access tokens, passwords, or machine-specific state. Update
  `.env.example` when configuration documentation is needed.
- Do not run destructive commands such as broad recursive deletion, hard reset,
  or forced checkout unless the exact target and user authorization are clear.
- Treat deployment, production, database, and cloud changes as high impact:
  explain the scope, verify the target, and use the least-privileged operation.

## Implementation quality

- Read relevant project instructions and existing code before changing behavior.
- Prefer the smallest maintainable change that satisfies the request.
- Keep authorization and tenant/owner boundaries enforced on the server; never
  rely only on UI filtering for access control.
- Add or update focused tests for behavior changes, especially security,
  deployment, backup, and data-isolation logic.
- Run the narrowest relevant checks, then the project-level checks when practical
  (backend tests, frontend build/tests, lint, and formatting as applicable).
- Review `git diff --check`, the final diff, and `git status` before handoff.

## Communication and handoff

- State the branch, commit, tests, and any remaining risks in the final handoff.
- If blocked by permissions, missing credentials, failing checks, or an unclear
  destructive action, stop and report the blocker instead of silently bypassing
  the rule.
- Do not claim a deployment, merge, test, or external change unless it was
  actually completed and verified.
