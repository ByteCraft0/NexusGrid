# NexusGrid Web Frontend (`web/`)

React 19 + TypeScript (strict) + Vite operational dashboard and public landing page for NexusGrid.

## Development

Start the Go controller and Go gateway (`cmd/gateway`) on `127.0.0.1:8080`, then run Vite dev server (proxies `/api` to `127.0.0.1:8080`):

```bash
cd web
npm install
npm run dev
```

## Production Build & Gateway Serving

```bash
cd web
npm run typecheck
npm run lint
npm test
npm run build
```

Serve `web/dist` directly from `cmd/gateway --static-dir web/dist`. All fonts (`Space Grotesk`, `Geist`, `Geist Mono`, `Instrument Serif`) are bundled locally via `@fontsource/*` with zero external CDN dependencies, compatible with the gateway's strict `Content-Security-Policy`.
