# Agent instructions

## Start here

Read the root `README.md`, then consult only the documentation relevant to the
task:

- `docs/explanation/architecture.md` describes the intended system shape. It
  is direction, not evidence that a capability is implemented.
- `docs/reference/product-requirements.md` describes intended product behavior.
- `docs/architecture/` records accepted architectural decisions.
- `docs/work-tracker-inbox.md` holds older follow-up work and open questions
  not yet moved to work-app. Do not add to it; it is not an implementation
  specification.

Unless a document explicitly says otherwise, project documentation describes
the desired future state. Treat code, tests, migrations, and deployment
configuration as the source of truth for implementation status. Do not infer
that a capability exists merely because documentation describes it.

## Work planning

- Work-app project #75 is the work tracker for QMEssentials. Its feature
  roadmaps describe the intended sequence of capabilities; stories describe
  the current, actionable increments. Do not treat a roadmap as a detailed
  backlog or as evidence that a capability is implemented.
- At the start of coding work, inspect the relevant work-app story and its
  parent feature roadmap. If no story is specified, inspect the project's open
  stories and choose the next actionable one based on its acceptance criteria,
  dependencies, and the roadmap. Check the repository before deciding what
  remains to be done, especially for older stories.
- If no suitable story is open, use the roadmap to shape a small vertical story
  with good-enough acceptance criteria. Create stories as work approaches rather
  than planning the whole feature in detail. During planning sessions, revise
  the roadmap when the intended capability or sequence changes.
- When creating a `STORY` work item, put its acceptance criteria in the
  `acceptanceCriteria` user-defined field, not in the description. Use the
  description for scope, context, and dependencies. If creation does not accept
  custom fields, set `acceptanceCriteria` with a follow-up update.
- Keep work-app story status and acceptance criteria aligned with verified work.
  Update a roadmap's implementation status when the underlying capability
  materially changes. Keep implementation details in stories and code, not in
  roadmap summaries.

## Repository boundaries

- The browser communicates with backend services through `src/apigw`.
- Configuration, intake, and subscription services own separate PostgreSQL
  schemas and migration streams. Do not introduce cross-schema access.
- Ask the user before making any DDL change, including changes to tables,
  constraints, indexes, functions, triggers, or other schema objects. Present
  the proposed change and its reason before editing migration files or issuing
  DDL against a database.
- Add schema changes as new, ordered SQL files under the owning service's
  directory in `src/db-migrations`; do not edit an applied migration casually.
- Keep changes scoped to the requested work and preserve unrelated working-tree
  changes.

## Verification

- Run Go tests from each changed Go module with `go test ./...`.
- For changes under `src/web`, run `npm run lint` and `npm run build` there.
- For SQL changes, run `just lint-sql`.
- Use `git diff --check` before handing work back.
- Check the full [Definition of Done](docs/reference/definition-of-done.md)
  before considering a work item complete.

If a relevant command cannot be run, state that explicitly in the handoff.

## Documentation lifecycle

- Put product help for Quality Managers, Technicians, and Administrators in
  the Astro/Starlight site at `website`, under
  `website/src/content/docs/`. Use `how-to/` for task instructions,
  `understanding/` for product concepts, `reference/` for facts such as roles
  and fields, and `tutorials/` for guided learning. Story #387 covers the
  site's initial setup and content directories.
- Keep `/docs` for development and project documentation. User-facing help
  may draw on it, but write for product users and check steps, labels, and
  available capabilities against the implemented application before
  publishing or updating an article.
- Add or update user help as product workflows change. Keep site navigation
  and links to related articles current, and distinguish planned capabilities
  from actions users can perform now.
- Keep explanation documents focused on stable concepts and intended system
  direction rather than maintaining a feature-by-feature implementation log.
- Record an architecture choice as an ADR under `docs/architecture` when it
  has a high cost to change later or alters the fundamental nature of the
  system. Use `adr new "Decision title"` when available.
- Put newly discovered work, including unprioritized work, in work-app (see
  Work planning), not in `docs/work-tracker-inbox.md`. Remove inbox entries
  after transferring them to work-app.
- Avoid copying the same information into multiple documents; link to its
  authoritative location instead.
