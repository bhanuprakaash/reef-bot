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
- No Zod, form library or global store library.

## Structure

The app lives in `web/src`:

```text
app/          app setup, router, composition of modules
components/   shared UI components
lib/          configured libraries, including the API client
modules/      code grouped by Reef area (bots, chat, settings, ...)
types/        shared TypeScript types
utils/        shared utility functions
```

- A module has only the subfolders it needs (`api`, `components`, `hooks`, `utils`).
- Modules never import from other modules. Compose them in `app/`; shared code goes in
  `components/`, `lib/`, `types/` or `utils/`. Biome's `noRestrictedImports` enforces it, with
  one override per module in `biome.json`: a new module adds its own.
- kebab-case file and folder names. `@/` imports for paths under `web/src`. No barrel files.

## State

- `useState` for independent state, `useReducer` when one action updates related state. Pass
  shared state through props.
- Navigable or shareable state lives in the URL (once React Router arrives).
- Server data lives in one place, never copied into component state (TanStack Query once it
  arrives).

## API and live output

- Request and response types come from `web/src/api.gen.ts`, generated from `backend/api` by
  `make gen`. Never hand-write a type the backend sends, and never edit a `.gen` file.
- One fetch-based client in `web/src/lib/api-client.ts`.
- Each request is declared once, with an explicit response type from `api.gen.ts`.
- Live run output arrives over Server-Sent Events (`EventSource`); owner messages go out as HTTP
  `POST`.

## Checks

- `make check` runs Biome (format and lint) and `tsc` for `web/`.
- Unit tests (`bun test`) for logic that is not UI, once there is some. Prove UI behaviour by
  driving the real app (Playwright, `make e2e-ui`).
