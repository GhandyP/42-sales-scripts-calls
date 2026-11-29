# 42 — Sales scripts and calls

## Goal

Create a sales call script from supplied customer facts and approved objections without inventing claims or making a live call.

This is a standalone, single-user prototype for preparing calls, not placing them. Go `net/http` serves HTML templates with a small JavaScript layer for citation highlighting. Google ADK runs the Gemini drafting and support-check stages. There are no accounts, shared workspaces, CRM integrations, public deployment, or automatic calls or recording. Loading the page does not call Gemini.

## Run locally

Use Go 1.26.6 or newer. The module pins Google ADK v2.5.0; Go resolves it from `go.mod`. A fresh checkout may need to download Go modules and, if automatic toolchain selection is enabled, a compatible toolchain.

Set these environment variables for the **server process** before starting it:

- `GOOGLE_API_KEY`: your Gemini API key. Keep it out of source, Git, browser code and form fields.
- `GEMINI_MODEL`: the ID of a Gemini model available to your key that supports function calling. There is no default model.

From the repository root, run `go run .` and open <http://127.0.0.1:8080/>. The server listens only on that loopback address and refuses to start if either setting is missing. The normal executable needs configuration; the credential-free checks below use an injected fake instead.

## What leaves your machine

Enter customer facts, a call objective and approved playbook text. `POST /generate` checks the loopback origin before parsing the form, then validates the brief and the consent checkbox before invoking generation. Consent starts unchecked and applies only to that submission, not later requests. It covers both stages:

1. **Drafting:** Gemini receives the customer facts and call objective. The full playbook is indexed locally for this request; the read-only ADK `search_playbook` tool gives Gemini exact excerpts it retrieves from that index. The tool cannot read other requests or external sources.
2. **Support verification:** If the draft passes the local JSON, structure and citation checks, Gemini receives the customer facts, objective, generated draft and retrieved excerpts for a separate support check.

The app does not log or persist request content. It uses in-memory sessions and sends `Cache-Control: no-store`, but input and output can appear in the rendered response. This does not guarantee that your browser forgets the page or that Google does not retain submitted data. Loopback access does not mean offline processing. Use synthetic data for demos; submit only material you are authorized to share with Google.

## Review the draft

The script includes an opening, questions, objection responses, claims and stop conditions. Claims and objection responses must cite retrieved evidence. Search matches terms, not meaning; a valid ID links to a passage but does not prove that the passage supports the wording. The generation service is written to withhold a draft on malformed output, invalid citations or an unsuccessful support check. That check is another model judgment, not a guarantee of accuracy or approval, and the generation path remains runtime-unverified. Read every cited passage and verify statements and stop conditions yourself before using any draft.

## Synthetic portfolio walkthrough

The [screenshot walkthrough](docs/screenshots/README.md) follows a fictional onboarding call from the empty brief through a draft and its evidence cues, with a narrow-screen view. These are actual Chromium captures of the app with a fake generator, not design mockups or live Gemini output. See [DESIGN.md](DESIGN.md) for the promptbook direction and observed browser checks.

## Credential-free web checks

From the repository root, with the compatible toolchain and modules available:

```bash
go test -mod=readonly ./internal/web -count=1
```

To separate compile time from test execution, as in the recorded HTTP check:

```bash
(
  set -e
  scratch="$(mktemp -d)"
  trap 'rm -f -- "$scratch/web.test"; rmdir -- "$scratch"' EXIT
  go test -mod=readonly -c -o "$scratch/web.test" ./internal/web
  "$scratch/web.test" -test.v -test.count=1
)
```

Neither web command needs Google credentials or makes live Gemini calls. With dependencies already cached, `GOPROXY=off` can be set for the Go command to disable module proxy lookups.

| Evidence | Observed result and scope |
| --- | --- |
| L155 | An offline compile and execution of the web test binary passed **9 HTTP/web tests** with no Gemini calls, including 14 origin subcases. |
| L161 | **8 synthetic browser check groups** passed in Chromium against a loopback fake-backed fixture. The ignored `.atl` driver and fixture are local artifacts, not committed dependencies or a runnable browser recipe on a clean clone. |
| L163 | Independent V1 confirmation covered the origin guard and both stages of the consent notice using the code and scoped HTTP/browser evidence. It was not a new test run or full-suite signoff. |
| L122/L123 | The current full-suite attempt (`go test ./... -count=1` in the recorded offline environment) timed out after 30 seconds without test-package results. T3 was abandoned, not completed; the generation path and live grounding remain unverified. No live Gemini smoke was run. |

The evidence labels refer to the local verification log. The scoped checks do not establish full integration verification.
