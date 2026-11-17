---
name: browser-verify-static-ui
description: 'Use when proving vanilla-JS behavior in a static no-framework site after edits or subagent HTML rebuilds. Verifies the DOM contract and settled render states via browser evaluate calls. Not for terminal TUI recording. Use tui-gif-pr-preview.'
---

# Verify a static site in the browser

After editing or subagent-rebuilding a static site's HTML/CSS/JS, the JS DOM contract and page rendering need proof. An eyeball pass is slower and unreliable.

## Procedure

1. Open the page once before running anything, because `run` never creates a tab.
   ```js
   // browser open name:"port" url:"file:///abs/path/index.html"
   ```
2. Run feature checks inside `tab.evaluate`, because `browser run` code executes in Node scope, not the page.
   ```js
   const r = await tab.evaluate(() => {
     const tb = document.getElementById('themeToggle');
     tb.click();
     const dark = document.body.classList.contains('dark-mode');
     tb.click();
     return { dark, cards: document.querySelectorAll('.card').length };
   });
   ```
   `page`, `tab`, `browser`, `display`, and `assert` are in scope. `document` and `window` are not, so a bare `document.querySelector(...)` throws `document is not defined`.
3. Settle before reading computed styles or class state. CSS transitions and `html { scroll-behavior: smooth }` make a synchronous read after `.click()` or `scrollTo` catch the start of the animation. That old value is a false negative.
   ```js
   const border = await tab.evaluate(async () => {
     const c = document.querySelector('.card'); c.click();
     await new Promise(r => setTimeout(r, 350));
     return getComputedStyle(c).borderColor;
   });
   ```
   A symptom of the missing settle is an `active-card` border that reads as the base `--line` color instead of `--accent` right after click.
4. Prove scroll-triggered UI by shrinking the viewport so content overflows, then allowing the smooth scroll to fire before asserting.
   ```js
   await page.setViewport({ width: 1100, height: 560 });
   ```
5. Prove responsiveness with the overflow check.
   ```js
   await page.setViewport({ width: 375, height: 720 });
   const overflow = await tab.evaluate(() => document.documentElement.scrollWidth > window.innerWidth + 1);
   ```
6. Verify subagent-written files for mid-run truncation through cheap presence checks.
   ```js
   const ok = await tab.evaluate(() => document.documentElement.outerHTML.trim().endsWith('</html>'));
   ```
   Check presence of `header nav`/`main`/`footer`, expected element counts, and hook ids (`themeToggle` text-only with `children.length===0`, `toTop`). Check zero pre-applied state classes and no leftover placeholder comments such as `innerHTML.includes('<!-- ... -->')`.
7. Open with `file:///abs/path/page.html` when only JS behavior matters. Spin up `python3 -m http.server` only if a resource needs network or CORS that `file://` blocks.
8. Close tabs when done with `browser close`. The tab can die between long gaps, so reopen if `run` reports `Tab not alive`.

## Verify

The checks above return the expected element counts, the settled border color equals the accent value, and the overflow probe reports no horizontal overflow.
