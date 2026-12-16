# Lifecycle decision

[Compare all three](index.html) · [A · Guided maintenance](A/index.html) · [B · Compare revisions](B/index.html) · [C · Recovery journal](C/index.html)

**Selected on 17 December 2026.** The owner chose A · Guided maintenance for Phase 8 and asked to plan a Jellyfin update and inspect changes to data and access. Discover keeps its existing design. The owner previously selected Design A for Phase 7 installation. Its light and dark themes and the home-lab scope carry forward here. The working example is an incompatible Jellyfin upgrade followed by a restore into a separate namespace, playback verification and removal of only the failed original.

The implemented review starts at the observed installation. See the [implementation and remaining gates](../phase-08.md#implementation). The four stages suit an operator who seldom needs to restore an app. B keeps changes and storage evidence near the decision. C favors the event sequence when reconstructing an incident. The drafts are local simulations. No lifecycle writes or rollout are enabled.
