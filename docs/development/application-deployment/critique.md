# Would you trust this button?

[Compare the originals](index.html) · [Try the revised form](refined.html)

**Keep one deployment journey.** Start with the application. Let the operator enter from an image, an application list or a template. Carry their selections into the same review, progress and recovery views. Choosing how to start should never require learning a second way to finish.

The brief is simple. Deploy Fieldnotes privately in garden, confirm that it responds and repeat in studio without sharing data. A successful interface lets the operator answer three questions before clicking Deploy. Where will it run? Which data will it touch? Who can reach it?

## A · Images

The first useful fact is that version 1.8 supports ARM64 and AMD64 while 1.7 needs AMD64. The design makes you piece that together across tag rows and an evidence panel. The current screen spends more space describing the registry than helping you choose the software.

**Keep** the side-by-side choice when inspecting a repository. **Change** the primary message to “1.8 supports all four workers. 1.7 supports one.” Label this as architecture compatibility. A cached digest says nothing about available capacity or pull permission. Put the digest and cache coverage one click away. Let the button say “Deploy 1.8” and keep the current consumer distinct from the new target.

## B · Application form

The familiar Applications entry is the best foundation. “Add with form” describes the interface. “Deploy application” describes the outcome. The original presents eight fields plus two evidence panels. The operator has to remember the target while scrolling to an action below the fold. The oversized form gives a routine port the same emphasis as the claim that contains existing data.

**Keep** the destination and image visible together. **Change** the rest to editable summaries. Expand missing bindings and incompatible settings at the point of decision. Keep the existing data and private access consequences visible during review. Allow only safe defaults. Never infer that a previously used claim is appropriate in a new namespace.

## C · Private templates

A template earns its place on the second deployment. The most important information is what changes when you use it. A revision picker and a permanent comparison make the operator do that work. The phrase “Use revision 2” leaves the destination and storage consequences unclear.

**Keep** immutable revisions and deliberate rebinding. **Change** the main view to “Use Fieldnotes in studio” with two short groups. “Kept” includes the pinned build, replica count and mount path. “Choose again” includes destination-specific data and credentials. Make revision comparison available on demand. A changed registry tag must never silently update a pinned template.

## The moment that matters

The changed-tag screen is the best idea in the originals. It begins with “Nothing was created.” Preserve that. Show the reviewed and new digests side by side, label any compatibility change and require a new decision. Successful admission of the old build must never look like approval of its replacement.

After a denied Service request, preserve the running Deployment and offer review of the missing Service alone. Show “Not created” until it exists. On success, name the application, namespace, network scope and check result. A private HTTP check from inside the cluster cannot prove reachability from the operator’s laptop. Keep the application visible when the operator returns to the inventory.

## Rendered comparison

Chrome at 390 × 844 CSS pixels, light theme, default sample settings. Measurements begin at the top of the configuration screen after entry. The prototype comparison header contributes to total height.

| Design | Initially visible form fields | Top of Review deployment |
| --- | ---: | ---: |
| [A · Images](a.html) | 8 | 1,969 px |
| [B · Application form](b.html) | 8 | 2,031 px |
| [C · Templates](c.html) | 8 | 1,892 px |
| [Revised B](refined.html) | 2 | 649 px |

The revision assumes a known app with a prefilled name and synthetic bindings. The change in height measures this scenario only. An arbitrary image still needs an editable name, safe input validation and a genuine empty state. The remaining test is whether someone unfamiliar with the lab can identify the target and data consequences without help.

## Independent critique and retest

Two independent Impeccable assessments covered A, B and C in Chrome. The first assessed the operator journey and the second ran the detector and exercised the screens. The initial heuristic totals were 27/40, 28/40 and 26/40 respectively. These are design judgments before correction. They are not user study results. Keynote Critique was unavailable.

| Priority | Observation | Correction and evidence |
| --- | --- | --- |
| High · all | The retry screen claimed endpoints before Service creation. | Show “Not created”. Retested the denied request and Service-only retry. |
| High · all | Changing replicas swallowed Tab and the first Review click. | Update capacity in place. Retested Tab to architecture and Review with three replicas. |
| High · C | Back changed the displayed defaults of an immutable revision. | Separate the source from the draft. Retested changing the tag and replicas, then Back. Labeled the comparison direction. |
| Medium · A | The current consumer competed with the create action. | Separated the action and placed platform evidence before it. |
| Medium · B | A phone heading detached “Replicas Access” from the values. | Removed the orphaned row. Attached readiness to the application. |
| Medium · all | The platform error appeared far below the setting. | Moved it to the architecture control and blocked the mismatch. |
| Medium · all | Reuse lost the saved copy on Back. | Retested return to the saved copy in all originals. The revised form keeps the application inventory for the life of the sample. |
| Medium · all | Long forms buried the next action. | Retested the revised form at 320, 390, 640 and 1360 px in both themes. Keyboard activation, changed tag, Service recovery, HTTP check and two-namespace reuse passed without page errors or failed requests. |

The detector also flagged theme token and font differences against the compact design map. The comparison retains the existing theme. All deployments, responses and permissions here are synthetic. No physical phone, screen reader, live cluster or independent review of the revision is claimed.
