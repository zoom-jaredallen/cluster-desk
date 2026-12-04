# SSH access for Linux virtual machines

Open **SSH keys** under Infrastructure. Use the namespace selector to limit the directory. Search by name, fingerprint or VM. Assignments describe managed guest configuration. First-boot references record what Cluster Desk selected when it created a VM. Neither count establishes current login access.

## Create, import and export

- **Create key** requires HTTPS or localhost. Choose a namespace and name, then enter a passphrase of at least 12 characters. A dedicated browser worker generates Ed25519 locally using Go and x/crypto/ssh. The worker loads on demand. The server receives only the public line, display name and source.
- Save the encrypted OpenSSH private file when prompted. Confirm that the download succeeded before saving the public key. If the download fails or the passphrase is lost, generate a replacement. Restrict access to downloaded files on your device.
- **Import key** accepts one OpenSSH public line or a small .pub file. Comments are discarded. Check the full SHA256 fingerprint. The API rejects options, certificates, invalid keys and duplicate names or fingerprints within a namespace.
- Open a key to copy its public line or download a .pub file. Private files are unavailable after the one-time handoff.

## Choose a delivery method

**New cloud images.** In Create VM, select the boot volume and expand First boot under Media. Pick, import or create a key, or keep the existing manual entry. Review its fingerprint. The image must support NoCloud and SSH for its default account. Cloud-init copies the public key once. Library changes do not revoke that copy.

**Existing Linux guests.** Open a VM and select SSH access, or choose Assign from the library. Confirm the existing account and the complete desired set. The [KubeVirt guest agent mechanism](https://kubevirt.io/user-guide/user_workloads/accessing_virtual_machines/) can replace the account’s authorised keys. Preserve all required keys and an independent login before switching. The guest needs compatible QEMU agent SSH key support and guest policy permissions. For stopped guests verify these prerequisites yourself.

The first assignment creates a dedicated VM-owned public-only Secret and attaches it through KubeVirt accessCredentials. Start a stopped VM or schedule a restart of a running VM separately. Subsequent changes can propagate while running once the same source is attached. Refresh to inspect the guest agent report. A sync condition can predate the latest Secret revision. Verify login separately using your existing route. No port is opened.

One managed guest account and 1–32 keys per VM are supported. Rotate by adding and testing a replacement before deselecting the old key. Removing the last key without replacement, taking over external credential sources and deleting library records are outside this release. Check independent copies in the guest. Live changes check VM templates and running instances for shared SSH sources. Keep each source exclusive to its VM. Concurrent external changes across objects cannot be made atomic.

## Access and deployment

Managed ingress limits the library and assignment APIs to administrators in enrolled namespaces. Direct sessions use caller RBAC. Writes must be enabled. The first-boot manual entry remains part of ordinary VM creation. Treat VM creation and workload permissions as privileged.

Review the optional [namespace Role](../examples/managed/ssh-role.yaml) before binding it. The chart grants no new permissions automatically. The library uses the named clusterdesk-ssh-public-keys ConfigMap. A library-only deployment can omit Secret writes. Assignment requires VM patch permission, including a SelfSubjectAccessReview on live changes. Kubernetes cannot restrict dynamic Secret names by label with standard RBAC. The example grants get and patch on **all Secrets in the bound namespace**. Use trusted namespaces and admission policy where required. Direct all-namespace discovery needs ConfigMap list permission. Selecting one namespace only needs a named read.

The server checks the VM UID, resource versions, source ownership and account before writing. VM attachment and Secret creation are separate Kubernetes operations. If attachment fails, refresh and review any unused VM-owned public source reported by the API. The VM owner reference allows garbage collection when the VM is deleted. Activity records the request route, actor, target and outcome. Key bodies and passphrases are excluded.

## Build and qualification

The normal web build also needs Go at the version in go.mod. It packages the matching WebAssembly runtime and generator. The container build compiles them in the Go stage. Keep the worker-specific response policy intact if a reverse proxy sets CSP.

Run the Go suite, contract check, web unit tests and Chromium suite. Browser tests exercise a throwaway encrypted download against OpenSSH. Before deployment qualify first boot, live rotation, restart delivery and independent guest login on disposable ARM64 and AMD64 Linux guests. Confirm retained access and removal in each guest.
