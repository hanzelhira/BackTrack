# Learnings

## Step 0: Ground truth

- A repro tool is only measurable against bugs whose answer is known in advance. `bench/bugs.yaml` is that answer key: steps, expected, actual, rate.
- Bugs are switched on by `?bug=`, so one deployed URL serves normal and buggy versions. The no-param page is the "known good" control later on.
- Three bug kinds on purpose: `banner` (visible error, easy to judge), `total` (wrong number, needs a specific check), `race` (30%, one run proves nothing, so we need rates).
- Revyl can't reach localhost, so the shop is a static page deployed to GitHub Pages by `.github/workflows/pages.yml`.
- Buttons have unique visible labels ("Add Mug to cart") so `target` descriptions in replays stay unambiguous.
