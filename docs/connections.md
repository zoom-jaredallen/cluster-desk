# Connect to a running guest

Select **Virtual machines → a running VM → Guest access → Connect**.
The controls appear for users with write access in that namespace. The browser
consoles work before guest networking is available. They load only when opened.

| Choice | Requirements |
| --- | --- |
| Graphical console | A guest graphics device and KubeVirt VNC access. Use this for installation and boot menus. |
| Serial console | KubeVirt console access. Configure a serial console or login prompt in the guest to see output. |
| Native viewer and virtctl | A workstation with its own Kubernetes context and permissions. |
| SSH terminal or Remote Desktop | An optional HTTPS web gateway with a configured connection for this VM. |

## Browser controls

**Disconnect** closes the console without stopping the VM. **Reconnect** starts
a fresh connection and requests a new ticket. Opening another viewer can
interrupt an existing console. Browser consoles use the existing authenticated
Cluster Desk connection and require no public VNC port.

The viewer shows the host and architecture observed when the ticket was
issued. A live migration can change that placement. Reconnect to refresh it.
The viewer keeps the VM and running instance IDs across reloads. After a guest
restart or replacement, return to **Virtual machines**, check the current
guest and open a new console. A stale viewer cannot reconnect to a different
instance with the same name. The viewer URL contains no ticket.

Use **Full screen** or Ctrl+Shift+Enter where supported. The graphical toolbar
can send Ctrl+Alt+Del, which some guests interpret as a reboot. Under **Display**
you can send Alt+Tab or Escape, fit the display and adjust quality and
compression live. Lower quality can save bandwidth. Higher compression can
cost more CPU. The negotiated encoding determines the effect.

**Connection settings** saves defaults in this browser. The initial noVNC
values are quality 6, compression 2 and fit enabled.

## Workstation access

The native drawer provides copyable commands for the selected VM. Check
`kubectl config current-context` first. The Traefik login does not grant
workstation access. See the [KubeVirt client guide](https://kubevirt.io/user-guide/user_workloads/accessing_virtual_machines/).

```sh
virtctl console -n lab example
virtctl vnc -n lab example
virtctl vnc --proxy-only -n lab example
```

For proxy-only mode, point a local VNC viewer at the printed loopback port and
leave the command running. Close it when finished. No workstation helper is
required to copy commands.

### Optional Open native viewer button

Install Python 3.9+, kubectl, virtctl and a supported graphical viewer such as
TigerVNC or remote-viewer. Build the handler from a trusted checkout. Only
register it on a workstation where you want to handle `clusterdesk://` links.
Other sites can also request that the OS open this scheme. Review the local
context and guest every time. Cancel unexpected requests.

On macOS, run these commands from the repository root. The optional second
argument stores the absolute path to a local kubeconfig in the app. Finder
may have a different environment from your shell. Omit the argument to use
the normal Kubernetes default. The bundle contains no copy of the kubeconfig.

```sh
mkdir -p "$HOME/Applications"
sh integrations/viewer/build-macos.sh "$HOME/Applications/Cluster Desk Viewer.app" "$HOME/.kube/kubelab.yaml"
open "$HOME/Applications/Cluster Desk Viewer.app"
```

The script builds a locally signed, unnotarized app. The handler searches
Homebrew and standard system executable paths. Build to a new name or move
the previous app before rebuilding. Remove the app to uninstall.

On a Linux desktop, install Zenity and xdg-utils, then run
`sh integrations/viewer/install-linux.sh`. This registers the handler for the
current user. To remove it, restore your previous scheme association if any,
then remove the installed desktop entry and helper under the user data directory.

The handler accepts only a namespace, VM name and UID. It prompts before
reading the named VM, checks its UID in the chosen local context and invokes
virtctl with that context. Kubernetes permissions are evaluated independently.
The final KubeVirt operation addresses an instance by name. A replacement
between the identity check and connection is still possible. Copied commands
are also name-based and skip the helper's identity check.

## Optional SSH and RDP web gateways

Cluster Desk opens an independently authenticated browser client in a new tab.
For example, configure SSH and RDP connections in
[Apache Guacamole](https://guacamole.apache.org/doc/gug/using-guacamole.html).
The gateway must reach the appropriate guest service. Grant its users access
there. Cluster Desk does not implement SSH/RDP transport, forward its login,
install the gateway or open guest ports. Disabling a Cluster Desk role does
not revoke separate gateway access.

1. Create the connection in the gateway. Check access with a normal user.
2. Copy its permanent HTTPS connection URL. Use a public locator that still
   requires authentication. Never include passwords, signed links, tokens or
   anonymous sharing URLs. Links are visible to readers of the VM inventory
   and in the deployment configuration.
3. Read the identity with
   `kubectl -n lab get vm example -o jsonpath='{.metadata.uid}'`.
4. Add the mapping to Helm values and roll out the configuration. Either
   protocol can be omitted. Replace these example values with your own.

```yaml
guestGateways:
  - namespace: lab
    name: example
    uid: "replace-with-vm-uid"
    ssh: "https://access.example.org/guacamole/#/client/SSH_CONNECTION_ID"
    rdp: "https://access.example.org/guacamole/#/client/RDP_CONNECTION_ID"
```

Without Helm, set `CLUSTERDESK_GUEST_GATEWAYS` to the equivalent JSON array
and restart the application. Empty configuration is the default. Invalid
entries, duplicate identities, user information and query parameters are
rejected. A replacement VM needs a new mapping. Keep the gateway's target
and access rules current as guest addresses change. Test both the allowed
and denied user paths at the gateway before offering links to operators.

## Qualification on main after RC2

On disposable ARM64 and AMD64 guests, Chromium connected to both consoles,
disconnected and reconnected. The serial terminal displayed the guest's boot
marker. The graphical session opened a framebuffer, accepted display changes
and exercised fullscreen and Escape. A separate pod read the same boot marker
through a ClusterIP. See the [repeatable test](milestone-testing.md#guest-connectivity-and-console-reconnect).

The workstation test used a disposable AMD64 guest, the real kubectl and
virtctl clients, an automated confirmation for that fixture and a test viewer
that read the VNC greeting. The macOS bundle built and passed local signature
verification. Desktop registration, interactive native rendering and a real
Linux desktop remain unverified. Browser tests cover configured gateway
links and mobile settings. An authenticated SSH or RDP session still needs
a configured gateway and suitable guest.
