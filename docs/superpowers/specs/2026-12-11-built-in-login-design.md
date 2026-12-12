# Built-in sign-in design brief

**Status** · Scoping draft for confirmation. No code or OpenAPI changes yet.

**Goal** · Replace Traefik BasicAuth in the managed profile with a Cluster Desk sign-in page, local accounts and server-side sessions. Leave room for multiple users, custom roles and later social or enterprise SSO.

**Decisions taken** · Built-in sign-in replaces the BasicAuth header profile. The first administrator is created through a one-time setup screen and stored only in bbolt. A Kubernetes Secret is not used for account data. The `proxy-viewer` profile is retired in favour of built-in `viewer` accounts. Sessions last 12 hours idle and 7 days absolute. Migrated users set a new password once, and no Traefik password hashes are imported. The sign-in page shows the public host and no deployment label.

## What exists today

| Profile | Identity | Authorization | Notes |
| --- | --- | --- | --- |
| `local` | Loopback bind | Operator's kubeconfig | No sign-in. Unchanged by this work. |
| `cluster` | OIDC via `internal/auth` | Kubernetes RBAC on the caller's ID token | In-memory sessions, single replica. Unchanged by this work. |
| `proxy-viewer` | Traefik BasicAuth sets `X-ClusterDesk-User` | Fixed `viewer` role, shared service account | Read-only. Retired by this work. |
| `managed` | Traefik BasicAuth sets `X-ClusterDesk-User`; ingress pinned by client certificate | App roles `viewer`, `operator`, `administrator` from `CLUSTERDESK_ROLES`, global write namespaces | Service account token. Activity is attributed by username. |

The seam to keep is `principal{actor, role}` in [managed.go](../../../internal/app/managed.go). Every authorization check already reads it. Built-in sign-in becomes a new way to produce that principal. Role checks stay unchanged in phase 1.

The current sign-in screen is a "Sign in to your cluster" panel in [main.tsx](../../../web/src/main.tsx) that links to `/auth/login` for OIDC. `GET /api/session` already reports `mode`, `authenticated`, `loginURL`, `role` and `username`.

## Credential storage

**Recommendation: bbolt only, as chosen.** Accounts are application records, which [store.go](../../../internal/state/store.go) defines as bbolt's job. Cluster resources stay in Kubernetes.

| Option | Verdict |
| --- | --- |
| bbolt | Chosen. It is transactional and already single-writer on an RWO claim. Encrypted backups cover it. It supports many users, roles, sessions and identity links without new RBAC. |
| Kubernetes Secret | Rejected as the live store. Changing a password from the UI would mean granting the app write access to Secrets. Secrets hold one blob, with no transactions or index, so a second user needs another store anyway. |
| Sealed Secret | Rejected. It needs the optional Sealed Secrets controller, and a stock K3s install must work without it. The app can encrypt but not read back, so it cannot verify a password. Kept for the existing Git credential only. |

Consequences:

- **Persistence becomes mandatory for this profile.** The chart fails when built-in sign-in is enabled without `persistence.enabled` or `existingClaim`. The server refuses to start on the in-memory store. Otherwise a restart would wipe accounts and reopen setup.
- **Backups contain password hashes.** Archives are already encrypted with `backup.existingSecret`. Restoring an archive revokes every session. Restore review warns when it would bring back deleted accounts or older passwords.
- **Hashing.** Use Argon2id from `golang.org/x/crypto/argon2`, which is already a direct dependency. No new module is needed. Store PHC-format strings so parameters can change without a migration. Pods request 64 MiB and are limited to 256 MiB, so use about 19 MiB, t=2, p=1 and allow at most two hashes at once. Rehash on the next sign-in when parameters change.

## First-run setup

1. On start, the server checks for an empty `accounts` bucket. If it finds none, it generates a 32-byte setup token and logs it once with a 30-minute expiry. The log line contains no other secret.
2. The setup screen requires that token, a username and a password entered twice. It never offers setup when an account already exists. A second submission returns 409.
3. Success creates the first administrator, binds it to `administrator` with cluster scope, consumes the token, signs the user in and opens the dashboard.
4. **Recovery for a lost password.** Restart with `CLUSTERDESK_RESET_ADMIN=<username>` through Helm. This needs deploy access, which proves the user is an operator. The restart logs a new setup token. The setup screen then sets a new password for that account only and revokes its sessions. Remove the variable afterwards. The server warns at every start while it is set.

Reading the token needs `kubectl logs` access to the release namespace. Without that step, the first person to reach the URL could claim the administrator account.

## Data model

New buckets require a schema bump and a forward migration. Values are JSON. The `revision` field gives each record optimistic concurrency, matching the rest of the desk.

| Bucket | Key | Value |
| --- | --- | --- |
| `accounts` | account ID (random, immutable) | `username`, `displayName`, `passwordHash` (PHC, optional once SSO exists), `status` (`active` or `disabled`), `mustChangePassword`, `createdAt`, `passwordChangedAt`, `revision` |
| `usernames` | normalized username | account ID (unique index) |
| `identities` | `provider:subject` | account ID. Reserved for SSO. Empty in phase 1. |
| `roles` | role name | `builtin`, `permissions[]`. Seeded with read-only `viewer`, `operator` and `administrator`. Custom roles come later. |
| `bindings` | account ID | list of `{role, scope: {all} or {namespaces[]}}` |
| `sessions` | SHA-256 of the session handle | account ID, `method` (`password` or a later `sso:<provider>`), `createdAt`, `lastSeen`, `idleExpiry`, `absoluteExpiry`, short user-agent label |
| `setup` | `token` | hashed setup token, expiry, optional reset target |

Rules:

- Usernames must pass `kube.Label`, like today's role map. They are immutable in phase 1 because activity history is attributed by username.
- Phase 1 allows one binding per account, and the global write-namespace policy still applies. Per-binding namespace scope replaces `CLUSTERDESK_WRITE_NAMESPACES` in the multi-user phase.
- App roles can never exceed the release service account's Kubernetes RBAC. Restate this in the account UI. Granting a role grants no Kubernetes permission.
- Disabling an account, changing its password or changing its role revokes its sessions.

## Sessions and request security

- Store a 256-bit random handle in `__Host-cd-session`. Set it `Secure`, `HttpOnly` and `SameSite=Lax`, matching the OIDC cookie. Store only the handle's hash, so a copied database cannot replay live sessions.
- Sessions last 12 hours idle and 7 days absolute. There is no "remember me" in phase 1.
- `POST /auth/password` requires `X-ClusterDesk-Request` and checks that `Origin` equals `CLUSTERDESK_PUBLIC_URL`, like other writes.
- Return the same error and a similar delay for an unknown user, a wrong password and a disabled account. Disabled status shows only after a correct password.
- Throttle per source address and per username, with growing delays and `Retry-After`. Do not hard-lock accounts, because an attacker could then lock out the only administrator. Trust the client address from the forwarding header only when it comes from the allowed ingress peer.
- Removing BasicAuth also removes the mTLS ingress pin, so the ingress becomes plain HTTPS routing. Require native TLS or a TLS route. Keep `networkPolicy.allowedPeers`.

## API contract

These additions go in the OpenAPI source first, followed by `python3 api/generate.py`.

| Method and path | Result |
| --- | --- |
| `GET /api/session` | Adds `authMethod` (`password` for built-in accounts), `setupRequired`, `resetUsername` and `mustChangePassword`. `loginURL` is unused for built-in accounts; the client keys on `authMethod`. |
| `POST /auth/password` `{username, password}` | 204 with cookie. Otherwise 401, or 429 with `Retry-After`. |
| `POST /auth/setup` `{token, username, password}` | 201 with cookie. Otherwise 403 for a bad or expired token, 409 when already set up, or 422 for a weak password. |
| `POST /auth/password/change` `{current, next}` | 204. Revokes the account's other sessions. |
| `POST /auth/logout` | Existing. Deletes the session record. |
| Later | `/api/accounts`, `/api/accounts/{id}/sessions`, `/api/roles` and bindings for the multi-user phase |

## Sign-in surface

**Mode** · Operate, inside the established world in [DESIGN.md](../../../DESIGN.md): navy navigation, a pale background, a white work surface, blue primary actions, the system font stack, the 6 px control radius and the shared focus ring. A good sign-in page here is precise and calm, not decorative.

**Who arrives** · A solo lab administrator on a laptop, or on a phone during an outage. They may be returning from an expired session in the middle of a task.

**Primary task** · Get back to the exact page they were on in as few seconds as possible, with password-manager autofill working.

**Structure and focal moment**

- On desktop, a narrow navy band on the left matches the width of the app sidebar. It carries the Cluster Desk wordmark and the deployment's public host. There is no deployment label. The white form panel sits beside it, vertically centred on the pale background. There is no hero image, illustration or marketing copy.
- After a successful sign-in, the navy band settles into the sidebar's position as the app shell loads, so the hand-off reads as one surface. With reduced motion, the change is an instant cut.
- On phones, the navy band becomes a short header. The form takes the full width, and the submit button stays above the keyboard. It must work at 375 px and 200% zoom.
- Before sign-in, the page shows no cluster data: no node count, version or namespaces. The public host is the only identity shown, and the user already knows it.

**Form** · Fields are Username (`autocomplete="username"`) and Password (`autocomplete="current-password"`). The password field has a labelled show or hide toggle and a caps-lock hint. One primary **Sign in** button uses the existing button styles. When SSO providers are configured later, they appear as secondary buttons below a divider. An administrator can turn off password sign-in for a provider-only install.

**States**

| State | Treatment |
| --- | --- |
| Default | Focus starts in Username, or in Password when the browser fills Username. |
| Submitting | The button shows "Signing in…" and is disabled. Field values are kept. |
| Wrong credentials | An inline alert above the form says "Username or password is incorrect." It is announced to screen readers, and focus moves to Password. |
| Throttled | "Too many attempts. Try again in 40 s." The countdown is announced politely, and the button is disabled until it ends. |
| Session expired | "Your session ended. Sign in to continue." The page sends the user back to the original path, scope and filters afterwards. |
| Signed out | A "Signed out" status line. No other message. |
| Server or database unavailable | "Cluster Desk can't check sign-in right now," with a **Retry** button. The UI never shows raw errors. |
| First run (`setupRequired`) | Title "Create the administrator". Fields: setup token, then username, password and confirm password. A copyable command reads the token from the pod log. Password guidance (minimum 12 characters, plus a local blocklist, with no external checks) appears inline and is never shown only by colour. |
| Must change password | After sign-in, the user sees current password, new password and confirm. The app shell stays locked until the change completes. |
| Account disabled | Shown only after a correct password: "This account is disabled. Ask an administrator." |

**Copy** · Short, plain labels: "Sign in", "Signing in…", "Sign out". No "Welcome back!" and no exclamation marks.

**Anti-goals** · Gradient or blob backgrounds, cluster-themed illustrations, a centred floating card with heavy shadow, custom inputs that duplicate the shared controls, username enumeration, hover-only affordances and any data revealed before sign-in.

## Scope and boundaries

- **Phase 1 (this scope)** · Setup, sign-in, sign-out, change password, persisted sessions, throttling, admin reset, chart validation, docs, migration from `CLUSTERDESK_ROLES` and retirement of `proxy-viewer`. Existing role checks are unchanged.
- **Phase 2** · Accounts UI in Settings: create, disable, reset, sessions list and one built-in role per account with namespace scope.
- **Phase 3** · Custom roles as named permission sets mapped onto today's checks: `writable`, `managesNamespace`, `storageClusterAdmin` and the others. Plus SSO.
- **Unchanged** · `local` mode, `cluster` mode with OIDC and Kubernetes-enforced RBAC, and every role decision in `managed.go`.

**Migration** · Release N adds built-in sign-in and marks the header profiles, `managed` with BasicAuth and `proxy-viewer`, as deprecated. Setup imports `CLUSTERDESK_ROLES` as accounts with `mustChangePassword`. The chart refuses `proxyViewerUser` with built-in accounts, so the operator adds that username to `managed.roles` as `viewer` before switching. Traefik password hashes are not imported. After setup, the administrator sees each imported username with a temporary password, shown once, to hand over. Each user replaces it at first sign-in. Release N+1 removes the `X-ClusterDesk-User` trust path, the ingress client-certificate pin, the `proxy-viewer` mode and the `proxyViewerUser` chart value.

## SSO later

The repo already uses `coreos/go-oidc` and `x/oauth2`, so prefer those for OIDC-capable providers such as Google and Microsoft Entra. Add `markbates/goth` only when a provider without OIDC is needed. Zoom OAuth is the likely trigger. Record that justification in the [client register](../../development/clients.md). Link SSO through the `identities` bucket. An external login only signs in to an account that already exists, or that an administrator has invited. Never create an administrator automatically from an email domain.

## Acceptance tests

- An empty database logs a setup token. Setup without the token returns 403. Setup with the token returns 201. A second setup returns 409. The server refuses to start without persistence.
- A wrong password, an unknown user and a disabled user give the same response body. Throttling returns 429 with `Retry-After`. A request with a missing request header or a foreign `Origin` is rejected.
- A session survives a pod restart. Password change, disable and role change each revoke sessions. Restoring a backup revokes all sessions.
- `principal` from a session matches today's header-derived principal for each role. The existing managed authorization tests pass unchanged against session identity.
- In Chromium: sign in, expire the session, then sign in again and return to the original page and filters. Phone width and 200% zoom work. Keyboard-only navigation works. Password-manager autofill works. Reduced motion works.
- The chart fails without persistence, and fails with built-in sign-in combined with `proxyViewerUser`.
- Setup imports every `CLUSTERDESK_ROLES` user, including a former `proxyViewerUser` added there as `viewer`, with their roles and `mustChangePassword`. It shows each temporary password once, and never again on reload. An imported user cannot reach the app before changing the password.

## Resolved decisions

1. `proxy-viewer` is retired. Read-only access uses a built-in `viewer` account.
2. Sessions last 12 hours idle and 7 days absolute.
3. Migrated users set a new password once. Traefik bcrypt hashes are not imported.
4. The sign-in page shows only the public host. There is no deployment label.
