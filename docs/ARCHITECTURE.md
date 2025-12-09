# Architecture

**Authors:** dyelubay, bsandykb

## System Design

FileVault follows a microservices architecture with six backend services communicating via gRPC, fronted by an HTTP API gateway.

```mermaid
graph TD
    FE[Frontend] -->|REST + JWT| GW[API Gateway]
    GW --> AUTH[auth-service]
    GW --> FILE[file-service]
    GW --> VER[version-service]
    GW --> TEAM[team-service]
    GW --> CONF[conflict-service]
    GW --> AUDIT[audit-service]
    AUTH --> DB[(PostgreSQL)]
    FILE --> DB
    VER --> DB
    TEAM --> DB
    CONF --> DB
    AUDIT --> DB
```

## Data Model

- **users** — authentication credentials
- **blobs** — content-addressed file storage (`BYTEA`, deduplicated by SHA-256 hash)
- **files** — file metadata with current version pointer
- **file_versions** — immutable version history
- **permissions** — fine-grained access control (read/edit/admin)
- **teams / team_members** — team collaboration
- **audit_logs** — immutable action log

## Concurrency

Optimistic concurrency control via `expected_version` on uploads. The conflict-service detects mismatches and can suggest text merges.

## Security

- bcrypt password hashing
- JWT authentication (HS256)
- Role-based access control on file operations
- Optional TLS for gRPC and HTTP (self-signed certs via `make certs`)

## Deployment

Docker Compose orchestrates PostgreSQL and all services. CI runs on GitHub Actions with unit and integration tests.
