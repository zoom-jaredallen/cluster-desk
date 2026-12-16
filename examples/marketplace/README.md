# Application author kit

Build with `go build -o /tmp/deskapp ./cmd/deskapp`. Use Helm v3.19.0 on PATH. Work in a fresh directory without credentials. Keep untrusted input in a sandbox without network or cluster access. Only use upstream bytes verified independently. The local CLI resets Helm's environment. It does not provide OS isolation.

```sh
/tmp/deskapp application init jellyfin
/tmp/deskapp application check jellyfin
/tmp/deskapp application plan jellyfin
curl -fL https://github.com/jellyfin/jellyfin-helm/releases/download/jellyfin-3.7.0/jellyfin-3.7.0.tgz -o jellyfin/chart.tgz
/tmp/deskapp application render jellyfin
/tmp/deskapp application pack jellyfin jellyfin.candidate.json
```

- `init` writes the four starter files only in a new directory. Use synthetic names in `scenario.json`. Never put private configuration in an archive, template or simulation.
- `check` validates the [template shape](../../api/application-template.schema.json), semantic rules, fixture shape and image lock. It prints the canonical template digest. Copy that digest to the fixture policy after reviewing changes. This does not grant installation rights.
- `plan` evaluates the supplied snapshot without calling Helm or a cluster. Read the status, reasons and pending checks. Changing scope requires fresh simulated bindings. Any eligible result is still a simulation.
- `render` checks chart bytes and metadata, rejects dependencies for this adapter and runs two local renders with synthetic values. Helm applies chart defaults and any chart values schema. The CLI rejects differences and compares actual resource kinds, image references including init containers, mount modes, ports, account and access against the contract. The installer report covers chart objects only. No credentials, routes or elevated grants are supported in the private adapter.
- `pack` emits one compact JSON candidate with a template, lock, inventory, documentation and simulated decision. Use the SHA-256 of the exact bytes. The output excludes chart binaries, raw manifests, fixture answers, timestamps and signatures. A simulation covers only the chosen profile and endpoint configuration. No other option is qualified. The output must be a new file.

For the synthetic [multi-workload example](helper/README.md), run `python3 examples/marketplace/helper/build.py` and `/tmp/deskapp application render examples/marketplace/helper`. Inspect the three image references. The negative cases in [CLI tests](../../cmd/deskapp/application_test.go) mutate access, paths and image pins. The [planner fixtures](../../sdk/marketplace/application/testdata/cases.json) include invalid bindings and unsupported exposure. Existing v1 inventory examples and `deskapp registry` remain separate.

For charts with a list of extra volumes, declare the list, volume name, read-only settings and companion mount in fixed values. An input path such as `["extraVolumes", "0", "persistentVolumeClaim", "claimName"]` fills just the missing property of that fixed entry. Indexing requires an existing array and a canonical nonnegative decimal index. The answer cannot select an index, append or replace a volume, or override a locked key. Keep separate claim inputs distinct. Validate both the synthetic plan and the rendered mount mode.
