# First run and feature setup design brief

**Status** · Second draft, revised so features are Marketplace packages. It follows the critique of the first mockup (24/40). No code, chart or OpenAPI changes yet. Mockup: [guided-install.html](../mockups/guided-install.html).

**Goal** · Cluster Desk is simple enough that a new user gets from a Raspberry Pi 5 running K3s and Helm to a working, signed-in console in about a minute. Each optional feature is added later, at the moment it is needed, with one decision and one button. The bar is Apple's setup experience: one question per screen, plain language, the right default already chosen, and nothing that sends the user to read documentation.

## Decisions

1. **First run installs nothing.** First run means a welcome screen, the account and then the dashboard. Cluster Desk is useful on stock K3s, so features are offered where they are needed. Create VM asks to add virtual machines. Certificates asks to add trusted HTTPS. The Marketplace lists all of them.
2. **Account creation is the first screen.** The chart's install output prints one plain address. Whoever opens it first creates the administrator; there is no code to type, copy or keep in a link.
3. **The browser certificate warning is accepted and explained once,** in the install output. There is no hosted certificate service. Trusted certificates come later with Trusted HTTPS or a connected domain.
4. **ExternalDNS is not part of first run.** It becomes **Connect a domain**: Cloudflare's pre-filled token link, one paste, checked immediately. Browser OAuth was researched and rejected for now (see below).
5. **Setup screens get their own layout.** Welcome is full screen with no app navigation: one centred column, larger type, the question as the heading. Feature offers are pages inside the app shell built the same way. They are not admin tables.
6. **Node checks run silently.** A check appears only on the feature it affects. For example, the SD card note appears on Virtual machines. The full check table lives under Settings → Diagnostics.
7. **Every optional feature is a Marketplace package.** The onboarding tiles, the in-context offers and the Marketplace are three doors to the same signed catalog entries. There is no separate feature list. Each package carries:
   - the pinned install plan (chart, values and image digests), already the shape of today's controller catalog
   - the permissions Cluster Desk gains when the package is installed
   - the screens it unlocks, such as Virtual machines or Certificates
   - the outcome copy for its tile and offer page (title, one line, ready message, next action)
   - how to remove it, and what removal keeps
8. **Base K3s management is built in, not a package.** It works on stock K3s with nothing installed: nodes, namespaces, workloads with logs and diagnostics, Services and Ingresses (Traefik), ConfigMaps and Secrets, local-path storage, Helm releases, accounts and Activity. None of it appears in the Marketplace.
9. **Install or export to Git.** Each package offers two methods. **Install now** runs the installer Job. **Export to Git** downloads the reviewed Flux manifests, as the controller catalog does today. When Flux manages the cluster, Export to Git is the default, and Install now warns that Flux may undo it.

## The journey

### 0 · On the Pi (output only, no screen)

```sh
helm install cluster-desk oci://ghcr.io/zoom-jaredallen/charts/cluster-desk \
  --namespace cluster-desk --create-namespace --set quickstart.host=$(hostname).local --wait
```

The chart's install output (NOTES) is the only text the user reads:

```
Cluster Desk is installed. Open this address to create your account:

  https://pi5-lab.local

Your browser will say the connection is not private. That is expected:
the Pi made its own certificate. Choose "Show details" or "Advanced",
then continue to pi5-lab.local.

Account setup stays open for 30 minutes. If it times out, restart the
computer, or run:
  kubectl -n cluster-desk rollout restart deploy/cluster-desk
```

**How setup stays safe without a code**
- The first visitor on the network owns the cluster. That is acceptable for a home or lab network, and it is what a new router or NAS does.
- Setup is open for 30 minutes after each start, and only while no account exists. The window lives in memory, so a reboot reopens it; once an account exists nothing reopens it.
- Password resets always need a code. Installs without quickstart keep the setup code, because those are often reachable from the internet.
- `clusterdesk setup-code`, run with `kubectl exec`, still issues a one-time link.

### 1 · Welcome: create your account

- **Layout:** full screen, centred, about 440 px wide. The brand mark sits above the heading **Welcome to Cluster Desk**, with the line "Create the administrator account for pi5-lab."
- **Fields:** Username is prefilled with `admin`. There is one Password field with a show toggle, and one rule line ("At least 12 characters") that turns green when it is met. A second confirm field is not needed because the password can be shown.
- **Action:** **Create account**, full width.
- **Timed out:** the heading becomes **Setup timed out**, with one line asking the user to restart the Pi and a **Try again** button. The `rollout restart` command sits behind a collapsed "Restart only Cluster Desk". This is the only time the user can see a command.
- **Next:** success signs the user in and the dashboard arrives using the existing arrival motion.

### 2 · Dashboard

- **Normal dashboard.** It shows the normal dashboard for a one-node cluster.
- **Dismissible offer.** One section reads **Do more with pi5-lab** and shows the four feature tiles. **Hide** removes it for good, and the Marketplace keeps them. **Browse Marketplace** links to the full catalog.
- **Navigation:** the sidebar includes Virtual machines and Certificates before those features are installed. Each shows a small **Add** tag and opens that feature's offer page.

### 3 · Marketplace

The sidebar's **Desk** group gets **Marketplace** as its own entry. The page has two sections, then a link:

**Recommended for pi5-lab.** Four large tiles, each named by what it does, with the product as a subtitle. The recommendations come from the node checks: a Pi with 8 GB gets all four, a 4 GB node drops Virtual machines.

| Tile | Package | One line | Memory |
| --- | --- | --- | --- |
| Virtual machines | KubeVirt + CDI | Run full Linux guests next to your containers. | about 1 GB |
| Trusted HTTPS | cert-manager | Certificates that renew themselves, for this Pi and your apps. | 0.2 GB |
| Secrets in Git | Sealed Secrets | Encrypt passwords so they are safe to commit. | 0.1 GB |
| Your own domain | ExternalDNS | Give your apps real names, like app.example.net. | 0.1 GB |

Each tile shows its state: **Add**, **Installing**, **Installed**, **Exported**, or a note such as **Best with an SSD**. A tile is an icon in a rounded square, a title, one line of text and the state. The mockup uses drawn icons. Product logos are an asset to supply, used under each project's trademark guidance.

**All packages.** A plain list, one row per package: outcome name, product and version, state, and a chevron to its offer page. It holds the four recommended packages and everything else in the catalog, such as **Git sync** (Flux 2.10.1). Packages not yet in the signed catalog do not appear. Longhorn, Prometheus and Loki are candidates for later snapshots.

**Resource viewers** are linked below the list. They are the existing signed viewer packages and keep their current page.

### 4 · Offer page (one per feature)

The offer page sits inside the app shell, in a centred column. A **‹ Marketplace** link above the icon returns to the catalog.

**Content, top to bottom:**
- the icon
- the heading (for example, **Run virtual machines**)
- one sentence, then "Installs KubeVirt 1.9.1 and CDI 1.64.0"
- **On pi5-lab:** at most three facts about this hardware, each with a check or a caution. Memory "Uses about 1 GB of 8 GB" is the first fact.
- **The only real decision, if there is one.** For Virtual machines: "Where should VM disks live?" with the SD card and any SSD that was found as options. On an SD card it says "VMs will run, but slowly, and wear the card. An SSD is better."
- **How to install,** only when Flux manages the cluster: **Export to Git** (recommended) or **Install now**, with one line each.
- **What will change,** collapsed: the namespaces created, what Cluster Desk will be allowed to do, how to remove it, and who signed the package with the catalog date. This is the trust detail from the first draft in plain words.

**Actions:** **Install** and **Not now**. With Export to Git chosen, the primary action is **Export to Git**.

Trusted HTTPS and Secrets in Git have no decision. The page is the explanation and the button.

### 5 · Installing and ready

- **Progress happens in place.** The offer page becomes progress: three plain steps (Download, Start, Check it works) with one bar and the line "You can keep using Cluster Desk. This continues if you close the tab." Updates change text and the bar only. They never re-render focusable controls. Progress is announced through a polite live region.
- **Failure** names the problem and the fix in one sentence. For example: "Couldn't download KubeVirt. pi5-lab can't reach quay.io. Check its network and try again." It offers **Try again** and **Cancel**. Details (a log tail) are collapsed. Nothing already installed is removed.
- **Ready** is a calm success moment. The check mark draws once. The heading is **Virtual machines are ready**, and one primary next action follows (**Create your first VM**).
  - Secrets in Git adds a **Save your recovery key** card. It gives one line on why, plus the command with Copy, because Cluster Desk never reads the private key.
  - Trusted HTTPS offers **Trust pi5-lab on your devices**, an optional download of the CA certificate.
- **Exported** replaces progress when the user chose Export to Git. The heading is **Ready to review**. It names the file, offers **Download** and says "Add it under your cluster path, then merge. Flux installs it after you merge." The tile shows **Exported** until Flux reports the release Ready, then **Installed**.

### 6 · Connect a domain

Connect a domain is reached from the Your own domain tile, or from Trusted HTTPS after it is installed. It is one page with three steps, each revealed as the previous one finishes:

1. **What's your domain?** Cluster Desk looks up the domain's name servers and says "lab.example.net uses Cloudflare." Unsupported providers show what is supported.
2. **Let Cluster Desk update its records.** **Create a Cloudflare token** opens Cloudflare's token page, filled in with the permissions and name. The user approves there and pastes the token into one field. **Connect** checks it at once and lists the zone it can edit. The token is stored as a Secret, is never shown again and is never logged. ExternalDNS is installed at this point.
3. **Connected.** Next actions: **Use desk.lab.example.net with a trusted certificate**, which needs Trusted HTTPS and Let's Encrypt DNS-01, and **Publish an app**.

**Why not "Sign in with Cloudflare"**
- **Redirects:** Cloudflare (since June 2026), Google and DigitalOcean let third-party apps use OAuth. But each install has its own `.local` host, and providers will not redirect to it. Google rejects such hosts outright. That would require a project-run public relay.
- **Long-lived tokens:** ExternalDNS reads its token once and never refreshes it.
- **Device flow:** this sign-in method is only offered where it doesn't help (Azure, AWS IAM Identity Center).

The pre-filled link gives most of the benefit with no hosted service. Reconsider OAuth for Cloudflare once token lifetime, refresh and per-zone scope are documented.

**Other providers** follow the same pattern: one prepared link or one command, then one paste.
- **Route 53:** a CloudFormation quick-create link that makes an IAM user scoped to the zone.
- **Google Cloud DNS and Azure DNS:** a Cloud Shell one-liner.
- **DigitalOcean:** a personal token. ExternalDNS now supports DigitalOcean only through a webhook.

## What did not change

These carry over from the first draft:
- **Installer:** installs run through a temporary installer Job, using a scoped account that removes its own grant when finished.
- **Catalog:** versions are pinned and signed. The Marketplace, the onboarding tiles and the offers read the same signed index.
- **Ownership:** installs never overwrite features someone else installed.
- **Authorization:** only cluster-scope administrators can install features. The server re-checks the role, plan revision and catalog digest when the Job starts.

**What is new in the Marketplace.** Today the browser has no install endpoint: the controller catalog exports Flux manifests and a separate administrator tool installs standalone. **Install now** adds the in-app installer Job. The package format gains the outcome copy, the screens unlocked and the permissions granted. Existing catalog fields stay as they are.

## Copy rules

- Name things by outcome first and product second.
- Say what the user should do, not how the system works. If a sentence explains an internal detail, cut it or move it under **What will change**.
- One caution per fact, attached to the thing it affects.
- No kernel, page-size, pod-count or permission jargon outside disclosures and Diagnostics.

## States

- **Welcome:**
  - open (no code)
  - timed out ("Setup timed out", restart to reopen)
  - code required (installs without quickstart, or a reset)
  - weak password
  - account created
- **Package:** available, needs attention (SD card), installing, failed, installed, exported and waiting for Flux, installed by someone else (read-only, no Install button).
- **Connect a domain:**
  - empty
  - looking up the domain
  - unsupported provider
  - token rejected (wrong zone or permission, with the fix)
  - connected
- **Phone:**
  - The welcome column fills the width.
  - Tiles form a 2 × 2 grid.
  - Offer page actions stick to the bottom.
  - Every caution keeps its fix visible.
  - Screen readers hear the current step through a visually hidden label.

## Open decisions

1. **OCI chart:** publish an OCI chart to GHCR so the one-line install works.
2. **No setup code on quickstart:** decided after testing the code link on the Pi. A link-borne code failed whenever the user opened the plain address or came back after 30 minutes. Quickstart now opens setup for 30 minutes per start with no code (`CLUSTERDESK_OPEN_SETUP`); a reboot reopens it until an account exists.
3. **Kernel page size:** the test Pi runs Ubuntu 26.10 with a 4 KiB-page kernel (7.3.0-1004-raspi) and has `/dev/kvm`, so the 16 KiB question applies only to Raspberry Pi OS. If KubeVirt does not run there, the Virtual machines offer shows a blocking fact with a fix, and the rest of the flow stays the same.
4. **Memory:** measure each feature's memory on the Pi and replace the estimates.
5. **Production signing key:** the catalog is signed with a preview key whose private half was discarded. Adding KubeVirt, Sealed Secrets and ExternalDNS packages, and the new copy fields, needs a new signed snapshot. That needs an independently controlled signing key, with a rotation and publishing procedure, before this ships.
6. **Page name:** "Marketplace" suggests buying. All packages are free, so **Add-ons** may read better. The mockup keeps Marketplace to match the existing page.

## Acceptance

- **Time to dashboard:** on a fresh Pi 5 with K3s and Helm, the install command, the link and one form reach the dashboard in under two minutes, excluding image pulls. The user never types a code or a command.
- **Virtual machines from a cold start:** Create VM leads to the offer and Install, then to a ready screen with "Create your first VM", without leaving the app.
- **Install failure:** the cause is shown in one sentence with Try again, and nothing already installed is lost.
- **Export to Git:** with Flux managing the cluster, Export to Git is preselected. The downloaded manifest matches the signed plan, and the tile moves from Exported to Installed when Flux reports Ready.
- **Connect a domain:** a Cloudflare domain connects with one link and one paste. A token without DNS Edit is rejected with the exact fix.
- **Accessibility:** keyboard-only and 390 px journeys work. Focus is never lost during progress updates. No code or token appears in logs, Activity or backups.
