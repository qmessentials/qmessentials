# Definition of Done

This document defines the Definition of Done (DoD) for QMEssentials work items.
Every code-changing work item must satisfy the baseline criteria below, plus any
type-specific criteria for its work-item type.

## Baseline DoD

### Code, boundaries, and core competencies

- **Acceptance criteria met:** Every criterion in `work-app`
  (`acceptanceCriteria` for stories) is satisfied and verified against the
  running implementation.
- **Core competencies preserved:** The change does not weaken any of
  QMEssentials'
  [core competencies](../explanation/product-overview.md#core-competencies):
  reliable result capture, preserved specification context, result integrity
  and auditability, interoperability, practical simplicity, service reliability,
  and horizontal scalability.
- **Repository boundaries respected:**
  - Browser traffic goes through `src/apigw`.
  - No cross-schema PostgreSQL access between `configuration`, `intake`,
    `subscription`, and `auth`.
  - Any DDL changes were approved beforehand and added as new, ordered
    migrations under `src/db-migrations/<service>/`.
- **Auth and permissions:** New or modified `src/apigw` and service endpoints
  enforce authentication and appropriate role permissions, with tests covering
  unauthorized and forbidden cases.
- **Clean diff:** Changes are scoped to the work item, unrelated working-tree
  changes are preserved, and `git diff --check` passes.

### Testing, linting, and local stack

- **Unit and integration tests:**
  - `go test ./...` passes in every changed Go module.
  - New behavior, edge cases, and failure modes have automated tests.
- **Linting and builds:**
  - `src/web`: `npm run lint` and `npm run build` pass (if frontend changed).
  - `website`: `npm run build` passes (if docs or marketing pages changed).
  - SQL: `just lint-sql` passes (if `.sql` files changed).
  - Markdown: markdownlint passes if documentation changed.
- **Migrations and seed data:** If schemas or API contracts changed,
  `test/data/scripts/local-dev-setup.sql` and `just seed-data` /
  `just reset-data` still succeed.
- **Local stack sanity check:** For cross-service or database changes,
  `docker compose up --build` starts cleanly and the changed flow works
  end-to-end.

### Documentation

- **Developer documentation (`docs/`):**
  - Updated `docs/how-to/`, `docs/reference/`, or `docs/explanation/` when
    setup, commands, APIs, or system concepts changed.
  - **Architecture Decision Records (`docs/architecture/`):** Create an ADR
    (`adr new "..."`) when the change has a high cost to change later or alters
    the fundamental nature of the system (for example, cross-service contracts,
    data or integrity invariants, security boundaries, or hard-to-reverse
    technology choices).
- **User-facing help (`website/src/content/docs/`):**
  - Added or updated articles in `how-to/`, `understanding/`, `reference/`, or
    `tutorials/` when user workflows, UI labels, roles, or fields changed.
  - Steps and labels are verified against the implemented application, planned
    capabilities are clearly distinguished from actions users can perform now,
    and navigation and internal links remain intact.

### Git and work-app hygiene

- **Commit history and PR:**
  - Commits are clean, logical, and have clear messages.
  - The PR description summarizes *what* changed, *why*, how it was verified
    (tests and commands run), and links the `work-app` item.
- **`work-app` updated:**
  - Item status reflects verified reality.
  - Notes or `acceptanceCriteria` reflect what was delivered, and any follow-up
    work is captured as a new `work-app` item (not in
    `docs/work-tracker-inbox.md`).

## Type-specific additions

### Story

- Delivers a complete, testable vertical slice (backend, gateway, UI, and help
  documentation as applicable).
- Empty states, loading states, and error handling are covered in `src/web` when
  UI is changed.
- Marketing copy under `website/` is checked if the story introduces a visible
  user-facing capability worth reflecting on product or landing pages.

### Bug

- **Root cause understood:** The underlying cause is identified and noted in the
  PR or `work-app` note (not just a symptom patch).
- **Regression test added:** A unit or integration test reproduces the bug
  before the fix and passes after it.
- **Documentation checked:** Verified whether `docs/` or
  `website/src/content/docs/` described incorrect behavior and updated them if
  so.

### Feature / Epic

- **All child stories done:** Every story in the feature satisfies its own DoD.
- **End-to-end verification:** The full user workflow across `src/web`,
  `src/apigw`, backend services, and `calculation-*` (if applicable) is
  verified together.
- **Marketing and product positioning (`website/`):** Landing pages, feature
  lists, screenshots, and product-help navigation accurately reflect the new
  capability.
- **Feature roadmap updated:** The parent feature roadmap in `work-app` has its
  implementation status updated (without putting code-level details into the
  roadmap summary).
- **Requirements and architecture sync:**
  `docs/reference/product-requirements.md` and
  `docs/explanation/architecture.md` are checked so intended direction and
  implemented state stay aligned.
