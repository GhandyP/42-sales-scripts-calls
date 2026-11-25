# Design: sales-call promptbook

The approved [surface brief](.impeccable/surfaces/internal-web-templates-index-html.md) uses a stage manager’s promptbook for a practical task: prepare a conversation and inspect the exact approved passage behind each claim or objection cue. It is a code-led Operate surface (concept seed `e2ac995d`, assigned option 5), not a visual comp.

- **Workspace:** On desktop the brief and consent sit on the left, the draft occupies the center and the source excerpts sit on the right. Before submission the draft and evidence have explicit empty states. On narrow screens the order is brief → draft → evidence, with the notice and checkbox next to generation.
- **Reading hierarchy:** Ink blue (`#152B78`) frames the paper surface (`#F6F7F2`); coral (`#F44F3E`) marks the generation action and lime (`#D8F05B`) marks the active cue. Self-hosted Barlow Condensed SemiBold is used for display headings, with a readable sans for body text and monospace cue IDs. Text labels identify active citations without relying on color alone.
- **Evidence cues:** Selecting a citation highlights its source passage and each script section that cites it. The output is labeled as a draft for human review, not an approved offer. There is no automatic call action.

## Observed browser behavior

In the recorded L161 verification, actual Chromium attached via DevTools ran against a loopback fixture with a fake generator. The eight synthetic functional check groups covered:

1. The two-stage Gemini notice and initially unchecked consent.
2. Missing consent: HTTP 422 with zero fake calls.
3. Invalid input: HTTP 422 with zero fake calls.
4. Native form submission with the fixture’s exact Origin: HTTP 200, one fake call, reset consent, three passages and working citation highlight switching.
5. A sanitized HTTP 502 with no partial draft and reset consent.
6. Keyboard use with Tab, Space and Enter.
7. A 390×844 layout with brief, draft and evidence in order and no horizontal overflow.
8. Requests limited to the fixture origin, with no blocked requests or browser errors observed.

The [screenshots](docs/screenshots/README.md) were refreshed during the subsequent legibility check (L167). L155 separately records nine compiled web tests; L163 independently confirms the origin and disclosure corrections only. This is functional evidence, not full design signoff, a full accessibility audit, or live Gemini verification.

## Static design scan

One Impeccable scan of the HTML template, CSS and JavaScript reported four findings (exit 2). The primary action’s ink-on-coral text was measured at **3.7:1**, below the **4.5:1** requirement for normal text. The scan also flagged 11.52 px text and reported the Inter fallback stack twice. The CSS and JavaScript scans used regex only; these results are not a full audit of the rendered page. A CSS-only correction preserved the promptbook palette and display type. The corrected synthetic Chromium run measured the primary action at **5.07:1** at rest and on keyboard focus and **10.03:1** on hover. Checked UI text measured at least **14 px** on desktop and at 390×844. The native system sans stack replaced Inter; Barlow Condensed headings and monospaced cue IDs remain. The existing functional checks passed and the three captures were refreshed after verification. No second detector scan or full accessibility audit was run.
