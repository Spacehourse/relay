## What

<!-- One or two sentences: what does this change do? -->

## Why

<!-- Link the issue, or explain the problem being solved. -->

## How to verify

```powershell
.\scripts\verify.ps1
.\scripts\run.ps1
.\scripts\smoke.ps1
```

## Checklist

- [ ] `.\scripts\verify.ps1` passes locally
- [ ] Tests cover the new behaviour (including the failure path)
- [ ] No new lint findings from `golangci-lint`
- [ ] Docs / README updated if the API or config changed
- [ ] `.env.example` updated if a new environment variable was added
- [ ] Migrations are reversible and tested against a real database
