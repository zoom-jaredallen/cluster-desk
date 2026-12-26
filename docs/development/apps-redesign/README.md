# Cluster Desk Apps review

Open [the interactive comparison](index.html) in a browser. Keep this directory together. The demo works offline. The bottom review controls replace the Recent tasks bar for this exercise.

| Design | Best fit | Trade-off |
| --- | --- | --- |
| [A · Sections](a.html) | Launch a familiar app from its usual place. Collapse a group or switch to All apps to see each app once. | Showing every group can involve more scrolling. |
| [B · Folders](b.html) | Recognise a collection from its first four icons and drill into it. | Finding an app inside a collection takes another click. |
| [C · Directory](c.html) | Switch groups often or check a namespace before launching. | The extra navigation takes room away from the app grid. |

Start with A. The recent strip can change after each launch while the main tiles stay in place. One app can appear in multiple personal groups without changing its namespace or duplicating an installation.

## Try the same tasks in each design

1. Open Seerr and return to Apps. Confirm Seerr appears first in **Recently used**. Select **View all** to see the history.
2. Create a group called **Family** and select Jellyfin and Seerr. Switch designs in the bottom bar. Open the group or select the three dots to edit it.
3. Open an app’s menu and choose **Manage groups**. Change membership or pin an app. Delete the group and find the app again in All apps.
4. Press `/` to search. Try a namespace filter, name sorting and list view. Use the sun or moon control to switch themes.
5. Select **Seerr only** in the bottom bar. Under **Other installations**, choose **Jellyfin → Add address → Use sample address → Review → Save shortcut**. Compare this with Renovate and Valkey, which have no web launcher.
6. Select **Empty library** to try a shortcut or the sample Marketplace. Use the reset icon to restore the selected sample.

## Boundaries

All installations, destinations, history and permissions are illustrative. Launches show a local destination preview. The start page preference, shortcuts and groups are local demo data. Use fictional URLs. Browser storage for local files varies. Switching designs in the same tab preserves changes. The rest of the Cluster Desk shell provides context only.

The prototypes use the existing launcher and theme conventions and make no requests to a cluster. Adding shortcuts here does not establish reachability. A real implementation would need per-user, per-cluster storage, permission checks, stable installation identities and the existing URL validation. The Marketplace home screen is outside the redesign.

## Artwork and checks

- The navigation mark, theme, app emblems and six launcher SVGs come from Cluster Desk. Interface icons are from [Lucide](assets/lucide.LICENSE).
- The [catalogue artwork and notices](assets/README.md) and [source manifest](artwork.json) come from cluster-desk-apps at `ade9074`. Generic symbols represent installations without a suitable mark.
- [Seerr icon](https://github.com/seerr-team/seerr/blob/develop/public/os_icon.svg) by the Seerr contributors, [MIT notice](assets/seerr.LICENSE). [Jellyfin icon](https://github.com/jellyfin/jellyfin-ux/blob/master/branding/SVG/icon-transparent.svg) by the Jellyfin contributors, [CC BY-SA 4.0](https://creativecommons.org/licenses/by-sa/4.0/). The Seerr SVG is unchanged. Only trailing spaces in the Jellyfin license comment were removed. Marks identify the respective projects.
- Checked the local prototypes with Chromium in both themes from 320 to 5120 CSS pixels, including a 2560-pixel layout at double pixel density. Exercised launch history, membership, editing, search, filtering, pinning, sorting, empty states and the address workflow. This review covers sample interactions only.
