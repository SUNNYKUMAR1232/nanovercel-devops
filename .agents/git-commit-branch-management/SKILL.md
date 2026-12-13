---
name: git-commit-branch-management
description: Use for safe Git branching, change review, commit creation, upstream reconciliation, and explicitly requested publishing in any repository.
---

# Git Commit and Branch Management

Keep repository history intentional, changes reviewable, and user work safe. Follow the active repository's instructions before applying generic defaults.

## Workflow

1. Inspect repository instructions, current branch, upstream, worktree/staging state, and recent commit conventions before editing or committing.
2. Prefer an isolated task branch over direct work on the default/protected branch. Respect explicit user or repository branch policies; do not merge to a protected branch unless requested.
3. Preserve existing work. Review staged, unstaged, and untracked changes separately. Stage only task-related files; never discard, overwrite, or include unrelated user changes.
4. Before committing, inspect the exact staged diff for scope, generated files, secrets, and accidental configuration changes. Confirm relevant checks have run or clearly report why they have not.
5. Match the repository's commit convention and trailer policy. Use a concise intent-focused subject; add a body when it explains non-obvious motivation. Never impose a fixed format or co-author trailer when the repository/user says otherwise.
6. Never amend, force-push, reset, clean, or rewrite/drop commits unless the user explicitly authorizes that operation. If branches diverge, fetch and explain the consequences; obtain approval before rebase or other history rewriting.
7. Push or publish only when explicitly requested. Never infer deployment, release, or merge approval from permission to commit or push.
8. After commit/push, verify the commit, upstream, worktree, and ahead/behind counts; report what was published and what was not.

## Collaboration and recovery

- Record branch and dirty-worktree constraints in the shared task brief so parallel contributors do not overwrite or omit work.
- Coordinate file ownership and staging across contributors; inspect the final aggregate diff rather than trusting individual summaries.
- If a hook fails or rewrites files, report the exact outcome. Do not bypass hooks or amend automatically.
- If conflicts or ambiguous user changes make safe reconciliation unclear, stop and ask rather than guessing.

## Five-role collaboration

In collective mode, check the branch/worktree first; Product owns the goal and acceptance brief; Frontend and Backend coordinate contracts and implementation; QA supplies independent verification; Product confirms the outcome; then review and commit/publish only within the user's authorization. If a role is not relevant, record why rather than inventing work. Share evidence and handoffs; do not duplicate edits or claim a review that did not occur.
