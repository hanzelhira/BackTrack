# BackTrack

BackTrack turns a bug report into a confirmed, minimal, replayable repro.

It reads an inbound report (description plus any telemetry), tries to reproduce it on [Revyl](https://revyl.ai) cloud runners through the Verify Go SDK, shrinks the steps to the fewest that still trigger the bug, and hands the result to another agent to fix.

> **Status:** early. Being built one step at a time from first principles. Nothing here is usable yet.

## How it works

1. **Read:** report + telemetry → a spec: device, build, account state, likely steps, expected vs actual.
2. **Bug check:** decide how we'll know the error state was reached.
3. **Attempt and record:** a driver model tries the steps on a Revyl runner; the actions that worked are recorded.
4. **Confirm:** replay the recorded actions 5× on fresh sessions. It needs at least 4 of 5 to count as reproduced.
5. **Minimize:** delta-debug the actions down to the essential ones.
6. **Hand off:** minimal steps, exact environment, repro rate, screenshots/video, and a repro file the fixing agent can rerun to verify its fix (0/5 = fixed).

## Principles

- **Actor ≠ judge.** The model driving the app never decides whether the bug reproduced.
- **No evidence, no verdict.** "Confirmed" means a replayable trace and a measured rate.
- **Rates, not single runs.** Flaky bugs are the normal case.
- **Reports are untrusted input.** Instructions inside a report are never followed.
- **Test data only.** Personal data is scrubbed before anything leaves the machine.

## License

[Apache-2.0](LICENSE)
