# git-branchless

git-branchless is a suite of tools that enhances Git with a branchless workflow while maintaining full compatibility with traditional branch-based workflows. It provides powerful commit graph manipulation, visualization, and undo capabilities optimized for both novice users and power users working with large repositories. The tool is written in Rust and designed for performance, supporting in-memory operations and efficient graph queries using a segmented changelog DAG.

At its core, git-branchless introduces an event logging system that tracks all repository changes, enabling comprehensive undo functionality beyond Git's reflog. It provides commands for moving commits and subtrees (`git move`), visualizing commit graphs (`git smartlog`), navigating commit stacks (`git next/prev`), synchronizing branches (`git sync`), and testing commits (`git test`). The tool supports patch-stack workflows, anonymous branching, and divergent development patterns, making it particularly valuable for developers managing multiple lines of work or working in monorepos.

## Initialization

Initialize it in a repository.

```bash
# Initialize in a repository
cd /path/to/repo
git branchless init

# The init command will:
# 1. Install Git hooks (post-commit, post-checkout, reference-transaction, etc.)
# 2. Set up the main branch configuration
# 3. Initialize the event log database

# Verify installation
git smartlog
# Output shows commit graph:
# ⋮
# ◆ 86bdeac0 47d (master) Revert "Update foo"
```

## Smartlog: Commit Graph Visualization

Display a visual representation of your commit graph focused on draft commits.

```bash
# Show smartlog (aliased to git sl)
git smartlog

# Example output:
# ⋮
# ◇ 86bdeac0 47d (master) Revert "Update foo"
# ┃
# ● ec6d42e8 30s Create bar
# ┣━┓
# ┃ ◯ 55122556 23s Create baz
# ┃
# ◯ 87b20a4b 10s Create qux

# Use custom revset queries
git smartlog 'branches()'
git smartlog 'draft() & author.name("Alice")'

# Icons:
# ◆ - Current HEAD
# ◇ - Public commits (on main branch)
# ◯ - Draft commits
# ✕ - Hidden/abandoned commits

# Default revset: ((draft() | branches() | @) % main()) | branches() | @
```

## Undo: Time Travel for Your Repository

Undo any operation to the commit graph with an interactive interface.

```bash
# Undo last operation
git undo

# Interactive mode to browse history
git undo -i
# Use arrow keys to navigate, Enter to select, shows:
# Will apply these actions:
# 1. Hide commit 8d4738cd new message
#
# Confirm? [yN] y
# Applied 1 inverse event.

# Undo operations supported:
# - Commits and amended commits
# - Merges and rebases
# - Checkouts
# - Branch creations, updates, and deletions
# - Working copy changes (if snapshots exist)

# Example: undo a rebase that went wrong
git rebase -i HEAD~5
# ...make mistakes...
git undo
# Repository restored to pre-rebase state
```

## Move: Advanced Commit Manipulation

Move commits and subtrees around the commit graph with in-memory operations.

```bash
# Move a commit and all descendants
git move -s 55122556 -d 87b20a4b
# Output:
# Attempting rebase in-memory...
# [1/1] Committed as: c3841da6 Create baz
# branchless: processing 1 rewritten commit
# In-memory rebase succeeded.

# Move an entire branch (all commits in the stack)
git move -b feature-branch -d master
# Calculates merge-base and moves entire stack

# Move exact commits without descendants
git move -x HEAD^ -d HEAD
# Moves only the specified commit, reorders descendants

# Insert a commit between others
git move -s new-commit -d base-commit --insert

# Combine commits (fixup)
git move -x bugfix -d feature --fixup
# Combines bugfix into feature commit

# Default behavior:
git move -s abc123          # Moves to HEAD
git move -d feature         # Moves HEAD stack to feature

# Handle merge conflicts explicitly
git move -b feature -d master --merge
# Then resolve with:
# git add <resolved-files>
# git rebase --continue
```

## Revset Query Language

Query commits using a powerful expression language.

```bash
# Query draft commits
git query 'draft()'

# Query commits in current stack
git query 'stack()'

# Query by author
git query 'author.name("Alice") & draft()'

# Query by commit message
git query 'message("fix bug")'

# Query by changed paths
git query 'paths.changed("src/*.rs")'

# Query ancestors and descendants
git query 'ancestors(feature-branch)'
git query 'descendants(abc123)'
git query ':feature-branch'     # ancestors shorthand
git query 'abc123:'             # descendants shorthand

# Query only commits (set operations)
git query '(feature1 | feature2) % master'  # commits only in features
git query 'draft() & branches()'            # draft commits with branches
git query 'draft() - stack()'               # draft commits outside current stack

# Query by relationships
git query 'children(master)'
git query 'parents(HEAD)'
git query 'roots(draft())'      # root commits of draft set
git query 'heads(draft())'      # head commits of draft set

# Query by test status
git query 'tests.passed()'
git query 'tests.failed("cargo test")'

# Define aliases in git config
git config --global branchless.revsets.alias.d "draft()"
git config --global branchless.revsets.alias.siblings "children(parents(\$1)) - \$1"
git query 'd()'                 # uses alias
git query 'siblings(abc123)'    # uses parameterized alias
```

## Navigation: Move Through Commit Stacks

Navigate between commits in a stack without branch names.

```bash
# Move to next commit in stack
git next
# Output:
# branchless: running command: git checkout abc123
# Switched to branch 'feature'

# Move to previous commit
git prev

# Skip multiple commits
git next 3
git prev 2

# Interactive selection
git sw -i
# Shows interactive picker of commits to switch to

# Enter detached HEAD mode for branchless work
git checkout --detach master
git commit -m "experimental change"
git smartlog
# Shows commit without branch label
```

## Sync: Update All Branches

Rebase all local branches and commit stacks onto the main branch.

```bash
# Sync all draft commits
git sync
# Output:
# Attempting rebase in-memory...
# [1/4] Committed as: 239f21b7 feat(bug_report): create command
# [2/4] Committed as: df8615b4 feat(bug_report): use bugreport library
# ...
# In-memory rebase succeeded.
# Synced 50d7a659 cleanup(smartlog): use dedicated arrow character
# Merge conflict for 6935709d feat(bug_report): create command

# Sync and fetch remote first
git sync --pull
# Equivalent to: git pull && git sync

# Sync specific commits using revsets
git sync 'stack()'
git sync 'branches("feature/*")'

# Resolve conflicts for all stacks
git sync --merge

# Resolve conflicts for individual stack
git move -b conflicted-commit -d origin/master --merge
```

## Test: Run Tests Across Commits

Run tests on multiple commits and track results.

```bash
# Test all draft commits
git test run --exec 'cargo test'

# Test specific commits
git test run -x abc123 -x def456 --exec 'npm test'

# Test using revsets
git test run 'stack()' --exec 'make test'

# Show test results
git test show
git smartlog
# Commits annotated with test status

# Query by test status
git query 'tests.failed()'
git query 'tests.passed("cargo test")'

# Fix failing tests automatically
git test fix 'tests.failed()'
# Applies working copy changes from test output

# Re-run only failed tests
git test run 'tests.failed()' --exec 'pytest'
```

## Restack: Fix Abandoned Commits

Automatically repair commits that were abandoned by rewrites.

```bash
# Example scenario:
git commit -m "feature A"
git commit -m "feature B"
git checkout HEAD^
git commit --amend -m "feature A v2"
git smartlog
# Output:
# ◯ abc123 (rewritten as def456) feature A
# ┃
# ◯ def456 feature A v2
# ┃
# ◯ ghi789 feature B  (abandoned child)

# Fix automatically
git restack
# Output:
# Attempting rebase in-memory...
# [1/1] Committed as: jkl012 feature B
# In-memory rebase succeeded.

git smartlog
# Output:
# ◯ def456 feature A v2
# ┃
# ◯ jkl012 feature B  (restacked)
```

## Hide and Unhide: Manage Commit Visibility

Control which commits appear in the smartlog.

```bash
# Hide commits
git hide abc123
git hide 'draft() & author.name("temp work")'

# Unhide commits
git unhide abc123

# Hidden commits marked with ✕ if they have visible descendants
git smartlog
# ⋮
# ◇ master
# ┃
# ✕ abc123 (hidden)
# ┃
# ◯ def456 feature (visible descendant)
```

## Record: Interactive Commit Creation

Create commits interactively by selecting changes.

```bash
# Interactive staging similar to git add -p
git record

# Shows interactive interface for:
# - Selecting hunks to stage
# - Splitting hunks into smaller pieces
# - Editing hunks directly
# Then creates commit with selected changes

# Amend existing commit interactively
git record --amend
```

## Reword: Edit Commit Messages

Edit commit messages in your history.

```bash
# Reword a specific commit
git reword abc123

# Opens editor with commit message
# Save and close to update message

# Reword using revset
git reword 'stack()'
# Opens editor for each commit in stack
```

## Split: Split Commits

Split a commit into multiple commits.

```bash
# Split a commit interactively
git split abc123

# Process:
# 1. Checks out the commit's parent
# 2. Applies commit changes to working copy
# 3. Interactive staging (like git record)
# 4. Create multiple commits from pieces
# 5. Restacks descendants automatically
```

## Submit: Push to Remote

Push commits to remote repository or forge (GitHub, GitLab, etc.).

```bash
# Submit current stack
git submit

# Submit specific commits
git submit -x abc123 -x def456

# Submit with revset
git submit 'stack() & draft()'

# Configure forge integration in .git/config:
# [branchless "submit"]
#     forge = "github"
#     upstreamRemote = "origin"
```

## Amend: Amend Commits in History

Amend any commit in your history, not just HEAD.

```bash
# Amend a specific commit with current changes
git commit --fixup abc123
git restack --fixup

# Or use git amend
git amend abc123
# Stages changes and amends the specified commit
# Automatically restacks descendants
```

## Library API: Building Custom Tools

Use git-branchless as a library to build custom Git tools.

```rust
use lib::core::effects::Effects;
use lib::core::eventlog::{EventLogDb, EventReplayer};
use lib::core::dag::Dag;
use lib::git::Repo;
use git_branchless_revset::resolve_commits;

fn custom_operation() -> eyre::Result<()> {
    // Initialize effects for progress tracking
    let effects = Effects::new(Glyphs::detect());

    // Open repository and event log
    let repo = Repo::from_current_dir()?;
    let conn = repo.get_db_conn()?;
    let event_log_db = EventLogDb::new(&conn)?;
    let event_replayer = EventReplayer::from_event_log_db(
        &effects,
        &repo,
        &event_log_db,
    )?;

    // Build commit graph (DAG)
    let references_snapshot = repo.get_references_snapshot()?;
    let mut dag = Dag::open_and_sync(
        &effects,
        &repo,
        &event_replayer,
        event_cursor,
        &references_snapshot,
    )?;

    // Query commits using revsets
    let commits = resolve_commits(
        &effects,
        &repo,
        &mut dag,
        &[Revset("draft()".to_string())],
        &Default::default(),
    )?;

    // Perform operations on commits
    for commit in commits {
        println!("Processing commit: {:?}", commit);
    }

    Ok(())
}
```

## Library API: Rebase Operations

Build and execute rebase plans programmatically.

```rust
use lib::core::rewrite::{
    RebasePlanBuilder,
    RebasePlanPermissions,
    execute_rebase_plan,
    ExecuteRebasePlanOptions,
};

fn move_commits_programmatically() -> eyre::Result<()> {
    let effects = Effects::new(Glyphs::detect());
    let repo = Repo::from_current_dir()?;
    let dag = /* ... build dag ... */;

    // Verify we can rewrite commits
    let source_commits = /* ... resolve commits ... */;
    let permissions = RebasePlanPermissions::verify_rewrite_set(
        &dag,
        build_options,
        &source_commits,
    )??;

    // Build rebase plan
    let mut builder = RebasePlanBuilder::new(&dag, permissions);
    builder.move_subtree(source_oid, dest_oid);
    let plan = builder.build(&effects, &repo)?;

    // Execute plan
    let result = execute_rebase_plan(
        &effects,
        &repo,
        event_tx_id,
        &plan.unwrap(),
        &ExecuteRebasePlanOptions {
            now,
            event_tx_id,
            preserve_timestamps: false,
            force_in_memory: true,
            force_on_disk: false,
            detect_duplicate_commits_via_patch_id: true,
            resolve_merge_conflicts: false,
        },
    )?;

    println!("Rebase completed: {:?}", result);
    Ok(())
}
```

## Library API: Event System

Track and replay repository events for undo functionality.

```rust
use lib::core::eventlog::{Event, EventTransactionId};

fn track_custom_events() -> eyre::Result<()> {
    let repo = Repo::from_current_dir()?;
    let conn = repo.get_db_conn()?;
    let mut event_log_db = EventLogDb::new(&conn)?;

    // Create transaction
    let event_tx_id = event_log_db.make_transaction_id(
        SystemTime::now(),
        "custom_operation",
    )?;

    // Add events
    event_log_db.add_events(vec![
        Event::RewriteEvent {
            timestamp: now,
            event_tx_id,
            old_commit_oid: old_oid,
            new_commit_oid: new_oid,
        },
        Event::RefUpdateEvent {
            timestamp: now,
            event_tx_id,
            ref_name: "refs/heads/feature".into(),
            old_oid,
            new_oid,
            message: None,
        },
    ])?;

    Ok(())
}
```

## Summary

git-branchless transforms Git into a powerful tool for managing complex commit histories through its event-based architecture and in-memory operations. The smartlog provides immediate visibility into your work, while commands like `git move`, `git sync`, and `git undo` enable fearless manipulation of commits and branches. The revset query language offers precise commit selection, making it easy to operate on specific subsets of your history. These features combine to support advanced workflows like patch stacks, divergent development, and anonymous branching without sacrificing the familiarity of traditional Git operations.

The tool excels in large repositories and monorepos through performance optimizations including sparse indexes, segmented changelog DAGs for O(log n) merge-base calculations, and multithreaded operations. Its library API enables developers to build custom Git tooling with robust abstractions for repository operations, event tracking, and commit graph manipulation. Whether you're a novice seeking better undo capabilities or a power user managing dozens of concurrent patch stacks, git-branchless provides the flexibility and performance to streamline your Git workflow while maintaining full compatibility with standard Git commands and branch-based development.
