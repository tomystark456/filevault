# Git Flow

**Authors:** dyelubay, bsandykb

## Branches

| Branch | Purpose |
|--------|---------|
| `main` | Production-ready releases |
| `develop` | Integration branch for features |
| `feature/*` | Individual feature development |
| `release/*` | Release stabilization |
| `hotfix/*` | Urgent production fixes |

## Workflow

1. Branch from `develop`: `git checkout -b feature/my-feature develop`
2. Commit with conventional messages
3. Open PR to `develop`
4. After review, merge via PR
5. For releases: branch `release/x.y.z` from `develop`, test, merge to `main` and `develop`
6. Tag releases: `git tag -a v0.1.0 -m "Initial release"`

## Versioning

Semantic versioning: `MAJOR.MINOR.PATCH`

- **MAJOR** — breaking API changes
- **MINOR** — new features, backward compatible
- **PATCH** — bug fixes

## Hotfixes

1. Branch from `main`: `git checkout -b hotfix/critical-fix main`
2. Fix, test, merge to both `main` and `develop`
3. Tag patch release
