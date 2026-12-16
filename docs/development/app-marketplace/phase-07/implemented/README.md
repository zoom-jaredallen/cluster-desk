# Guided Marketplace · Rendered evidence

[Impeccable findings](critique.md) · [Keynote Critique and retests](keynote.md) · [Phase record](../../phase-07.md)

The real Cluster Desk shell ran with synthetic responses. The screenshots show the Jellyfin fixture, including a synthetic quality control and a verified example address. The catalog candidate can have different inputs. The Plex browser case uses a mismatched launcher identity and expects private connection instructions instead.

| Stage | Desktop | Phone |
|---|---|---|
| discover | [Light](discover-1440-light.png) · [Dark](discover-1440-dark.png) | [Light](discover-390-light.png) · [Dark](discover-390-dark.png) |
| details | [Light](details-1440-light.png) · [Dark](details-1440-dark.png) | [Light](details-390-light.png) · [Dark](details-390-dark.png) |
| setup | [Light](setup-1440-light.png) · [Dark](setup-1440-dark.png) | [Light](setup-390-light.png) · [Dark](setup-390-dark.png) |
| review | [Light](review-1440-light.png) · [Dark](review-1440-dark.png) | [Light](review-390-light.png) · [Dark](review-390-dark.png) |
| failed | [Light](failed-1440-light.png) · [Dark](failed-1440-dark.png) | [Light](failed-390-light.png) · [Dark](failed-390-dark.png) |
| ready | [Light](ready-1440-light.png) · [Dark](ready-1440-dark.png) | [Light](ready-390-light.png) · [Dark](ready-390-dark.png) |

## Fix verification

- F1 and F9. The ready view gives Open priority only for a verified address. The alternative uses a live, namespace-bound observation of a single HTTP Service. Negative tests cover an unrelated UID, UDP, changed port and nonprivate exposure. No proxy or shell runs in Cluster Desk.
- F2 and F4. The browser changed stages and returned to the existing claim, then recovered through History from an explicitly denied operation. Review receives the matching predecessor. A lost response retries the exact original confirmation without relying on secure-context-only browser APIs.
- F3, F6, F10 and F11. Checked provenance, human-readable settings, disabled unsupported audiences, separate writable settings and read-only library, storage help, replacement and invalidation. The final action requires no typed name.
- F5, F7, F8 and F12. Results keep architecture, state and scope on phones with a linked accessible description. Catalog tests verify case-insensitive publisher search and categories from later pages. The index returns up to 64 sorted labels. Rechecked the Requirements label in the side panel.
- Ran four browser cases in the compiled shell. Jellyfin captured six states in two themes at both 390 and 1440, with axe-core 4.14.1 scoped to the guided content and no violations returned. Verified document width at 320, 390, 430, 768, 1024, 1366, 1440, 1920, 2560, 3440, 3840 and 5120. Plex used touch and Stirling PDF used double density. No claim of whole-app accessibility conformance.

Run from `web` after `npm ci` and `npm run build`. Point `GUIDE_CAPTURE` to an existing scratch directory and `GUIDE_AXE` to a local axe-core 4.14.1 browser script to include the capture and automated accessibility matrix.

```sh
node --test --test-name-pattern='Guided catalog' tests/browser.test.mjs
```
