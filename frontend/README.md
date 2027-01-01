# Frontend

Next.js 16 (App Router) + React 19 + TypeScript + Tailwind CSS 4.

See [../docs/development/README.md](../docs/development/README.md) for the full runbook. The short
version:

```bash
npm install
npm run dev          # http://localhost:3000
npm run typecheck
npm run lint
npm run format:check
npm run build
```

The backend must be reachable at `API_INTERNAL_URL` (default `http://localhost:8080`). Start it
with `docker compose up` from the repository root.

## Conventions

- Server Components by default. Client Components only where interaction or a browser API needs one.
- `/api/*` is proxied to the Go backend by `src/app/api/[...path]/route.ts`, which resolves the
  upstream address per request. Do not replace it with a `rewrites()` entry: standalone builds bake
  rewrite destinations in at build time.
- `cacheComponents` is enabled, so uncached data access belongs inside a `<Suspense>` boundary.
- Strict TypeScript. `any` needs a stated reason.
