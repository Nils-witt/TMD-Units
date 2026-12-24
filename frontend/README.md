# tmd-units-ui

The units server's web UI: Vite, React 19, MUI, React Router, TanStack Query and MapLibre, in TypeScript.
`npm run build` writes it to `dist/`, which the Go server embeds (`embed.go`) and serves at `/`. Its tooling and
libraries are the TMD SPA's: the same `.oxlintrc.json`, `.prettierrc.json` and tsconfig settings, exact version pins,
vitest, react-router 8 and material-symbols. It is in English only.

## Scripts

Node 26, as in CI and the Docker build. Run `npm ci` once.

| Script                 | What it does                                                                |
| ---------------------- | --------------------------------------------------------------------------- |
| `npm run dev`          | Vite dev server; proxies the server's paths to `localhost:8080` (see below) |
| `npm run build`        | type-check (`tsc -b`) and build into `dist/`                                |
| `npm run lint`         | oxlint; warnings fail                                                       |
| `npm test`             | vitest, once                                                                |
| `npm run format`       | Prettier, writing                                                           |
| `npm run format:check` | Prettier, failing on unformatted files                                      |
| `npm run preview`      | serve the built `dist/`                                                     |

`dev` and `build` first run `scripts/subset-icon-font.mjs` (see Icons). `npm run dev` proxies `/api` (with the unit
event WebSocket), `/ui-config`, `/health` and `/ready` (`vite.config.ts`) to the server on port 8080. The OIDC client
needs the dev server's `/callback` and `/login` among its redirect URIs.

## Source layout

- `src/pages/` – one file per route (`XxxPage.tsx`); a page's own parts live in a sibling `xxx-page/` folder.
- `src/contexts/` – each React context (`XxxContext.ts`) next to its provider (`XxxProvider.tsx`).
- `src/hooks/` – all hooks: `useX()` accessors for the contexts and the data hooks (`useUnits()`, ...).
- `src/components/` – shared, page-independent UI.
- `src/api/` – `ApiClient`, the OIDC client (`oidc.ts`), query keys and API types (no React state).
- `src/auth/` – the route guards (`ProtectedRoute`, `AdminOnlyRoute`) and what counts as a session (`session.ts`).
- `src/lib/` – pure helpers, and the English labels for values of the API.

`@/` is an alias for `src/`.

## Conventions

- **Reading data:** one hook per resource (`src/hooks/use*.ts`), built on `useApiQuery` (`src/hooks/useApiQuery.ts`),
  which wraps TanStack Query. Every query key lives in `src/api/queryKeys.ts`. `useUnitEvents` keeps the cached units
  live from the unit event stream.
- **Talking to the server:** only through `ApiClient` (`src/api/ApiClient.ts`); it sends the access token, so
  components don't.
- **Signing in:** the UI signs in at the OpenID provider itself with oidc-client-ts (authorization code flow with
  PKCE), with the settings from `GET /ui-config`. The provider sends the browser back to `/callback`
  (`CallbackPage`). Without such a session it asks `GET /api/auth/me` for a client certificate, which signs the user in
  without a token (`useAuth().method === 'certificate'`); what the server refuses to certificates, managing tokens,
  shows `SsoRequiredNotice` instead.
- **Text:** English, written where it is shown. There is no i18n library; for a count, choose the singular with
  `n === 1`. Labels for values of the API are tables in `src/lib/` (`fmsStatusLabels`, `auditActionLabels`,
  `unitAttributeTypeLabels`, ...). Dates are shown in the browser's locale (`fmtDate`).
- **Icons:** `<SymbolIcon name="delete" fontSize="small" />` (`src/components/symbols/SymbolIcon.tsx`), a Material
  Symbols icon through MUI's `Icon`. `name` only takes the icons listed in `src/components/symbols/iconNames.ts`: add a
  new icon there first, under its Material Symbols name. Tactical symbols are drawn by `UnitSymbolIcon`.
- **Styling:** SCSS next to the component, using MUI's CSS variables (`var(--mui-palette-*)`).
- **Paths:** never write a route literally; use `ROUTES` from `src/routes.ts`.
- **Confirmations:** `useConfirm()` (`src/hooks/useConfirm.ts`), never `window.confirm/prompt/alert`.
- **Tests:** `*.test.ts(x)` next to the code, run by vitest in Node (no DOM). Components can be rendered with
  `react-dom/server`'s `renderToStaticMarkup`.
- **Checks before committing:** `npm run lint && npm run format:check && npm test && npm run build` (the pre-commit
  hook runs lint, Prettier, `tsc -b` and the tests).

## Icons

`scripts/subset-icon-font.mjs` is the SPA's font script, adapted to the embedded UIs. The material-symbols package's
variable font is 4 MB, and the SPA's subset, which keeps every icon, 330 kB. This one keeps only the icons in
`iconNames.ts` (a few kB), with weight, grade and optical size pinned to 400, 0 and 24 and FILL left variable. Icons
are ligatures of their names, so it keeps the letters plus each listed icon's code point (found with harfbuzzjs) and
skips the layout closure, which would otherwise keep every ligature the letters can form. It writes
`src/styles/generated/material-symbols-outlined.woff2` (not committed), which `src/styles/symbols.css` loads, and runs
again only when the font, the list or the script changed. It fails on a name that isn't an icon.
