# Administration redesign implementation

Implement the [approved interaction design](../specs/2026-12-09-administration-design.md) against RC31. Preserve hash compatibility, existing permissions and action reviews. No release or deployment is part of this pass.

1. Lock down the existing profile, route, table, disk and VM behaviours in focused tests. Add red cases for keyboard navigation, state retention, stale identity and theme choice.
2. Extract navigation metadata and the context bar from web/src/main.tsx. Reuse the existing discovery gates. Extend the profile and display settings with backwards-compatible defaults. Handle shared sessions conservatively.
3. Introduce a lazy command palette with safe destinations, scoped resource search, favourites and recent history. Resolve links against current access and identity. Test duplicate names, partial discovery and revoked resources.
4. Extend resource-table.tsx and its shared styles with saved presentation, accessible controls and mobile summaries. Keep URL overrides and existing VM power reviews. Never promote a hidden row into an implicit write.
5. Give complex inventory selections stable workspace URLs and contextual actions. Reuse existing forms and server validation. Check disk attachment, VM creation, workload changes and Back navigation.
6. Apply the shell and colour tokens across modules. Check permission modes, old links, native dialogs, keyboard focus, touch navigation, long names and constrained widths. Update operating instructions and migration notes.
7. Regenerate contracts when required. Run the web, Go, race, chart, framework and compatibility checks. Record actual evidence separately from remaining live qualification.
