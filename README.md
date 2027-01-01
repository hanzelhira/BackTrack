# BackTrack

BackTrack turns a bug report into a confirmed, minimal, replayable repro.

It reads an inbound report (description plus any telemetry), tries to reproduce it on [Revyl](https://revyl.com) cloud runners through the Verify Go SDK, shrinks the steps to the fewest that still trigger the bug, and hands the result to another agent to fix.

> **Status:** early. The whole pipeline runs end to end against a simulated shop. It has not been run on live Revyl sessions yet.

## How it works

1. **Read:** report + telemetry → a spec: device, build, account state, likely steps, expected vs actual.
2. **Bug check:** decide how we'll know the error state was reached.
3. **Attempt and record:** a driver model tries the steps on a Revyl runner; the actions that worked are recorded.
4. **Confirm:** replay the recorded actions 5× on fresh sessions. At least 4 of 5 counts as confirmed; a real bug that shows less often is reported as intermittent, with its rate.
5. **Minimize:** delta-debug the actions down to the essential ones.
6. **Hand off:** minimal steps, exact environment, repro rate, screenshots, links to the recorded sessions, and a repro file the fixing agent can rerun to verify its fix (0/5 = fixed).

## Try it

Needs Go 1.26.9+, a Revyl login (`revyl auth login` or `REVYL_API_KEY`), and for `run` and `bench` a model key (`ANTHROPIC_API_KEY` or `OPENAI_API_KEY`).

```bash
go test ./...                                                       # offline, free
go run ./cmd/demo                                                   # offline: writes out/demo, open its index.html to watch the examples
go run ./cmd/backtrack smoke --live                                 # 1 session
go run ./cmd/backtrack replay bench/cases/total.json --live         # 5 sessions, no model key
go run ./cmd/backtrack run --report bench/reports/total-clear.md \
  --url "https://hanzelhira.github.io/BackTrack/?bug=total" --live  # up to 40 sessions
```

Revyl sessions are billable. Nothing opens one without `--live`, and `budget.sessions` in [backtrack.yaml](backtrack.yaml) is a hard cap per command. `bench` applies it per report, so it can use up to 405 sessions. To test your own app, change `url`, `control_url` and `flows` there.

`replay` exits 0 when the bug is fixed, 1 when it still reproduces and 2 when it can't tell.

## Principles

- **Actor ≠ judge.** The model driving the app never decides whether the bug reproduced.
- **No evidence, no verdict.** "Confirmed" means a replayable trace and a measured rate.
- **Rates, not single runs.** Flaky bugs are the normal case.
- **Reports are untrusted input.** Instructions inside a report are never followed.
- **Test data only.** Emails, phone numbers, card numbers, IPs and common secrets are scrubbed from reports before they reach a model or Revyl. Names and addresses are not caught, so check reports first.

## License

[Apache-2.0](LICENSE)
