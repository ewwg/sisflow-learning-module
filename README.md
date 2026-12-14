# SisFlow Learning Module v2

Reusable learning service for standalone use and embedding into another platform.

## What is new in v2

- persistent-storage target schema for PostgreSQL
- explicit metrics model
- metrics engine
- `/metrics` and `/events` APIs
- raw event / metric separation
- trainer content remains versioned and external to Go logic
- host-platform integration contract
- observed-learning metrics are deliberately neutral

## Run

```bash
go run ./cmd/server
```

Open:

http://localhost:8080

## API

See `docs/INTEGRATION.md`.

## Metrics

See `docs/METRICS.md`.

## Architecture

Host Platform
    |
    | REST / signed launch token
    v
Learning Module
    |
    +-- Session Engine
    +-- Trainer Runtime
    +-- Evaluation Engine
    +-- Remediation Engine
    +-- Metrics Engine
    +-- Event Store
    |
    +-- versioned content packages

The current local repository is memory-backed for easy development.
The SQL migration defines the production persistence target.
