# Backend conventions

Loaded when working under `backend/`; project-wide rules live in the root `CLAUDE.md`.

- **Parser:** hand-written recursive descent. Enforce max depth 128, max size 64MB, token cap,
  10s parse timeout with `context` cancellation. Adversarial input must not panic or OOM (T-9).
- **First token must be `kicad_pcb`.** Extension and content-type checks are advisory only.
- **`(version …)` / `(generator …)` are preserved verbatim.** Never rewrite them to claim the file
  was produced by KiCad. Unknown version → load read-only with a warning, never write.
- **Node lookup is O(1)** via the UUID→node index built during the ingest walk. Do not add tree
  walks on the mutation path.
- **Mutation order is fixed:** validate → capture inverse → patch → `doc_version++` → append to
  `session_commands` → *then* ACK. Never ACK before the log write; that's how work gets lost.
- **One write-pump goroutine per connection.** `gorilla/websocket` panics on concurrent writes.
  All senders push to the buffered outbound channel; overflow closes with 1013.
- **Authorize before upgrade,** not after. Set `CheckOrigin` explicitly — the default is permissive.
- Patched numbers use KiCad's formatting (mm, trailing zeros trimmed, ≤6 decimals) so a patched
  line is indistinguishable from a KiCad-authored one.
- **Comment why and how, not what** — good naming should already say what the code does. The
  exception is types/DTOs/schemas (`Node`, `Document`, wire-protocol structs, ...), which do need a
  clear statement of what they are, alongside why they're shaped that way. Don't narrate a value's
  edit history (specific corpus board names, one-time measured numbers, "raised from X to Y") in the
  comment itself — keep the durable invariant and its rationale there, and let the commit message or
  an architecture doc carry the measurement/provenance trail.

