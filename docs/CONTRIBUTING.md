# Contributing to FileVault

**Authors:** dyelubay, bsandykb

## Getting Started

1. Fork the repository
2. Create a feature branch from `develop`
3. Make your changes
4. Run tests: `make test`
5. Open a pull request to `develop`

## Commit Messages

Use [Conventional Commits](https://www.conventionalcommits.org/):

```
feat(file-service): add deduplication on upload
fix(gateway): handle missing auth header
docs: update API endpoint table
```

## Code Style

- Go: follow standard `gofmt` formatting, use early returns
- Frontend: Tailwind classes, `handle` prefix for event handlers, accessibility attributes
- All new service files include author header: `dyelubay, bsandykb`

## Pull Requests

- Describe what changed and why
- Reference related issues if applicable
- Ensure CI passes before requesting review
