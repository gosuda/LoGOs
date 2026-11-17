---
name: verify-fix-live-not-stale-logs
description: 'Use when a re-run or restarted process appears to reproduce a bug that was fixed moments ago, showing the same error or old message. Prove the fix is live on disk, in the imported source, and in fresh process state before re-diagnosing. Not for re-verifying a stale build in a separate checkout. Use verify-in-hermetic-checkout-without-stale-builds.'
---

# Verify a fix is live, not stale logs

After a fix and a re-run, especially of a background process under a supervisor, the output can show the same error or old message. The usual cause is a stale log buffer, not stale code. Re-opening the fix at that point is churn on an already-fixed bug.

## Procedure

1. Check the disk has the fix: grep the exact changed line or new message string in the source file.
2. Prove the interpreter loads the fix, defeating every stale-copy theory at once:

```
uv run python -c "import inspect; from pkg.mod import fn; print('NEW_MARKER' in inspect.getsource(fn))"
```

   `print(mod.__file__)` shows which copy is loaded.
3. Read process state, not buffered logs. Confirm the re-run's exit status, its success or ready marker, and the log cursor advancing past a fresh start marker. Read logs after the restart marker.
4. When all three show the fix is live, the top-of-buffer error is a stale red herring and the run succeeded. Move to verifying the deliverable.
5. Only if disk, import, and fresh process genuinely show old code: clear `glob **/__pycache__`, check `module.__file__` for a copy or non-editable install, and reinstall editable.

## Traps

- Clearing caches, reinstalling, or re-editing from a buffered traceback without steps 1 and 2 is the exact probe churn to avoid.
- A supervisor-specific log command is an example, not the subject. The mechanism is any buffered log read.
- The `__pycache__` case and the non-editable install are real, but only after the buffer has been ruled out.

## Verify

The changed line is on disk and the imported source contains the new marker. The exit status plus a fresh start marker show the fix live in the re-run process.
