# Synthetic portfolio walkthrough

These are actual Chromium captures of the rendered app, refreshed in the loopback DevTools legibility run (L167 in the local verification log). The test fixture injected a fake generator. No screenshots are design comps, no customer data or secrets were used, and no live Gemini call was made. Northstar Freight, pricing, and policy statements in the demo are fictional examples, not offers or compliance claims.

## 1. Prepare the brief

Start with the blank workspace. The synthetic brief describes a 12-person operations team exploring a Q2 rollout. Its call objective is to clarify onboarding, seat pricing, and security sign-off; the supplied playbook covers those topics. The notice explains both Gemini stages in normal use, and the unchecked box requires a new decision for each submission. This demo submits to the fake only.

![Empty desktop workspace with the brief, consent notice, draft placeholder and evidence rail](synthetic-workspace.png)

*Desktop workspace: the consent notice and unchecked box are visible before any draft is requested.*

## 2. Read the draft against the playbook

Follow `playbook-001` to connect the onboarding wording in the opening and claims to the source passage. Then review the pricing and security responses and the stop conditions: do not commit to a discount or unsupported certification.

![Synthetic draft with the onboarding excerpt and its citing sections highlighted](synthetic-draft.png)

*Desktop result: the selected excerpt and the parts of the draft citing it are both marked; consent is unchecked again.*

## 3. Inspect the narrow layout

![Narrow result with the brief, draft and evidence stacked in order](synthetic-mobile.png)

*Narrow result: the same synthetic brief, draft and evidence stack vertically, with consent still beside the action it gates.*
