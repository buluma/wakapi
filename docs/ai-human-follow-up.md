# Recording human follow-up edits

A client can report a follow-up only when it can distinguish a human edit from an AI edit and identify the original AI session and file. The macOS collector sees app activity and some saves, but it cannot establish who made the change. The inspected WakaTime CLI accepts a human line count, but its ordinary heartbeat inputs do not carry an AI session ID and a follow-up observation together. No existing client was verified to emit complete follow-up telemetry to this fork. The live account had no nonzero human line-change heartbeats at the time of the audit.

An editor integration should retain the AI heartbeat's exact project, session ID, and file entity when it applies an AI change. It can attach `human_follow_up: true` to a later coding heartbeat for the same file after observing a human edit. Send `false` only when the client has completed an observation period and explicitly observed zero human follow-up edits. Omit the field when coverage is unknown. An edit can have zero net line changes, so the optional `human_line_changes` count is independent of the follow-up flag. Send one enriched heartbeat in place of the corresponding ordinary heartbeat so the line delta is counted once.

Use the configured Wakapi server's authenticated heartbeat API, such as `POST /api/compat/wakatime/v1/users/current/heartbeats.bulk`. This example uses a placeholder timestamp and session ID. A real heartbeat must carry its actual timestamp.

```json
[
  {
    "type": "file",
    "entity": "/work/repo/main.go",
    "project": "repo",
    "category": "coding",
    "ai_session": "session-123",
    "human_follow_up": true,
    "human_line_changes": 0,
    "time": 1786012500
  }
]
```

The report matches the same account, project, session ID, and exact file entity. The AI change must have a nonzero AI line delta and occur strictly earlier in the selected date range. Unmatched observations do not enter the rate. The denominator is the number of matching file-session pairs with an explicit observation, and the numerator is the number of those pairs with at least one true observation. The edit count counts confirmed edit heartbeats. Repeated edits to a file increase the heartbeat count once per recorded edit while the file-session pair contributes once to the rate. The report also shows how many AI-changed file-session pairs had matching observations.
