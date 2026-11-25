package generation

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/GhandyP/42-sales-scripts-calls/internal/sales"
)

type fakeDrafter struct {
	draft     Draft
	err       error
	calls     int
	seenBrief sales.CallBrief
}

func (f *fakeDrafter) Draft(_ context.Context, brief sales.CallBrief) (Draft, error) {
	f.calls++
	f.seenBrief = brief
	return f.draft, f.err
}

type fakeVerifier struct {
	supported    bool
	err          error
	calls        int
	seenBrief    sales.CallBrief
	seenScript   sales.SalesScript
	seenEvidence []sales.EvidencePassage
}

func (f *fakeVerifier) Verify(_ context.Context, brief sales.CallBrief, script sales.SalesScript, evidence []sales.EvidencePassage) (bool, error) {
	f.calls++
	f.seenBrief = brief
	f.seenScript = script
	f.seenEvidence = evidence
	return f.supported, f.err
}

func fixture(t *testing.T) (sales.CallBrief, sales.SalesScript, *fakeDrafter, *fakeVerifier) {
	t.Helper()
	brief := sales.CallBrief{CustomerFacts: "Customer requested billing details.", Objective: "Clarify the approval process.", ApprovedPlaybook: "Refunds require manager approval."}
	script := sales.SalesScript{
		Opening:        sales.ScriptText{Text: "You requested billing details."},
		Questions:      []string{"What do you need clarified?"},
		Claims:         []sales.ScriptText{{Text: "Refunds require manager approval.", EvidenceIDs: []string{"playbook-001"}}},
		Objections:     []sales.ObjectionResponse{{Objection: "Can you guarantee a refund?", Response: sales.ScriptText{Text: "Refunds require manager approval.", EvidenceIDs: []string{"playbook-001"}}}},
		StopConditions: []string{"Stop if the customer declines."},
	}
	encoded, err := json.Marshal(script)
	if err != nil {
		t.Fatal(err)
	}
	drafter := &fakeDrafter{draft: Draft{JSON: string(encoded), Evidence: []sales.EvidencePassage{{ID: "playbook-001", Text: brief.ApprovedPlaybook}}}}
	verifier := &fakeVerifier{supported: true}
	return brief, script, drafter, verifier
}

func TestDecodeStrictRejectsDuplicateJSONKeys(t *testing.T) {
	for _, testCase := range []struct {
		name  string
		input string
	}{
		{name: "verifier supported field", input: `{"supported":false,"supported":true}`},
		{name: "nested object field", input: `{"script":{"opening":"first","opening":"second"}}`},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			got, err := decodeStrict[any](testCase.input)
			if err == nil || got != nil {
				t.Fatalf("decodeStrict accepted duplicate object keys: %#v, %v", got, err)
			}
		})
	}
}

func TestGenerateRejectsMissingConsentBeforeExternalCalls(t *testing.T) {
	brief, _, drafter, verifier := fixture(t)
	service, err := NewService(drafter, verifier)
	if err != nil {
		t.Fatal(err)
	}
	got, err := service.Generate(t.Context(), brief, false)
	if err == nil || err.Error() != "explicit consent is required for each generation" {
		t.Fatalf("error = %v", err)
	}
	if !reflect.DeepEqual(got, Result{}) || drafter.calls != 0 || verifier.calls != 0 {
		t.Fatalf("rejected request produced effects: result=%#v drafter=%#v verifier=%#v", got, drafter, verifier)
	}
}

func TestGenerateRejectsInvalidBriefBeforeExternalCalls(t *testing.T) {
	brief, _, drafter, verifier := fixture(t)
	brief.CustomerFacts = ""
	service, err := NewService(drafter, verifier)
	if err != nil {
		t.Fatal(err)
	}
	got, err := service.Generate(t.Context(), brief, true)
	if err == nil || err.Error() != "customer facts are required" {
		t.Fatalf("error = %v", err)
	}
	if !reflect.DeepEqual(got, Result{}) || drafter.calls != 0 || verifier.calls != 0 {
		t.Fatal("invalid brief reached a backend or produced a draft")
	}
}

func TestGenerateRequiresFreshConsentAndSeparatelyVerifiesFullDraft(t *testing.T) {
	brief, want, drafter, verifier := fixture(t)
	service, err := NewService(drafter, verifier)
	if err != nil {
		t.Fatal(err)
	}
	got, err := service.Generate(t.Context(), brief, true)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Script, want) || !reflect.DeepEqual(got.Evidence, drafter.draft.Evidence) {
		t.Fatalf("result = %#v", got)
	}
	if drafter.calls != 1 || verifier.calls != 1 || drafter.seenBrief != brief || !reflect.DeepEqual(verifier.seenScript, want) || !reflect.DeepEqual(verifier.seenEvidence, got.Evidence) || verifier.seenBrief != brief {
		t.Fatal("separate verification did not receive the complete request, script and evidence")
	}
	got, err = service.Generate(t.Context(), brief, false)
	if err == nil || err.Error() != "explicit consent is required for each generation" || !reflect.DeepEqual(got, Result{}) || drafter.calls != 1 || verifier.calls != 1 {
		t.Fatal("consent leaked between requests")
	}
}

func TestGenerateWithholdsMalformedOrStructurallyInvalidDrafts(t *testing.T) {
	for _, name := range []string{"malformed JSON", "trailing JSON", "unknown field", "unknown citation", "missing stops"} {
		t.Run(name, func(t *testing.T) {
			brief, script, drafter, verifier := fixture(t)
			switch name {
			case "malformed JSON":
				drafter.draft.JSON = "not JSON"
			case "trailing JSON":
				drafter.draft.JSON += " {}"
			case "unknown field":
				drafter.draft.JSON = drafter.draft.JSON[:len(drafter.draft.JSON)-1] + ",\"unexpected\":true}"
			case "unknown citation":
				script.Claims[0].EvidenceIDs = []string{"invented"}
			case "missing stops":
				script.StopConditions = nil
			}
			if name == "unknown citation" || name == "missing stops" {
				encoded, _ := json.Marshal(script)
				drafter.draft.JSON = string(encoded)
			}
			service, err := NewService(drafter, verifier)
			if err != nil {
				t.Fatal(err)
			}
			got, err := service.Generate(t.Context(), brief, true)
			if err == nil || !reflect.DeepEqual(got, Result{}) || drafter.calls != 1 || verifier.calls != 0 {
				t.Fatalf("invalid draft escaped structural gate: result=%#v err=%v draft calls=%d verification calls=%d", got, err, drafter.calls, verifier.calls)
			}
		})
	}
}

func TestGenerateWithholdsUnsupportedClaimsAndObjectionResponses(t *testing.T) {
	for _, name := range []string{"unrelated claim", "unrelated objection response"} {
		t.Run(name, func(t *testing.T) {
			brief, script, drafter, verifier := fixture(t)
			if name == "unrelated claim" {
				script.Claims[0].Text = "All refunds are guaranteed."
			} else {
				script.Objections[0].Response.Text = "All refunds are guaranteed."
			}
			encoded, _ := json.Marshal(script)
			drafter.draft.JSON = string(encoded)
			verifier.supported = false
			service, err := NewService(drafter, verifier)
			if err != nil {
				t.Fatal(err)
			}
			got, err := service.Generate(t.Context(), brief, true)
			if err == nil || err.Error() != "draft could not be supported by the supplied evidence" || !reflect.DeepEqual(got, Result{}) || drafter.calls != 1 || verifier.calls != 1 {
				t.Fatalf("unsupported draft escaped gate: %#v, %v", got, err)
			}
		})
	}
}

func TestGenerateDoesNotExposeBackendErrorsOrPartialDrafts(t *testing.T) {
	for _, stage := range []string{"draft", "verification"} {
		t.Run(stage, func(t *testing.T) {
			brief, _, drafter, verifier := fixture(t)
			want := "generation failed; no draft was returned"
			expectedDrafterCalls, expectedVerifierCalls := 1, 0
			if stage == "draft" {
				drafter.err = errors.New("private customer data and API key")
			} else {
				verifier.err = errors.New("private customer data and API key")
				want = "support verification failed; no draft was returned"
				expectedVerifierCalls = 1
			}
			service, err := NewService(drafter, verifier)
			if err != nil {
				t.Fatal(err)
			}
			got, err := service.Generate(t.Context(), brief, true)
			if err == nil || err.Error() != want || !reflect.DeepEqual(got, Result{}) || drafter.calls != expectedDrafterCalls || verifier.calls != expectedVerifierCalls {
				t.Fatalf("unsafe error/result or backend calls: result=%#v err=%v draft calls=%d verification calls=%d", got, err, drafter.calls, verifier.calls)
			}
		})
	}
}
