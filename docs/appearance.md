# Themes and branding

## Choose your theme

Open **Settings → Preferences → Appearance**. Choose **Follow default** to follow the installation or select an approved theme by name. When only one theme is approved, its name appears beside the mode controls. Choose **System**, **Light** or **Dark** independently. System tracks your device while the page stays open.

Personal accounts save choices with the account. For a shared login, the browser stores them separately for each cluster and login. If browser storage is blocked, a browser-only choice lasts until reload. Use the header controls when your login has no Preferences page.

The same theme covers Cluster Desk pages, Marketplace controls, installed workspaces that use the host colors, and the console frame. Guest displays, application output, project artwork and separate sites launched by **Open application** keep their own appearance.

## Publish a shared theme

Application administrators manage the installation in **Settings → Appearance → Themes**. All eleven presets start approved, with Classic as the default. Choose **Neon Circuit** for cyan actions, magenta links and violet panels. [Compare all eleven presets in light and dark](development/theme-pairs.svg).

1. Choose **Create theme** to start from the default, or **Duplicate** beside any theme. Presets stay intact. You can keep up to 20 custom themes, including unapproved ones.
2. Give the theme a unique name. Pick a primary color or paste a six-digit hex value such as `#007899`. Adjust navigation and surface tint if needed. Check both previews and use **Fine-tune** for individual changes. Resolve contrast warnings before saving.
3. Select **Approve for everyone** to add the theme to the user list. Leave it unchecked to keep it available only to administrators. Choose **Save draft**. The draft stays in this page until you publish. Leaving the page can discard it.
4. To use the new theme at sign-in and for people following the default, select **Default** beside the approved theme. To withdraw a default, choose its replacement first. People whose theme is withdrawn fall back to the default and retain their display mode.
5. Choose **Review changes**, check the approval list, default and branding, then **Publish changes** within five minutes. If another administrator publishes first, reload and review against the new settings. Reload other devices to see the latest choices.

## Change the installation identity

In **Settings → Appearance → Branding**, enter a display name of 1–40 characters. Choose static PNG files for the logo and favicon. Use a logo up to 512 × 512 pixels and 256 KiB. Use a square favicon 32–256 pixels across and up to 64 KiB. Check both backgrounds and publish through the same review.

The name, logo and browser icon are public at sign-in. Leave sensitive information out of them. The server decodes and re-encodes uploads. A browser may keep the previous tab icon until reload. Kubernetes resource names, CLI commands, audit identifiers and ownership checks stay unchanged.

## Recover the appearance

**Use Classic in this editor** changes just your editing view. To undo unpublished work, choose **Discard changes**. To reset the installation, choose **Restore factory appearance** and review the result. **Publishing this reset deletes every custom theme**, approves all presets and restores Classic and the original branding.

In-memory settings are lost on restart. On persistent installations, the settings backup includes the shared themes and branding. Restoring an older backup without them restores factory appearance. Keep a pre-upgrade backup for downgrades because earlier versions can reject archives containing the new settings record.
