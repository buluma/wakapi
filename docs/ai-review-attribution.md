# Reporting a review of an AI session

Wakapi counts a code review toward an AI session when a client sends a `code reviewing` heartbeat with the exact `project` and `ai_session` values of an `ai coding` heartbeat for the same account. An editor or agent with access to the original session ID can send the event after the user explicitly records the review. An app that sees the review context but lacks the session ID needs the user to choose which session they reviewed.

Send the event to the configured Wakapi server through the existing authenticated heartbeat API, such as `POST /api/compat/wakatime/v1/users/current/heartbeats.bulk`. This example uses a placeholder Unix timestamp and session ID. Clients must send the actual review timestamp and copy the original project and session ID exactly, including any spaces in those identifiers.

```json
[
  {
    "category": "code reviewing",
    "entity": "main.go",
    "type": "file",
    "project": "repo",
    "ai_session": "session-123",
    "time": 1786012500
  }
]
```

The existing macOS collector emits review heartbeats based on GitHub Desktop activity and pull-request URLs. It cannot identify the AI session being reviewed from those signals. The inspected WakaTime CLI accepts the review category, but its regular heartbeat flags and `--extra-heartbeats` parser do not provide an `ai_session` input. A client that has the original ID can use the authenticated heartbeat API directly. Automatic review heartbeats still contribute to review time and coverage counts.

The AI page evaluates both sides of the match within the selected dates in the account timezone. Its denominator is the number of distinct project and session ID pairs on `ai coding` heartbeats from that range. Repeated reviews of the same pair count as one reviewed session. Review heartbeats with missing or unmatched references are unattributed in that range. Link coverage is linked review heartbeats divided by all review heartbeats. The review rate is shown once there is at least one linked review and describes recorded attribution only.
