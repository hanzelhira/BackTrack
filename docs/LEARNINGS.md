# Learnings

## Step 0: Ground truth

- A repro tool is only measurable against bugs whose answer is known in advance. `bench/bugs.yaml` is that answer key: steps, expected, actual, rate.
- Bugs are switched on by `?bug=`, so one deployed URL serves normal and buggy versions. The no-param page is the "known good" control later on.
- Three bug kinds on purpose: `banner` (visible error, easy to judge), `total` (wrong number, needs a specific check), `race` (30%, one run proves nothing, so we need rates).
- Revyl can't reach localhost, so the shop is a static page deployed to GitHub Pages by `.github/workflows/pages.yml`.
- Buttons have unique visible labels ("Add Mug to cart") so `target` descriptions in replays stay unambiguous.

## Steps 1–22: the whole pipeline, offline

- **Session (1).** A session costs money until closed. The broker always closes it with a fresh context, because Ctrl-C has already cancelled the working one. It also caps total sessions.
- **Exact actions (2, 6).** `target` descriptions survive layout changes; coordinates don't. Verify refuses target URLs with a query, so we open the bare page and then load `?bug=...`.
- **Recorder (4, 5).** It wraps the model adapter, so it sees every tool call before the device does. That is also the right place to block unsafe actions. Verify's turn log says which calls worked, and the two are paired 1:1.
- **Divergence (7).** Before each action: is the screen similar (difference hash), and is the target there? The hash is only for the same build. A fixed build looks different, so there we check targets only.
- **Bug check (9).** Reached / primary / counter gives three outcomes. "Never got there" is inconclusive, not "no bug". Numbers are read with Extract and compared in code.
- **Controls (10).** A check that sees the bug on the start screen or the healthy build is too loose, however good its rate looks.
- **Rates (11).** 5/5 only proves about 57–100%. SPRT stops as soon as the evidence is enough: two hits mean real, about a dozen clean runs mean noise. The race bug can never pass 4/5, so it gets its own status, `intermittent`.
- **ddmin (16).** For a flaky bug, one clean run doesn't prove a cut removed the bug, so each cut is retried until a miss is unlikely (9 runs at 30%). That is why minimizing dominates the bill.
- **Verifying a fix (17).** 0/5 counts as fixed only if the replays reached the screen and saw it working. A diverged replay is "can't tell".
- **Injection (20).** Prompts ask the model to ignore instructions in reports, but code enforces it: unknown flows and destructive steps are dropped, and the recorder blocks leaving the app's origin.
