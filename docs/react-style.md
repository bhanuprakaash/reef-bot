# React style

Condensed from [Bulletproof React](https://github.com/alan2207/bulletproof-react/tree/master/docs).
Where this file and the source differ, this file wins. Add each piece of the stack only when a
ticket needs it.

How the app looks comes from the "Reef bot layout" design, its Experimental page (claude.ai artifact
`KrCYnMHLnvD1agLBysnWBn`); "the design's board" in comments means it. Where the code and the
design differ, the code changes.

## Stack

- Vite, React, TypeScript with `strict: true`. Bun for packages (one workspace at the repo root).
- Tailwind v4 (`@tailwindcss/vite`; tokens in an `@theme` block, token classes, no hex values or
  `dark:` variants), React Router (the open bot is the URL) and TanStack Query (requests and
  mutations). A stream is a plain `EventSource` in a hook, not a query.

## Structure

- The app lives in `web/src`: `app/` composes modules; shared code goes in `components/`, `lib/`,
  `types/` or `utils/`. A module (`modules/<area>`) has only the subfolders it needs. Modules never
  import each other (Biome; `scripts/rules` wants an override per module in `biome.json`).
- `@/` imports for paths under `web/src`.

## State

- `useState` for independent state, `useReducer` when one action updates related state. Pass
  shared state through props.
- Navigable or shareable state lives in the URL.
- Server data lives in TanStack Query, never copied into component state.

## API and live output

- Request and response types come from `web/src/api.gen.ts` (`make gen` from `backend/api`). Never
  hand-write a type the backend sends.
- One fetch-based client in `web/src/lib/api-client.ts`.
- Each request is declared once, with an explicit response type from `api.gen.ts`.
- Live run output arrives over Server-Sent Events (`EventSource`); owner messages go out as HTTP
  `POST`.

## Checks

- Unit tests (`bun test`) for logic that is not UI. Prove UI behaviour by driving the real app
  (Playwright, `make e2e-ui`).
