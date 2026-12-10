---
name: verify
description: Prove reefd works against the real model (Haiku) on a temp home - a reply lands whole, history survives a restart, Stop works and leaves no process. Use after changing backend/ and before a PR.
---

# Verify reefd with the real model

Runs the real reefd, engine and the owner's `claude` (Haiku, a few cents) on a temp home. It never
reads or writes `~/.reef`.

```sh
make engine/dist/reef-engine   # from the repo root
backend/.claude/skills/verify/verify.sh
```

It prints each step with what it saw and ends with `VERIFY OK`, or stops at the first failing step
with `VERIFY FAILED: <step>`. Paste its output under Proof in the PR. It removes its temp home and
stops every process it started, pass or fail.

