# Working on this viewer

- Read README.md and module-v2.schema.json. Edit package/app.json and
  synthetic samples only. Keep the viewer name stable on upgrades.
- Use standard Cluster Desk tables, themes and authentication. Never add
  JavaScript, a separate login or credentials. Keep signing keys, real
  Kubernetes responses and customer identifiers out of this project.
- Start with a sample that reproduces the problem. Test with deskapp test,
  inspect deskapp compatibility and compare deskapp benchmark results
  using the same fixtures, hardware and iteration count.
- Review the local preview with keyboard and phone layouts in both themes.
  Record untested cases. Empty results, denied reads and a missing API
  are different states. Verify actual access in an authorized lab.
- Document version, dependencies, permissions and rollback. Ask the release
  owner to sign and distribute the verified package. Previewing and signing
  do not authorize cluster changes.
