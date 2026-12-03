# Home behaviours

One line per behaviour a test can check (format: `docs/design.md`, Verification).

- `home.1` A second `reefd` on the same home exits non-zero with a clear error; the first keeps serving.
- `home.2` Each migration runs once; starting again applies nothing new.
- `home.3` A failed migration leaves the database as it was.
- `home.4` A backup is taken before each migration, and only the last 3 are kept.
- `home.5` A fresh home has one seeded bot, and `GET /api/bots` lists it.
