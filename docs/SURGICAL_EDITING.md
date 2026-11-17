# Surgical Editing Guide - Human Copy/Paste Patterns

## Overview

This guide teaches AI agents to edit like humans do: **locate precisely, copy context, transform, paste surgically**. Includes clipboard patterns (📋) for multi-location edits and parallel operations.

**Core principle:** Precision first. Token efficiency is a natural side effect.

---

## The Basic Pattern: Find → Copy → Paste

### Step 1: Find (Locate precisely)

**Use the right tool for location:**

```bash
# Code structure with ast-grep
ast-grep -p 'function $NAME($ARGS) { $$$ }' file.ts

# Text patterns with ripgrep
rg -n "TODO: fix this" src/

# File discovery
fd -e ts -e tsx "component"

# Line ranges with awk
awk '/start_pattern/,/end_pattern/ {print NR}' file.txt
```

### Step 2: Copy (Extract context)

**Extract minimal necessary context:**

```bash
# Read specific line range
Read(file.ts, offset=100, limit=10)  # Lines 100-110

# ast-grep context
ast-grep -p 'pattern' -C 3  # 3 lines context

# ripgrep context
rg "pattern" -A 2 -B 2  # 2 lines before/after

# awk extraction
awk 'NR>=100 && NR<=110' file.txt
```

### Step 3: Paste (Apply surgically)

**Apply precise transformations:**

```bash
# ast-grep surgical replacement
ast-grep -p 'old($A)' -r 'new($A)' -U

# Edit specific lines
Edit(file.ts, line=105, content="new content")

# awk in-place (via temp file)
awk '{gsub(/old/,"new")}1' file.txt > tmp && mv tmp file.txt

# awk with conditions
awk 'NR==105 {gsub(/old/,"new")}1' file.txt > tmp && mv tmp file.txt
```

---

## 📋 Clipboard Patterns

### Pattern 1: Multi-Location Clipboard

**Store multiple change locations, apply patches independently:**

```bash
# 📋 Build clipboard: find all locations
declare -a clipboard_locations=(
  "src/components/Button.tsx:45"
  "src/components/Input.tsx:120"
  "src/utils/helpers.ts:30"
)

# 📋 Copy context from each location (parallel reads)
Read(src/components/Button.tsx, offset=43, limit=5)
Read(src/components/Input.tsx, offset=118, limit=5)
Read(src/utils/helpers.ts, offset=28, limit=5)

# 📋 Paste changes to each location
Edit(src/components/Button.tsx, line=45, ...)
Edit(src/components/Input.tsx, line=120, ...)
Edit(src/utils/helpers.ts, line=30, ...)
```

**Real example:**
```bash
# Update import in multiple files
fd -e ts | rg -l "old-library" | while read file; do
  line=$(rg -n "import.*old-library" "$file" | cut -d: -f1)
  # Each file+line is a clipboard entry
  echo "📋 Clipboard: $file:$line"
done
```

### Pattern 2: Single Change, Multiple Pastes

**Copy once, paste everywhere:**

```bash
# 📋 Find all paste locations
ast-grep -p 'console.log($MSG)' --json > clipboard.json

# 📋 Preview all pastes
ast-grep -p 'console.log($MSG)' -r 'logger.info($MSG)' -C 2

# 📋 Apply to all locations at once
ast-grep -p 'console.log($MSG)' -r 'logger.info($MSG)' -U
```

### Pattern 3: Parallel Clipboard Operations

**Multiple independent clipboard entries, execute in parallel:**

```bash
# 📋 Define multiple clipboard entries
clipboard_entry_1() {
  ast-grep -p 'import { old }' -r 'import { new }' -U
}

clipboard_entry_2() {
  rg -l "TODO" | xargs -I{} sh -c 'awk "{gsub(/TODO: /,\"DONE: \")}1" "{}" > tmp && mv tmp "{}"'
}

clipboard_entry_3() {
  fd ".test.ts" | while read f; do
    awk '/describe\(/,/\}\);/ {gsub(/old/, "new")}; {print}' "$f" > tmp && mv tmp "$f"
  done
}

# Execute all clipboard entries in parallel
clipboard_entry_1 &
clipboard_entry_2 &
clipboard_entry_3 &
wait  # Wait for all pastes to complete
```

### Pattern 4: Staged Clipboard (Dependencies)

**When paste operations depend on each other:**

```bash
# 📋 Stage 1: Update function definition
ast-grep -p 'function getData($ARGS)' \
         -r 'function getData($ARGS, newParam: string)' -U

# 📋 Stage 2: Update all call sites (depends on Stage 1)
ast-grep -p 'getData($A, $B)' \
         -r 'getData($A, $B, "default")' -U

# 📋 Stage 3: Update tests (depends on Stage 2)
ast-grep -p 'expect(getData($X, $Y))' \
         -r 'expect(getData($X, $Y, "default"))' -U
```

---

## Tool Selection (Flexible)

### ast-grep - Code Structure

**When to use:** Functions, classes, imports, AST nodes

```bash
# Find by pattern
ast-grep -p 'function $NAME($ARGS) { $$$ }' -l typescript

# Preview transformation
ast-grep -p 'old($A)' -r 'new($A)' -C 3

# Apply transformation
ast-grep -p 'old($A)' -r 'new($A)' -U

# Complex patterns
ast-grep -p 'class $CLASS { $$$; $METHOD() { $$$ }; $$$ }'
```

### ripgrep - Text Patterns

**When to use:** Text search, comments, strings, line numbers

```bash
# Find with line numbers
rg -n "pattern" src/

# Context around matches
rg "pattern" -A 3 -B 3

# Find files containing pattern
rg -l "pattern"

# Count occurrences
rg -c "pattern"

# JSON output for scripting
rg "pattern" --json
```

### awk - Data Extraction & Transformation

**When to use:** Column extraction, conditional logic, ranges

```bash
# Extract columns
rg "pattern" | awk '{print $1, $3}'

# Line ranges
awk 'NR>=100 && NR<=200' file.txt

# Pattern ranges
awk '/START/,/END/ {print}' file.txt

# Conditional replacement
awk '{if ($1 == "old") $1 = "new"; print}' file.txt

# Field separator
awk -F: '{print $1, $2}' /etc/passwd
```

### ast-grep - Code Transforms (PREFERRED)

**When to use:** Code patterns, structural transforms, multi-file code changes

```bash
# Direct in-place transform (preferred)
ast-grep -p 'old($ARGS)' -r 'new($ARGS)' -U

# Preview before apply
ast-grep -p 'console.log($MSG)' -r 'logger.info($MSG)' -C 3
ast-grep -p 'console.log($MSG)' -r 'logger.info($MSG)' -U

# Multi-file with fd pipeline
fd -e ts -e tsx | xargs -I{} ast-grep -p 'old' -r 'new' {} -U

# JSON output + jq for complex filtering
ast-grep -p 'function $NAME($$$)' --json | jq -r '.[] | .file' | xargs -I{} ast-grep -p 'pattern' -r 'replacement' {} -U
```

### awk - Non-Code Text Transforms (fallback)

**When to use:** Comments, strings, config files, line-based text

```bash
# Line-specific replacement
awk 'NR==100 {gsub(/old/,"new")}1' file.txt > tmp && mv tmp file.txt

# Line range extraction
awk 'NR>=100 && NR<=200' file.txt

# Multiple non-code files
fd -e txt -e md | xargs -I{} sh -c 'awk "{gsub(/old/,\"new\")}1" "{}" > tmp && mv tmp "{}"'
```

### Combining Tools (Pipeline Power)

```bash
# ast-grep direct transform (PREFERRED - no pipeline needed)
ast-grep -p 'old($A)' -r 'new($A)' -U

# ast-grep with fd for scoped transforms
fd -e ts -e tsx src/components | xargs -I{} ast-grep -p 'old' -r 'new' {} -U

# ast-grep JSON + jq + ast-grep chain (find then transform)
ast-grep -p 'deprecated($ARGS)' --json | \
  jq -r '.[] | .file' | \
  sort -u | \
  xargs -I{} ast-grep -p 'deprecated($ARGS)' -r 'replacement($ARGS)' {} -U

# Filtered by file content with rg + ast-grep
rg -l "TODO: migrate" | xargs -I{} ast-grep -p 'oldAPI($A)' -r 'newAPI($A)' {} -U

# fd + rg + awk (discovery pipeline)
fd -e ts | rg -l "pattern" | awk '{print "Processing:", $0}'

# Complex filtering pipeline
rg "TODO" -n | \
  awk -F: '{print $1, $2}' | \
  while read file line; do
    context=$(awk -v l="$line" 'NR>=l-2 && NR<=l+2' "$file")
    echo "📋 Clipboard entry: $file:$line"
  done
```

---

## Precision Techniques

### Always Preview Before Applying

```bash
# ✓ Good: Preview with context
ast-grep -p 'old' -r 'new' -C 3
# Review output, verify correctness
ast-grep -p 'old' -r 'new' -U

# ✓ Good: Test on single file first
ast-grep -p 'pattern' single_file.ts -C 3
# Verify, then apply to all
ast-grep -p 'pattern' -U

# ✓ Good: Check ripgrep results
rg "pattern" --context 2
# Verify locations, then transform
```

### Extract Minimal Context

```bash
# ❌ Not precise: Read entire 1000-line file
Read(large_file.ts)

# ✓ Precise: Read 10 lines around target
Read(large_file.ts, offset=495, limit=10)

# ❌ Not precise: Load entire directory
for file in $(find . -name "*.ts"); do
  Read($file)
done

# ✓ Precise: Target specific files and ranges
ast-grep -p 'pattern' --json | jq -r '.matches[] | "\(.file):\(.range.start.line)"'
```

### Surgical Application

```bash
# ❌ Not surgical: Rewrite entire file
entire_content=$(cat file.ts | sed 's/old/new/')
Write(file.ts, $entire_content)

# ✓ Surgical: Edit specific location
ast-grep -p 'old' -r 'new' -U
# or
Edit(file.ts, line=100, content="new content")

# ❌ Not surgical: Process all files blindly
find . -name "*.ts" | xargs sed -i 's/old/new/'

# ✓ Surgical: Target exact matches
ast-grep -p 'specific_pattern_with_context' -r 'replacement' -U
```

### Verification (When Needed)

```bash
# After applying changes, verify if critical
ast-grep -p 'new_pattern' -C 2  # Confirm new pattern exists

# Re-read changed section only
Read(file.ts, offset=100, limit=5)

# Run syntax check
tsc --noEmit file.ts
# or
eslint file.ts
```

---

## Common Scenarios

### Scenario A: Update Imports Across 20 Files

```bash
# 📋 ast-grep direct (PREFERRED for imports)
ast-grep -p 'import { $X } from "old-library"' -r 'import { $X } from "new-library"' -U

# 📋 Or with fd scoping to specific directories
fd -e ts -e tsx src/components | xargs -I{} ast-grep -p 'import { $X } from "old-library"' -r 'import { $X } from "new-library"' {} -U

# 📋 Preview before applying (recommended)
ast-grep -p 'import { $X } from "old-library"' \
         -r 'import { $X } from "new-library"' \
         -C 2

# 📋 Build clipboard for tracking
fd -e ts -e tsx | rg -l "old-library" > /tmp/clipboard_files.txt
```

### Scenario B: Add Parameter to Function + Update Call Sites

```bash
# 📋 Clipboard entry 1: Update function definition
ast-grep -p 'function processData($A, $B) { $$$BODY }' \
         -r 'function processData($A, $B, newParam: string) { $$$BODY }' \
         -C 3
# Preview, then apply
ast-grep -p 'function processData($A, $B) { $$$BODY }' \
         -r 'function processData($A, $B, newParam: string) { $$$BODY }' \
         -U

# 📋 Clipboard entry 2: Update all call sites
ast-grep -p 'processData($A, $B)' \
         -r 'processData($A, $B, "default")' \
         -C 2
# Preview, then apply
ast-grep -p 'processData($A, $B)' \
         -r 'processData($A, $B, "default")' \
         -U
```

### Scenario C: Complex Multi-Step with awk + ast-grep

```bash
# For code patterns, use ast-grep (PREFERRED)
ast-grep -p 'refactor($ARGS)' -r 'refactored($ARGS)' -U

# For code comments with TODO, use rg to find files then awk for text
# (ast-grep doesn't handle comment text well)
rg -l "TODO: refactor" | xargs -I{} sh -c 'awk "{gsub(/TODO: refactor/,\"DONE: refactored\")}1" "{}" > tmp && mv tmp "{}"'

# 📋 Step-by-step approach with tracking
rg -n "TODO: refactor" > /tmp/clipboard_todos.txt

# 📋 Process each clipboard entry
awk -F: '{print $1, $2}' /tmp/clipboard_todos.txt | while read file line; do
  echo "📋 Processing: $file:$line"

  # Copy context around TODO
  context=$(awk -v l="$line" 'NR>=l-2 && NR<=l+2' "$file")
  echo "Context: $context"

  # Paste transformation (mark as DONE) - line-specific awk
  awk -v l="$line" 'NR==l {gsub(/TODO: refactor/,"DONE: refactored")}1' "$file" > tmp && mv tmp "$file"
done
```

### Scenario D: Parallel Multi-File Updates

```bash
# 📋 Define clipboard operations
update_imports() {
  # ast-grep for imports (PREFERRED)
  ast-grep -p 'import { Component } from "react"' \
           -r 'import { Component } from "preact"' \
           -U
  echo "✓ Updated imports"
}

update_functions() {
  # ast-grep for function renaming
  ast-grep -p 'function old$NAME($ARGS)' \
           -r 'function new$NAME($ARGS)' \
           -U
  echo "✓ Updated functions"
}

update_vars() {
  # ast-grep for var declarations (PREFERRED - AST-aware)
  ast-grep -p 'var $NAME = $INIT' -r 'const $NAME = $INIT' -U
  echo "✓ Updated vars"
}

# 📋 Execute all clipboard entries in parallel
update_imports &
update_functions &
update_vars &
wait

echo "📋 All clipboard operations complete"
```

### Scenario E: Conditional Updates with awk

```bash
# 📋 Find files needing update
fd -e ts "component" > /tmp/clipboard_components.txt

# 📋 Process each with conditional logic
cat /tmp/clipboard_components.txt | while read file; do
  # Check if file needs update
  if rg -q "oldPattern" "$file"; then
    echo "📋 Clipboard: $file needs update"

    # Copy relevant section
    section=$(awk '/class.*Component/,/^}/' "$file")

    # Paste transformation
    awk '
      /class.*Component/ { in_class=1 }
      in_class && /oldPattern/ { gsub(/oldPattern/, "newPattern") }
      /^}/ && in_class { in_class=0 }
      {print}
    ' "$file" > /tmp/tmp_file && mv /tmp/tmp_file "$file"
  fi
done
```

### Scenario F: Extract-Transform-Load Pattern

```bash
# 📋 Extract: Build clipboard from multiple sources
echo "📋 Extracting data..."
ast-grep -p 'interface $NAME { $$$ }' --json > /tmp/interfaces.json
rg "type.*=" --json > /tmp/types.json

# 📋 Transform: Process clipboard data
echo "📋 Transforming..."
jq -s '.[0].matches + .[1].matches' /tmp/interfaces.json /tmp/types.json | \
  jq 'map({file: .file, line: .range.start.line, text: .text})' > /tmp/clipboard.json

# 📋 Load: Apply transformations with ast-grep (PREFERRED)
echo "📋 Applying changes..."
jq -r '.[] | .file' /tmp/clipboard.json | sort -u | xargs -I{} ast-grep -p 'old($A)' -r 'new($A)' {} -U

# Alternative: Line-specific transforms with awk
jq -r '.[] | "\(.file):\(.line)"' /tmp/clipboard.json | while read location; do
  file=$(echo $location | cut -d: -f1)
  line=$(echo $location | cut -d: -f2)

  # Apply line-specific transformation with awk
  awk -v l="$line" 'NR==l {gsub(/old/,"new")}1' "$file" > tmp && mv tmp "$file"
done
```

---

## Guidelines (Suggestions, Not Rules)

### Prefer (When It Makes Sense)

**Locate before reading:**
- Find exact locations first with ast-grep/rg
- Then extract minimal context
- Avoids reading unnecessary content

**Preview before applying:**
- Always use `-C` with ast-grep to see context
- Check ripgrep results with `--context`
- Verify transformations on single file first

**Extract minimal context:**
- Use `Read(file, offset, limit)` for line ranges
- Use `ast-grep -C N` for minimal code context
- Use `rg -A N -B N` for text context

**Surgical edits over full rewrites:**
- Edit specific lines/sections only
- Use ast-grep -U for AST transformations (PREFERRED)
- Use awk with line conditions for text-only transforms
- Avoid rewriting entire files

**Combine tools when it improves precision:**
- ast-grep for code transforms (PREFERRED)
- rg for discovery, awk for text extraction, ast-grep for code application
- fd for files, rg for lines, ast-grep for code structure

### Remember

**Precision > Speed**
- Get the change right first
- Verify before applying
- Test on small subset if unsure

**Preview > Hope**
- Always check what will change
- Use -C flags for context
- Dry-run when possible

**Surgical > Wholesale**
- Edit only what needs changing
- Target specific locations
- Preserve surrounding code

**Flexible > Dogmatic**
- Use the right tool for the job
- Combine tools when helpful
- Adapt patterns to the situation

---

## Tool Combination Examples

### Example 1: ast-grep find + ast-grep transform (PREFERRED)

```bash
# ast-grep chain (find then transform) - PREFERRED
ast-grep -p 'function $NAME($ARGS) { $$$ }' --json | \
  jq -r '.[] | .file' | \
  sort -u | \
  xargs -I{} ast-grep -p 'old_complex_pattern($A)' -r 'new_complex_pattern($A)' {} -U

# Or direct ast-grep if pattern is consistent
ast-grep -p 'old_complex_pattern($A)' -r 'new_complex_pattern($A)' -U

# For non-code text transforms, use awk with line numbers
ast-grep -p 'function $NAME($ARGS) { $$$ }' --json | \
  jq -r '.[] | "\(.file):\(.range.start.line)"' | \
  while read location; do
    file=$(echo $location | cut -d: -f1)
    line=$(echo $location | cut -d: -f2)
    awk -v l="$line" 'NR==l {gsub(/old_text/,"new_text")}1' "$file" > tmp && mv tmp "$file"
  done
```

### Example 2: rg + awk + ast-grep pipeline

```bash
# Find candidates with ripgrep
rg -l "Pattern" src/ | \
  # Filter with awk logic
  awk '{if (system("test -s " $0) == 0) print}' | \
  # Transform with ast-grep
  xargs -I {} ast-grep -p 'Pattern' -r 'NewPattern' {} -U
```

### Example 3: fd + rg + ast-grep multi-stage

```bash
# Stage 1: Discover (fd)
files=$(fd -e ts -e tsx "component")

# Stage 2: Filter (rg)
candidates=$(echo "$files" | xargs rg -l "needsUpdate")

# Stage 3: Transform with ast-grep (PREFERRED - multiple transforms)
echo "$candidates" | xargs -I{} sh -c '
  ast-grep -p "oldImport" -r "newImport" {} -U
  ast-grep -p "oldVar" -r "newVar" {} -U
'

# Or parallel ast-grep transforms
fd -e ts -e tsx | rg -l "needsUpdate" | xargs -I{} ast-grep -p 'oldImport' -r 'newImport' {} -U
fd -e ts -e tsx | rg -l "needsUpdate" | xargs -I{} ast-grep -p 'oldVar' -r 'newVar' {} -U
```

### Example 4: Clipboard pattern with mixed tools

```bash
# 📋 Build clipboard with ast-grep
ast-grep -p 'class $NAME { $$$ }' --json > /tmp/clipboard_classes.json

# 📋 Enhance clipboard with rg
rg "TODO" --json > /tmp/clipboard_todos.json

# 📋 Process combined clipboard
jq -s 'map(.matches) | flatten' /tmp/clipboard_*.json | \
  jq 'group_by(.file)' | \
  jq -r '.[] | "\(.[0].file):\(map(.range.start.line) | join(","))"' | \
  while read entry; do
    file=$(echo $entry | cut -d: -f1)
    lines=$(echo $entry | cut -d: -f2)

    echo "📋 Processing $file at lines $lines"
    # Apply appropriate tool based on context
  done
```

---

## Quick Reference

### Find Patterns

```bash
ast-grep -p 'code_pattern'          # Code structure
rg -n "text_pattern"                 # Text with line numbers
fd -e ext "name_pattern"            # Files by extension
awk '/pattern/ {print NR}' file     # Line numbers
```

### Copy Context

```bash
Read(file, offset=N, limit=M)       # Specific line range
ast-grep -p 'pattern' -C 3          # 3 lines code context
rg "pattern" -A 2 -B 2              # 2 lines text context
awk 'NR>=N && NR<=M' file           # Line range extraction
```

### Paste Changes

```bash
ast-grep -p 'old($A)' -r 'new($A)' -U                   # Code transform (PREFERRED)
fd -e ts | xargs -I{} ast-grep -p 'old' -r 'new' {} -U  # Scoped code transform
Edit(file, line=N, content="...")                        # Specific line edit
awk '{gsub(/old/,"new")}1' file > tmp && mv tmp file    # Text-only fallback
```

### Clipboard Operations

```bash
# Multi-location clipboard
locations=("file1:10" "file2:20")
for loc in "${locations[@]}"; do
  # process each clipboard entry
done

# Parallel clipboard
task1 & task2 & task3 & wait

# Staged clipboard
stage1; then stage2; then stage3
```

### Verify Changes (Advisory)

```bash
difft --exit-code original modified                # Exit 0=unchanged, 1=changed
difft --display inline original modified           # Human-readable semantic diff
DFT_UNSTABLE=yes difft --display json A B | jq '.chunks | length'  # Chunk count
```

---

## Post-Transform Verification

Post-transform verification uses difftastic for semantic diff analysis. This is **advisory** (non-blocking) - warnings prompt review but don't halt execution.

### Verification Workflow

```
ast-grep TRANSFORM -> difft VERIFY (advisory) -> WARN if threshold exceeded
```

### Verification Commands

```bash
# After transform, show semantic diff for review
ast-grep -p 'old($A)' -r 'new($A)' "$file" -U

# Verify changes with difftastic (advisory)
difft --display inline "$original" "$file"

# For automated checking (warn only)
chunks=$(DFT_UNSTABLE=yes difft --display json "$original" "$file" | jq '.chunks | length // 0')
[ "$chunks" -gt 15 ] && echo "WARNING: $chunks change chunks detected - review recommended"
```

### Warning Thresholds (Advisory)

| Scope | Warn Threshold | Purpose |
|-------|----------------|---------|
| MICRO (<500 LOC) | 5 | Flag unexpected changes |
| SMALL (500-2K LOC) | 15 | Prompt review |
| MEDIUM+ (>2K LOC) | 50 | Strongly recommend review |

### Verification Pattern

```bash
# Full verification flow
original=$(mktemp)
cp "$file" "$original"

# Transform
ast-grep -p 'oldPattern($ARGS)' -r 'newPattern($ARGS)' "$file" -U

# Verify (advisory)
difft --display inline "$original" "$file"
chunks=$(DFT_UNSTABLE=yes difft --display json "$original" "$file" | jq '.chunks | length // 0')
[ "$chunks" -gt 15 ] && echo "WARNING: Large change scope ($chunks chunks) - review recommended"

# Cleanup
rm "$original"
```

---

### Wave-Based Execution

```
Wave 1 (parallel): fd, tokei, rg (discovery)
Wave 2 (parallel): ast-grep transforms (independent files)
Wave 3 (sequential): Verification (tests, typecheck, difft)
```

### Scope-Driven Strategy

Run tokei before editing to select appropriate strategy:

```bash
LOC=$(tokei "$target" --output json | jq '.Total.code // 0')
```

| Scope | LOC | Strategy | Tools |
|-------|-----|----------|-------|
| MICRO | <500 | Direct | MCP or CLI |
| SMALL | 500-2K | Progressive | MCP preferred |
| MEDIUM | 2K-10K | Staged batching | CLI + batching |
| LARGE | 10K-50K | Multi-phase | CLI + parallel |
| MASSIVE | >50K | Decomposed | Subsystem isolation |

---

**Philosophy:** These are patterns and suggestions, not mandatory rules. Use judgment to choose the best approach for each situation. Focus on precision and correctness first; efficiency follows naturally from surgical editing.
