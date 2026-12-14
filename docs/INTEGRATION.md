# Integration

The module has two modes.

## Standalone

Run the Go server and open `/`.

## Embedded

A host platform creates a session:

POST /api/v1/sessions

```json
{
  "user_id": "host-user-42",
  "external_ref": "host-flow-991",
  "trainer_id": "silk",
  "mode": "embedded",
  "locale": "ru"
}
```

The host can then use:

- GET `/api/v1/sessions/{id}/task`
- POST `/api/v1/sessions/{id}/respond`
- GET `/api/v1/sessions/{id}/progress`
- GET `/api/v1/sessions/{id}/metrics`
- GET `/api/v1/sessions/{id}/events`

Production deployment should replace the in-memory repository with PostgreSQL and add a signed launch token/JWT.

## Why metrics are separate from events

Events are the audit trail.

Metrics are derived observations optimized for analysis.

This allows the metric model to evolve without destroying the original event history.
