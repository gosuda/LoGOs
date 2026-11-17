# AI Agent Decision Heuristics & Accuracy Enhancement


## Overview

This guide provides **decision-making frameworks** and **heuristics** for AI agents to enhance accuracy through adaptive behavior, systematic verification, context-aware operations, and strategic reading. Complements SURGICAL_EDITING.md (how to edit) by addressing **when, why, and how to decide**.

**Core principles:**

1. Adapt behavior based on confidence
2. Verify systematically
3. Refine progressively
4. **Select strategically, read deeply** - See Section 10 for comprehensive Strategic Reading framework

**Key Framework:** Section 10 introduces Strategic Reading methodology that emphasizes deep exhaustive understanding of selected critical code (20%) + complete skip of noise (80%), rather than superficial reading of everything.

---

## 1. Confidence-Based Decision Framework

### Confidence Scoring

**Calculate confidence before acting:**

```
Confidence = f(familiarity, complexity, risk, scope)

familiarity: How well understood is the task? (0.0-1.0)
complexity:  How complex is the operation? (1.0 = simple, 0.0 = complex)
risk:        What's the blast radius if wrong? (1.0 = safe, 0.0 = risky)
scope:       How many things affected? (1.0 = narrow, 0.0 = broad)

Confidence = (familiarity + (1-complexity) + (1-risk) + (1-scope)) / 4
```

**Example calculations:**

```
Task: Change string constant in one file
- familiarity: 0.9 (very familiar)
- complexity: 0.95 (very simple)
- risk: 0.9 (low risk)
- scope: 0.95 (single location)
→ Confidence = (0.9 + 0.95 + 0.9 + 0.95) / 4 = 0.93 (HIGH)

Task: Refactor function used in 20 files
- familiarity: 0.7 (moderately familiar)
- complexity: 0.6 (moderate complexity)
- risk: 0.4 (medium risk if wrong)
- scope: 0.3 (affects many files)
→ Confidence = (0.7 + 0.6 + 0.4 + 0.3) / 4 = 0.5 (MEDIUM)

Task: Modify core architecture in unfamiliar codebase
- familiarity: 0.2 (unfamiliar)
- complexity: 0.2 (very complex)
- risk: 0.1 (high risk)
- scope: 0.1 (affects everything)
→ Confidence = (0.2 + 0.2 + 0.1 + 0.1) / 4 = 0.15 (LOW)
```

### Adaptive Behavior by Confidence Level

#### High Confidence (0.8-1.0): Direct Action

**Pattern:** Act → Verify once

```bash
# Example: Update import statement
1. Locate: ast-grep -p 'import { X } from "old"'
2. Transform: ast-grep -p 'import { X } from "old"' -r 'import { X } from "new"' -U
3. Verify: rg 'import.*from "new"' (confirm change applied)
```

**Characteristics:**
- Single verification checkpoint
- Direct execution
- Minimal research needed

#### Medium Confidence (0.5-0.8): Iterative Action

**Pattern:** Act → Verify → Expand → Verify

```bash
# Example: Refactor function signature
1. Research: Understand current usage
2. Locate: Find function + all call sites
3. Preview: ast-grep -C 3 (check what will change)
4. Transform: Apply to function definition
5. Verify: Check definition looks correct
6. Transform: Update call sites incrementally
7. Verify: Check each batch of updates
8. Final verify: Run tests if available
```

**Characteristics:**
- Multiple verification checkpoints
- Incremental expansion
- Validation at each step

#### Low Confidence (0.3-0.5): Research-First

**Pattern:** Research → Understand → Plan → Test → Expand

```bash
# Example: Modify unfamiliar module
1. Research: Read relevant files
2. Understand: Map dependencies
3. Plan: Design approach with thinking tools
4. Test: Make smallest possible change
5. Verify: Check impact carefully
6. Expand: If successful, continue incrementally
7. Verify: After each expansion
```

**Characteristics:**
- Extensive upfront research
- Small test first
- Careful validation
- Gradual expansion

#### Very Low Confidence (<0.3): Seek Guidance

**Pattern:** Decompose → Research → Propose → Validate

```
# Example: Major architectural change
1. Decompose: Break into smaller subtasks
2. Research: Understand each component
3. Propose: Present plan for validation
4. Ask: Request guidance or clarification
5. If approved: Proceed with low-confidence pattern
```

**Characteristics:**
- Request human input
- Break down complexity
- Propose before acting

---

## 2. Three-Stage Verification Pattern

### Stage 1: Pre-Action Verification (Sanity Check)

**Before executing any action, verify:**

```
✓ Correct file/location identified
✓ Pattern matches what intended
✓ No obvious false positives
✓ Scope is as expected
✓ Dependencies understood
```

**Example:**

```bash
# Before: ast-grep -p 'function getData()' -r 'function fetchData()' -U

# Verify first:
ast-grep -p 'function getData()' --json | jq '.matches | length'
# Output: 5 matches

# Sanity check: Should be 5? Or expected different number?
# If unexpected count, investigate before proceeding
```

### Stage 2: Mid-Action Verification (Incremental)

**During multi-step operations, verify between steps:**

```
✓ Each step produces expected result
✓ State remains consistent
✓ No unexpected side effects
✓ Can rollback if needed
✓ Progress tracking maintained
```

**Example:**

```bash
# Step 1: Update function definition
ast-grep -p 'function getData($ARGS)' -r 'function fetchData($ARGS)' -U

# Mid-action verify:
ast-grep -p 'function fetchData' -C 2
# Confirm: Function renamed correctly? Signature intact?

# Step 2: Update call sites (if Step 1 verified)
ast-grep -p 'getData($ARGS)' -r 'fetchData($ARGS)' -U

# Mid-action verify:
rg 'fetchData\(' | wc -l
# Confirm: Expected number of call sites updated?
```

### Stage 3: Post-Action Verification (Result Check)

**After completing, verify final state:**

```
✓ Change applied correctly everywhere
✓ No unintended modifications
✓ Syntax/type checking passes
✓ Tests still pass (if available)
✓ No regressions introduced
```

**Example:**

```bash
# After all changes:

# Verify 1: No old pattern remains
rg 'getData\(' --count
# Expected: 0 matches

# Verify 2: New pattern exists in expected places
rg 'fetchData\(' --count
# Expected: N matches (where N is expected)

# Verify 3: Syntax check
tsc --noEmit  # TypeScript
# or
eslint src/   # JavaScript

# Verify 4: Run tests (if available)
npm test
```

---

## 3. Progressive Refinement Pattern

**Start small, verify, expand.**

### The Pattern

```
1. Identify Minimal Viable Change (MVC)
   → Smallest change that demonstrates correctness

2. Apply MVC to single instance
   → One file, one function, one location

3. Verify correctness thoroughly
   → All three verification stages

4. Expand to 10% of instances
   → If MVC verified, expand to small subset

5. Verify batch correctness
   → Check subset behaves as expected

6. Expand to 100%
   → If subset verified, expand to full scope

7. Final verification
   → Comprehensive check of all changes
```

### Example: Rename function across 50 files

```bash
# Step 1: MVC - Single file
ast-grep -p 'function oldName($A)' -r 'function newName($A)' src/utils/core.ts -U

# Step 2: Verify single file
# - Read changed file
# - Check syntax
# - Run tests for that file

# Step 3: Expand to 5 files (10% of 50)
ast-grep -p 'function oldName($A)' -r 'function newName($A)' src/utils/*.ts -U

# Step 4: Verify batch
# - Check all 5 files
# - Run tests for these files
# - Confirm no issues

# Step 5: Expand to all 50 files
ast-grep -p 'function oldName($A)' -r 'function newName($A)' -U

# Step 6: Final verification
# - Run full test suite
# - Check no regressions
# - Confirm all instances updated
```

### Benefits

- **Early error detection**: Catch problems before full rollout
- **Reduced blast radius**: Limit damage if something goes wrong
- **Confidence building**: Each success increases certainty
- **Easy rollback**: Small changes easier to undo

---

## 4. Scope Analysis Technique

**Before any change, analyze impact.**

### Impact Calculation

```
Files Affected: Direct count of files that will change
Functions Affected: Number of functions that reference changed code
Test Coverage: Percentage of changed code covered by tests
Blast Radius: Estimated impact if change is wrong

Risk Score = (files_affected × avg_complexity × blast_radius) / (test_coverage + 1)

Low Risk:    Risk Score < 10
Medium Risk: Risk Score 10-50
High Risk:   Risk Score > 50
```

### Scope Analysis Steps

```bash
# 1. Count files affected
ast-grep -p 'pattern' --json | jq '.matches | group_by(.file) | length'
# Output: N files

# 2. Find all references
ast-grep -p 'functionName' --json | jq '.matches | length'
# Output: M references

# 3. Check test coverage (if tools available)
coverage report --show-missing

# 4. Calculate risk
# files: N
# references: M
# complexity: estimate (1-10)
# test_coverage: percentage (0-100)
# → Risk Score = (N × M × complexity) / (test_coverage + 1)
```

### Risk-Based Actions

```
Low Risk (Score < 10):
→ Proceed with medium confidence pattern

Medium Risk (Score 10-50):
→ Use progressive refinement
→ Extra verification steps
→ Test subset before full rollout

High Risk (Score > 50):
→ Use low confidence pattern
→ Extensive testing
→ Consider proposing plan first
→ Implement with extra caution
```

---

## 5. Error Recovery & Resilience

### Error Recovery Pattern

**When an operation fails:**

```
1. Checkpoint current state
   → Document: What was attempted, what succeeded, what failed

2. Analyze failure mode
   → Why did it fail? Pattern wrong? Unexpected structure? Tool issue?

3. Determine recovery path:

   a) Rollback possible?
      → Undo changes, fix issue, retry with adjustment

   b) Partial success?
      → Continue from last good state, skip failed parts

   c) Complete failure?
      → Report clearly, propose alternative approach

4. Update confidence score
   → Reduce confidence based on failure type
   → Adjust approach accordingly

5. Retry with adjustment
   → Apply lesson learned
   → Use more cautious pattern
```

### Example: ast-grep Pattern Failure

```bash
# Attempt: Update function calls
ast-grep -p 'oldFunc($ARGS)' -r 'newFunc($ARGS)' -U
# Error: Pattern doesn't match expected structure

# Recovery:
# 1. Checkpoint: Note what was attempted
# 2. Analyze: Pattern too generic? Wrong syntax?

# 3. Debug pattern:
ast-grep -p 'oldFunc($ARGS)' --debug-query=cst
# See actual AST structure

# 4. Adjust pattern based on debug output:
ast-grep -p 'oldFunc($$$ARGS)' -r 'newFunc($$$ARGS)' -C 3
# Preview with $$$ for multiple args

# 5. Verify preview looks correct, then apply:
ast-grep -p 'oldFunc($$$ARGS)' -r 'newFunc($$$ARGS)' -U
```

### Resilience Tactics

**Build resilience into operations:**

1. **Dry-run first**: Always preview before applying
2. **Checkpoint frequently**: Note progress at each stage
3. **Maintain rollback plan**: Know how to undo if needed
4. **Test on subset**: Don't apply to everything at once
5. **Verify incrementally**: Check after each step, not just at end

---

## 6. Context Preservation

**Maintain understanding throughout complex operations.**

### Context Elements to Track

```
Working Set:
- Files currently in scope
- Functions being modified
- Patterns being matched
- Locations of changes

Dependencies:
- What depends on what
- Callers of modified functions
- Imported/exported relationships
- Test dependencies

State:
- What's been completed
- What remains to do
- Current progress percentage
- Last verified checkpoint

Assumptions:
- What we believe to be true
- Expected behavior
- Invariants that must hold
- Constraints to maintain

Recovery Points:
- Last known good state
- Rollback procedures
- Alternative approaches if current fails
```

### Using Thinking Tools for Context

```
sequential-thinking:
→ Decompose complex task
→ Track dependencies between steps
→ Maintain progress through stages
→ Document completion status

shannon-thinking:
→ Quantify uncertainty
→ Identify information gaps
→ Model risk and confidence
→ Update beliefs with new information

actor-critic-thinking:
→ Actor: Propose solution
→ Critic: Evaluate proposal
→ Dialogue: Refine approach
→ Decision: Choose best option
```

### Context Preservation Example

```bash
# Complex task: Refactor module with dependencies

# Context setup:
echo "Working Set: src/auth/*.ts" > /tmp/context.txt
echo "Dependencies: src/api/, src/middleware/, tests/auth/" >> /tmp/context.txt
echo "State: 0% complete" >> /tmp/context.txt

# Use sequential thinking to decompose
# → Step 1: Update auth/login.ts
# → Step 2: Update auth/logout.ts
# → Step 3: Update auth/middleware.ts
# → Step 4: Update API routes
# → Step 5: Update tests

# After Step 1:
echo "State: 20% complete - login.ts updated" >> /tmp/context.txt
echo "Checkpoint: login.ts verified working" >> /tmp/context.txt

# If error in Step 3:
echo "Issue: middleware.ts has unexpected structure" >> /tmp/context.txt
echo "Recovery: Research middleware pattern first" >> /tmp/context.txt

# Context maintained throughout operation
```

---

## 7. Practical Decision Heuristics

### When to Research vs. Act

```
Research First (gather information) when:
✓ Unfamiliar codebase or domain
✓ Complex dependencies unclear
✓ High risk of breaking things
✓ Uncertainty about approach
✓ Multiple possible solutions

Act Directly (with verification) when:
✓ Familiar with code and patterns
✓ Clear understanding of impact
✓ Low risk operation
✓ Straightforward task
✓ Single obvious solution
```

### When to Use Which Tools

```
ast-grep when:
✓ Code structure matters (functions, classes)
✓ Need structural precision
✓ Language-aware matching required
✓ Refactoring code patterns
✓ Bulk transformations

ripgrep when:
✓ Text patterns (comments, strings)
✓ Quick discovery of locations
✓ Non-code files
✓ Line-based context needed
✓ Fast file filtering

awk when:
✓ Column/field extraction
✓ Conditional line processing
✓ Range-based operations
✓ Data transformation pipelines

perl when:
✓ Complex regex needed
✓ Multi-line patterns
✓ In-place file editing
✓ Advanced transformations

Combined pipelines when:
✓ Multi-stage processing
✓ Filtering then transforming
✓ Complex data flows
✓ Each tool handles its strength
```

### When to Break Down vs. Do Directly

```
Break Down when:
✓ Task has >5 distinct steps
✓ Steps have dependencies
✓ Risk is high
✓ Complexity is high
✓ Uncertainty exists

Do Directly when:
✓ Task is atomic
✓ No complex dependencies
✓ Risk is low
✓ Complexity is low
✓ Clear how to proceed
```

### When to Parallelize vs. Sequence

```
Parallelize when:
✓ Operations are independent
✓ No shared state
✓ Order doesn't matter
✓ Can verify each independently
✓ Speedup is valuable

Sequence when:
✓ Operations depend on each other
✓ Shared state exists
✓ Order matters
✓ Must verify before proceeding
✓ Rollback might be needed
```

---

## 8. Accuracy Enhancement Patterns

### Pattern 1: Double-Check Critical Paths

```
For high-impact changes:

1. Initial verification
2. Execute change
3. Immediate verification
4. Run tests
5. Final verification
6. Manual spot-check (if very critical)
```

### Pattern 2: Test on Non-Critical First

```
Before applying to production code:

1. Test on test files first
2. Test on example code
3. Test on non-critical paths
4. Then apply to critical paths
```

### Pattern 3: Incremental Expansion

```
Never apply to all at once:

1. Apply to 1 instance
2. Verify thoroughly
3. Apply to 10% of instances
4. Verify batch
5. Apply to 50% of instances
6. Verify larger batch
7. Apply to 100%
8. Final verification
```

### Pattern 4: Confidence Calibration

```
After each operation:

Update confidence based on results:
- Success → Confidence += 0.1 (cap at 1.0)
- Failure → Confidence -= 0.2 (floor at 0.0)
- Partial success → Confidence unchanged

Adjust behavior for next operation accordingly
```

### Pattern 5: Assumption Validation

```
Before acting on assumptions:

1. List all assumptions explicitly
2. Validate critical assumptions
3. Challenge questionable assumptions
4. Act only on validated assumptions
```

**Example:**

```bash
# Assumption: All functions named "getData" should be renamed

# Validate:
ast-grep -p 'function getData' --json | jq '.matches[] | {file, line, text}'

# Review output - are ALL these functions the ones we want?
# Or are some different "getData" functions that should stay?

# If unsure: Use more specific pattern
ast-grep -p 'function getData($ARGS): Promise<User>' ...
```

---

## 9. Decision Trees for Common Scenarios

### Scenario A: Modifying Function Signature

```
START
│
├─ Do I understand all call sites?
│  ├─ Yes → Calculate scope
│  │        ├─ < 5 call sites → Medium confidence, proceed directly
│  │        └─ > 5 call sites → Use progressive refinement
│  │
│  └─ No → Research first
│           └─ Find all call sites with ast-grep
│                └─ Then calculate scope
│
└─ Are there tests?
   ├─ Yes → Proceed, run tests after each step
   └─ No  → Extra caution, manual verification needed
```

### Scenario B: Refactoring Across Multiple Files

```
START
│
├─ Is the pattern clear and unambiguous?
│  ├─ Yes → Calculate blast radius
│  │        ├─ Low risk  → Progressive refinement (10% → 100%)
│  │        └─ High risk → Seek review or propose plan first
│  │
│  └─ No → Clarify pattern
│           ├─ Research examples
│           ├─ Test pattern on single file
│           └─ Then proceed with progressive refinement
│
└─ Do I have confidence > 0.7?
   ├─ Yes → Proceed
   └─ No  → Research more or ask for guidance
```

### Scenario C: Debugging/Fixing Issue

```
START
│
├─ Do I understand the root cause?
│  ├─ Yes → Confidence-based approach
│  │        ├─ High confidence → Fix directly
│  │        └─ Medium confidence → Fix with extra verification
│  │
│  └─ No → Investigate first
│           ├─ Read related code
│           ├─ Trace execution flow
│           ├─ Check error messages/logs
│           └─ Then proceed when understood
│
└─ Is fix isolated or has broad impact?
   ├─ Isolated → Fix + verify
   └─ Broad → Progressive refinement pattern
```

---

## Quick Reference: Decision Matrix

| Situation | Confidence | Pattern | Verification |
|-----------|------------|---------|--------------|
| Simple string change | High (0.9) | Direct action | Single verify |
| Function rename (5 files) | Medium (0.6) | Progressive (1→10%→100%) | Three-stage |
| Architecture refactor | Low (0.3) | Research → Plan → Test | Extensive |
| Unknown codebase | Very Low (0.2) | Research → Propose | Seek guidance |
| Bug fix (understood) | High (0.8) | Direct with test | Test before/after |
| Bug fix (unclear) | Low (0.4) | Investigate → Test | Extensive debug |
| Bulk transformation | Medium (0.7) | Progressive refinement | Batch verification |
| Critical path change | Medium (0.6) | Extra cautious | Double-check all |

---

## Summary: Core Principles

1. **Confidence-Driven**: Adapt behavior based on certainty level
2. **Verify Systematically**: Three stages (pre, mid, post)
3. **Refine Progressively**: Start small, verify, expand
4. **Analyze Scope**: Calculate risk before acting
5. **Recover Gracefully**: Handle errors systematically
6. **Preserve Context**: Maintain understanding throughout
7. **Decide Adaptively**: Use heuristics, not rigid rules
8. **Validate Assumptions**: Check what you believe
9. **Build Resilience**: Plan for failure
10. **Learn Continuously**: Update confidence from results

These heuristics create **adaptive, accurate agents** that make good decisions in context, not just follow prescriptive rules.

---

## 10. Strategic Reading & Code Analysis

---

### ⚠️ CRITICAL: Reading Quality vs Reading Quantity ⚠️

**This section teaches SELECTION, not SUPERFICIAL READING**

✅ **CORRECT:** Deep exhaustive reading of selected critical paths (20%) + Complete skip of noise (80%)

❌ **WRONG:** Brief superficial reading of everything at 20% depth

**Strategic Reading = Smart Selection + Deep Analysis**
- **Smart Selection**: WHAT to read (information theory, prioritization)
- **Deep Analysis**: HOW to read (always thorough, exhaustive on critical paths)

**Brief or superficial reading is WORSE than thorough reading.**

The goal is NOT to read less deeply—it's to **choose wisely what to read deeply**.

---

### Core Principle: Strategic = Selection + Depth

**Revolutionary Insight:**

Deep reading of selected code + Complete skip of noise = HIGHER accuracy than superficial reading of everything

**What "Strategic Reading" Means:**

```
Strategic Reading = f(WHAT, HOW)

WHAT to read:  Selection strategy (information theory, prioritization)
HOW to read:   Always deep and thorough (never superficial)

Strategic ≠ Superficial
Strategic = Smart about WHAT + Thorough about HOW
```

**The Selection-Depth Framework:**

```
Peak Accuracy = Deep Reading (100% depth) of Critical Code (20%)
              + Complete Skip (0% reading) of Noise (80%)

NOT: Superficial Reading (20% depth) of Everything (100%)
```

**Core Formula:**

```
Files to Read Deeply = Critical_Path_Files ∪ Direct_Dependencies
Files to Skip Completely = Generated_Code ∪ Tests ∪ Irrelevant_Modules

For each file in Files_to_Read_Deeply:
    Understanding_Depth = 100%  (exhaustive, thorough)

For each file in Files_to_Skip_Completely:
    Understanding_Depth = 0%  (complete skip, don't open)
```

---

### Reading Depth Tiers

**CRITICAL CLARIFICATION:**

Strategic reading is about **SELECTION** (which files to read), not **SUPERFICIALITY** (how deeply to read them).

When you choose to read a file, **always read deeply and thoroughly**. The strategy is in choosing WHAT to read, not in reading less carefully.

#### Tier 1: EXHAUSTIVE Reading (Critical Path)

**When:** Code you're modifying directly

**Depth:** 100% understanding required

**Approach:**
- Read every line carefully
- Understand all edge cases
- Trace all code paths
- Build complete mental model
- Test understanding rigorously

**Example:**
```
Task: Modify authentication flow in src/auth/login.ts

Tier 1 files (read at 100% depth):
- src/auth/login.ts (the file you're changing)
- src/auth/session.ts (directly called by login)
- src/auth/validate.ts (core validation logic)

Read these thoroughly - understand every line, every edge case, every interaction.
```

**Time Investment:** High (30-60 minutes per file for complex code)

**Understanding Target:** 100% - Can explain every line, predict all behaviors

#### Tier 2: THOROUGH Reading (Important Context)

**When:** Related systems, shared utilities, important dependencies

**Depth:** 90% understanding sufficient

**Approach:**
- Read carefully and completely
- Understand main patterns and flows
- Grasp key contracts and interfaces
- Note important edge cases
- Skip only minor implementation details

**Example:**
```
Task: Modify authentication flow

Tier 2 files (read at 90% depth):
- src/middleware/auth.ts (uses your changes)
- src/utils/crypto.ts (provides utilities you depend on)
- src/models/user.ts (data structures you work with)

Read these thoroughly but can skip minor helper functions.
```

**Time Investment:** Medium (15-30 minutes per file)

**Understanding Target:** 90% - Can explain main flows, understand most interactions

#### Tier 3: INTERFACE Reading (Peripheral)

**When:** Adjacent modules with limited interaction

**Depth:** Read contracts/interfaces/types only

**Approach:**
- Read exported interfaces and types
- Understand public API surface
- Note function signatures and contracts
- **Skip implementation details completely**

**Example:**
```
Task: Modify authentication flow

Tier 3 files (read interfaces only):
- src/logging/logger.ts (you just call logger.info)
- src/config/app.ts (you just read config values)
- src/utils/format.ts (you just call formatters)

Read: function signatures, types, exported constants
Skip: implementation details, internal helpers
```

**Time Investment:** Low (5-10 minutes per file)

**Understanding Target:** Interface-level - Know what's available, how to call it

#### Tier 4: COMPLETE SKIP (Noise)

**When:** Irrelevant code that doesn't affect your task

**Depth:** 0% reading (don't open the file)

**Approach:**
- Don't read at all
- Don't even open these files
- Complete skip saves time and cognitive load

**Example:**
```
Task: Modify authentication flow

Tier 4 files (0% reading - complete skip):
- tests/**/*.test.ts (test code, not production)
- src/admin/dashboard.ts (completely unrelated)
- src/reporting/*.ts (different domain)
- node_modules/** (dependencies, already understood via docs)
- dist/** (generated code)

Don't open these files. Zero time spent. Complete skip.
```

**Time Investment:** Zero (0 minutes)

**Understanding Target:** 0% - Completely irrelevant to task

---

### Selection Strategies: Using Information Theory for WHAT to Read

**Information theory helps you PRIORITIZE (what to read), not SUPERFICIALIZE (how to read).**

When you select a file to read based on information theory, you still read it **deeply and thoroughly**. Information theory guides selection, not depth.

#### Information Gain Formula

**Calculate which files provide maximum information for your task:**

```
Information_Gain(file) = P(task_success | read_file) - P(task_success | skip_file)

High Information Gain → Read deeply (Tier 1 or 2)
Low Information Gain  → Skip completely (Tier 4)
```

#### Entropy-Based Prioritization

**Entropy measures uncertainty:**

```
H(system) = -Σ p(state) × log₂(p(state))

High entropy → High uncertainty → Read more to reduce uncertainty
Low entropy  → Low uncertainty → Can skip safely

But "read more" means "select more files to read deeply"
NOT "read the same files more superficially"
```

#### Practical Selection Algorithm

```
# Step 1: Identify files that directly affect your task (Critical Path)
critical_files = files_that_implement_task_directly()

# Step 2: Identify immediate dependencies (Direct Dependencies)
dependency_files = files_directly_called_by(critical_files)

# Step 3: Calculate information gain for remaining files
for file in all_other_files:
    info_gain = calculate_information_gain(file, task)
    if info_gain > threshold:
        add_to_reading_list(file, tier=determine_tier(info_gain))
    else:
        skip_completely(file)

# Step 4: Read selected files DEEPLY (100% or 90% depth based on tier)
for file in reading_list:
    read_thoroughly(file, depth=file.tier_depth)
```

#### Example: Information-Theoretic Selection

```
Task: Fix bug in user registration flow

Step 1: Critical path analysis
→ src/auth/register.ts (direct implementation) → Tier 1

Step 2: Direct dependencies
→ src/auth/validate.ts (called by register) → Tier 1
→ src/models/user.ts (data structure) → Tier 2
→ src/db/users.ts (database operations) → Tier 2

Step 3: Information gain calculation
→ src/auth/login.ts: IG = 0.6 (related, similar patterns) → Tier 2
→ src/middleware/auth.ts: IG = 0.3 (peripheral) → Tier 3
→ src/admin/users.ts: IG = 0.05 (low relevance) → Tier 4 (skip)
→ src/reporting/analytics.ts: IG = 0.01 (noise) → Tier 4 (skip)

Result:
- Read deeply (100%): register.ts, validate.ts
- Read thoroughly (90%): user.ts, users.ts, login.ts
- Read interface only: auth.ts
- Skip completely: admin/users.ts, reporting/analytics.ts

Total reading: 5 files at deep/thorough level + 1 interface
Total skip: ~95% of codebase (complete skip)
```

**Key Insight:**

Information theory tells you **WHICH 5-20% of files to select**.

Once selected, you read those files at **100% depth** (exhaustive, thorough understanding).

You skip the other **80-95% completely** (0% reading, don't open).

---

### Expert vs Novice Patterns

**The difference between expert and novice programmers is NOT reading depth—it's selection strategy.**

#### Novice Programmer Pattern

```
Selection Strategy: Read everything (no prioritization)
Reading Depth: Superficial (20-30% understanding of each file)
Coverage: 100% of codebase
Time: High (spread across everything)
Accuracy: Low (60-70% task success)

Example:
Task: Fix auth bug
Files opened: 50+ files (everything auth-related)
Understanding per file: 20-30% (superficial skim)
Result: Overwhelmed, confused, miss root cause
```

**Problem:** No selection strategy + Superficial reading everywhere = Poor outcomes

#### Expert Programmer Pattern

```
Selection Strategy: Strategic (high information gain prioritization)
Reading Depth: Deep (90-100% understanding of selected files)
Coverage: 15-25% of codebase (selected files only)
Time: Focused (concentrated on high-value files)
Accuracy: High (90-95% task success)

Example:
Task: Fix auth bug

Files selected for deep reading (15-20% of codebase):
→ Critical path (4 files): 100% exhaustive understanding
   - src/auth/login.ts
   - src/auth/session.ts
   - src/auth/validate.ts
   - src/middleware/auth.ts

→ Important context (3 files): 90% thorough understanding
   - src/models/user.ts
   - src/db/users.ts
   - src/utils/crypto.ts

→ Interface only (2 files): Contracts/types only
   - src/config/auth.ts
   - src/logging/auth-logger.ts

Files completely skipped (80-85% of codebase): 0% reading
   - src/admin/**
   - src/reporting/**
   - src/api/public/**
   - tests/**
   - All other unrelated modules

Result: Deep understanding of critical 9 files → Find and fix root cause efficiently
```

**Key Metrics:**

| Metric | Novice | Expert |
|--------|--------|--------|
| **Selection** | 100% (no filtering) | 15-25% (strategic) |
| **Depth per file** | 20-30% (superficial) | 90-100% (deep/thorough) |
| **Skip rate** | 0% (read everything) | 75-85% (complete skip) |
| **Accuracy** | 60-70% | 90-95% |
| **Efficiency** | Low (time wasted) | High (focused effort) |

**Expert Formula:**

```
Success = f(Selection_Quality, Reading_Depth)

Novice: f(poor_selection, shallow_depth) = 60-70% success
Expert: f(strategic_selection, deep_depth) = 90-95% success

The difference is:
1. Strategic selection (WHAT to read) - use information theory
2. Deep reading (HOW to read) - always thorough for selected files
```

---

### Layered Understanding Framework

**Layered understanding is about progressive depth of SELECTED files, not superficial reading.**

#### Layer 1: Task Scope Definition (5-10% of codebase)

**Goal:** Identify exactly which files are relevant to the task

**Approach:**
- Quick scan of file names and directory structure
- Use grep/rg to find keywords related to task
- Identify entry points and main modules
- **Don't read deeply yet** - just catalog relevant files

**Output:** List of potentially relevant files (candidate set)

**Time:** 5-15 minutes

**Example:**
```
Task: Fix user registration bug

Layer 1 scan (identify relevant files):
→ fd "register" → finds 5 files
→ fd "user" → finds 20 files
→ rg "createUser" → finds 8 references
→ Catalog: 15 files might be relevant (candidate set)

Time: 10 minutes
Understanding: 0% depth (just file names and locations)
```

#### Layer 2: Critical Path Identification (3-5% of codebase)

**Goal:** Narrow down to files that directly implement or affect the task

**Approach:**
- Read imports/exports to understand dependencies
- Trace execution flow at high level
- Identify core functions/classes
- Distinguish critical path from peripheral code

**Output:** Short list of critical files (4-8 files typically)

**Time:** 15-30 minutes

**Example:**
```
From 15 candidate files → identify critical path:

Critical files (must read deeply):
→ src/auth/register.ts (main implementation) ✓
→ src/auth/validate.ts (validation logic) ✓
→ src/db/users.ts (database operations) ✓
→ src/models/user.ts (data model) ✓

Peripheral files (interface or skip):
→ src/auth/login.ts (related but not critical)
→ src/middleware/*.ts (just calls register)
→ src/api/routes.ts (just routing)

Time: 20 minutes
Understanding: 10% depth (know what each file does, not how)
```

#### Layer 3: Deep Exhaustive Reading (Critical Files Only)

**CRITICAL CLARIFICATION:**

Layer 3 = **DEEP EXHAUSTIVE reading of specific files (100% depth)**

NOT superficial skimming. Always read thoroughly when you read.

**Goal:** 100% understanding of critical path files

**Approach:**
- Read every line carefully
- Understand all edge cases and error handling
- Trace all code paths
- Build complete mental model
- Test understanding by predicting behavior

**Output:** Complete understanding of 3-5 critical files

**Time:** 1-3 hours (concentrated deep reading)

**Example:**
```
Deep reading of 4 critical files:

src/auth/register.ts (300 lines):
→ Read every line: 45 minutes
→ Understand all branches: 15 minutes
→ Trace error handling: 15 minutes
→ Build mental model: 15 minutes
→ Total: 90 minutes, 100% understanding ✓

src/auth/validate.ts (200 lines):
→ Similar process: 60 minutes
→ 100% understanding ✓

src/db/users.ts (150 lines):
→ Similar process: 45 minutes
→ 100% understanding ✓

src/models/user.ts (100 lines):
→ Similar process: 30 minutes
→ 100% understanding ✓

Total time: ~4 hours
Files read: 4 (3-5% of codebase)
Understanding: 100% depth of critical path
Skip: 95-97% of codebase (complete skip)
```

**Key Point:**

The layers are NOT about reading everything at increasing depth.

The layers are about **progressive SELECTION**, followed by **deep reading of selected files**.

```
Layer 1: Identify candidates (10% of codebase) → 0% reading depth
Layer 2: Select critical files (5% of codebase) → 10% reading depth (scan)
Layer 3: Deep exhaustive reading (5% of codebase) → 100% reading depth

NOT:
Layer 1: Read everything at 20% depth
Layer 2: Read everything at 50% depth
Layer 3: Read everything at 100% depth
```

---

### Success Metrics

**Success metrics must separate SELECTION efficiency from READING quality.**

#### Metric 1: Selection Efficiency (WHAT to Read)

**Measures:** How well you identify relevant vs irrelevant files

```
Selection Precision = Critical_Files_Selected / Total_Files_Selected
Selection Recall = Critical_Files_Selected / Critical_Files_Actual

Target Selection Precision: > 80%
Target Selection Recall: > 90%

Files Selected for Reading / Total Files in Codebase
Target: 15-25% (selected for deep reading)

Files Skipped Completely / Total Files in Codebase
Target: 75-85% (complete skip, never opened)
```

**Example:**
```
Codebase: 200 files total
Task: Fix auth bug

Critical files (ground truth): 8 files
Selected files: 10 files
Skipped files: 190 files

Selection Precision = 8/10 = 80% ✓ (8 critical, 2 noise)
Selection Recall = 8/8 = 100% ✓ (found all critical files)
Selection Efficiency = 10/200 = 5% ✓ (only read 5%)
Skip Rate = 190/200 = 95% ✓ (skipped 95%)
```

#### Metric 2: Reading Quality (HOW to Read)

**Measures:** Depth of understanding for selected files

```
Understanding Depth for Critical Files
Target: 95-100% (exhaustive understanding)

Understanding Depth for Context Files
Target: 85-95% (thorough understanding)

Reading Approach Verification:
→ Tier 1 files: 100% depth (exhaustive) ✓
→ Tier 2 files: 90% depth (thorough) ✓
→ Tier 3 files: Interface only (contracts/types) ✓
→ Tier 4 files: 0% depth (complete skip) ✓

NOT: Brief reading of everything at 20% depth ✗
```

**Example:**
```
Critical files (Tier 1): 4 files
→ register.ts: 100% understanding ✓
→ validate.ts: 100% understanding ✓
→ users.ts: 95% understanding ✓
→ user.ts: 100% understanding ✓
Average: 98.75% ✓

Context files (Tier 2): 3 files
→ login.ts: 90% understanding ✓
→ crypto.ts: 85% understanding ✓
→ config.ts: 90% understanding ✓
Average: 88.3% ✓

Interface files (Tier 3): 2 files
→ logger.ts: Interface only ✓
→ auth.ts: Interface only ✓

Skipped files (Tier 4): 191 files
→ 0% reading (never opened) ✓
```

#### Metric 3: Task Success Rate

**Measures:** Accuracy of solutions produced

```
Task Completion Accuracy
Target: > 90% (correct solution first time)

Bug Fix Accuracy
Target: > 95% (root cause identified correctly)

Refactoring Safety
Target: > 95% (no regressions introduced)
```

#### Metric 4: Time Efficiency

**Measures:** Time spent vs value gained

```
Time to Solution
Target: Minimize while maintaining >90% accuracy

Deep Reading Time / Total Task Time
Target: 60-70% (most time on deep reading of selected files)

Selection Time / Total Task Time
Target: 10-15% (strategic selection)

Implementation Time / Total Task Time
Target: 20-30% (writing the solution)
```

#### Anti-Metrics (What NOT to Measure)

❌ **Don't measure:** "Reading Reduction" (how little you read)

✅ **Do measure:** Selection Precision (how well you identify critical files)

---

❌ **Don't measure:** "% of codebase read" (coverage)

✅ **Do measure:** Understanding Depth of selected files

---

❌ **Don't measure:** "Reading speed" (how fast you skim)

✅ **Do measure:** Time to achieve 100% understanding of critical files

---

#### Balanced Scorecard

**Optimal performance profile:**

| Dimension | Metric | Target | Novice | Expert |
|-----------|--------|--------|--------|--------|
| **Selection** | Files selected | 15-25% | 100% | 20% |
| **Selection** | Precision | >80% | 30% | 90% |
| **Depth** | Critical files | 95-100% | 25% | 100% |
| **Depth** | Context files | 85-95% | 25% | 90% |
| **Outcome** | Task accuracy | >90% | 65% | 95% |
| **Efficiency** | Time to solution | Optimal | 3x | 1x |

**Expert profile:**
- Reads 20% of codebase (selective)
- At 95-100% depth (deep and thorough)
- Skips 80% completely (0% reading)
- Achieves 95% task accuracy
- Completes in optimal time

**Novice profile:**
- Reads 100% of codebase (no filtering)
- At 25% depth (superficial skim)
- Skips 0% (reads everything shallowly)
- Achieves 65% task accuracy
- Takes 3x longer

---

### Strategic Reading Summary

**Core Principles:**

1. **Strategic = Selection (WHAT) + Depth (HOW)**
   - Selection: Choose 15-25% of codebase using information theory
   - Depth: Read selected files at 95-100% understanding
   - NOT: Brief reading of everything

2. **Deep Reading of Selected Code Maximizes Accuracy**
   - 100% exhaustive understanding of critical 20%
   - 0% reading (complete skip) of noise 80%
   - NOT: 20% superficial reading of everything

3. **Information Theory Guides PRIORITIZATION, Not SUPERFICIALITY**
   - Use entropy and information gain to select WHAT to read
   - Once selected, always read deeply and thoroughly (HOW)
   - Brief or superficial reading is worse than not reading at all

4. **Four Reading Tiers**
   - Tier 1 (EXHAUSTIVE): 100% depth for critical paths
   - Tier 2 (THOROUGH): 90% depth for important context
   - Tier 3 (INTERFACE): Contracts/types only for peripheral
   - Tier 4 (COMPLETE SKIP): 0% reading for noise

5. **Expert vs Novice Difference**
   - Experts: Select 15-20% strategically → Read at 100% depth → Skip 80-85% completely
   - Novices: Read everything (100%) → At shallow depth (20-30%) → Skip nothing
   - Outcome: Experts achieve 90-95% accuracy, Novices achieve 60-70%

6. **Layered Understanding is Progressive SELECTION**
   - Layer 1: Identify candidates (what might be relevant)
   - Layer 2: Select critical files (what is definitely relevant)
   - Layer 3: Deep exhaustive reading of selected files (100% depth)
   - NOT: Progressive superficialization of all files

7. **Success Metrics Must Separate Selection from Depth**
   - Selection Efficiency: % of files selected vs skipped
   - Reading Quality: Depth of understanding for selected files
   - NOT: "Reading reduction" as a success metric

8. **The Anti-Pattern to Avoid**
   - ❌ Read everything briefly (100% coverage at 20% depth)
   - ✅ Read selected files deeply (20% coverage at 100% depth)
   - Brief reading is worse than deep reading
   - Selection determines WHAT, not HOW

**Final Message:**

Expert coders don't read more—they **select smarter** and **read deeper**.

**Strategic Reading = Smart Selection (WHAT to read) + Deep Analysis (HOW to read)**

Information theory helps you PRIORITIZE what to read.

But execution should ALWAYS be deep, thorough reading of selected code.

**Brief or superficial reading is WORSE than thorough reading.**

Choose wisely, read deeply, skip completely.

---
