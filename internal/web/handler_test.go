package web

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/GhandyP/42-sales-scripts-calls/internal/sales"
)

func TestHomeShowsGeminiNoticeAndConsentCheckbox(t *testing.T) {
	handler := NewHandler(&fakeGenerator{result: validDraftResult()})
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	response := httptest.NewRecorder()

	handler.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("GET / status = %d, want %d; body: %s", response.Code, http.StatusOK, response.Body.String())
	}
	if got := response.Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store", got)
	}
	body := response.Body.String()
	for _, want := range []string{
		`action="/generate"`,
		`name="customerFacts"`,
		`name="objective"`,
		`name="approvedPlaybook"`,
		`name="consent"`,
		"Google Gemini",
		"drafting",
		"support verification",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("GET / body does not contain %q", want)
		}
	}
	if strings.Contains(body, `name="consent" checked`) {
		t.Error("GET / rendered consent as already checked")
	}
}

func TestGenerateRequiresConsentBeforeCallingGenerator(t *testing.T) {
	generator := &fakeGenerator{result: validDraftResult()}
	handler := NewHandler(generator)

	missingConsent := validForm()
	response := postGenerate(handler, missingConsent)
	if response.Code != http.StatusUnprocessableEntity {
		t.Fatalf("POST /generate without consent status = %d, want %d; body: %s", response.Code, http.StatusUnprocessableEntity, response.Body.String())
	}
	if len(generator.calls) != 0 {
		t.Fatalf("generator calls without consent = %d, want 0", len(generator.calls))
	}
	if !strings.Contains(response.Body.String(), "consent") {
		t.Error("missing-consent response does not explain the consent requirement")
	}

	granted := validForm()
	granted.Set("consent", "on")
	response = postGenerate(handler, granted)
	if response.Code != http.StatusOK {
		t.Fatalf("POST /generate with consent status = %d, want %d; body: %s", response.Code, http.StatusOK, response.Body.String())
	}
	if len(generator.calls) != 1 || !generator.calls[0].consent {
		t.Fatalf("generator calls after consent = %#v, want exactly one consented call", generator.calls)
	}

	// Consent must be supplied again for the next request; it is not retained.
	response = postGenerate(handler, missingConsent)
	if response.Code != http.StatusUnprocessableEntity {
		t.Fatalf("second POST without consent status = %d, want %d", response.Code, http.StatusUnprocessableEntity)
	}
	if len(generator.calls) != 1 {
		t.Fatalf("generator calls after second request without consent = %d, want 1", len(generator.calls))
	}
}

func TestGenerateRejectsInvalidBriefBeforeCallingGenerator(t *testing.T) {
	generator := &fakeGenerator{result: validDraftResult()}
	handler := NewHandler(generator)
	form := validForm()
	form.Set("customerFacts", " \t\n")
	form.Set("consent", "on")

	response := postGenerate(handler, form)
	if response.Code != http.StatusUnprocessableEntity {
		t.Fatalf("POST /generate with invalid brief status = %d, want %d; body: %s", response.Code, http.StatusUnprocessableEntity, response.Body.String())
	}
	if len(generator.calls) != 0 {
		t.Fatalf("generator calls for invalid brief = %d, want 0", len(generator.calls))
	}
	if !strings.Contains(response.Body.String(), "customer facts are required") {
		t.Errorf("invalid-brief response does not explain the field error: %s", response.Body.String())
	}
}

func TestGenerateRendersEscapedScriptAndEvidenceLinks(t *testing.T) {
	brief := sales.CallBrief{
		CustomerFacts:    "Synthetic customer facts",
		Objective:        "Understand approved requirements",
		ApprovedPlaybook: "Synthetic approved playbook",
	}
	generator := &fakeGenerator{result: DraftResult{
		Script: sales.SalesScript{
			Opening:   sales.ScriptText{Text: "Thanks for <script>reviewing</script> this."},
			Questions: []string{"What does <b>success</b> mean?"},
			Objections: []sales.ObjectionResponse{{
				Objection: "<img src=x onerror=alert(1)>",
				Response: sales.ScriptText{
					Text:        "<em>Use the approved passage</em>.",
					EvidenceIDs: []string{"playbook-001"},
				},
			}},
			Claims: []sales.ScriptText{{
				Text:        "<strong>Only this supported claim</strong>.",
				EvidenceIDs: []string{"playbook-001"},
			}},
			StopConditions: []string{"Stop if <i>evidence</i> is missing."},
		},
		Evidence: []sales.EvidencePassage{{
			ID:   "playbook-001",
			Text: "Approved <script>evidence text</script>.",
		}},
	}}
	handler := NewHandler(generator)
	form := url.Values{
		"customerFacts":    {brief.CustomerFacts},
		"objective":        {brief.Objective},
		"approvedPlaybook": {brief.ApprovedPlaybook},
		"consent":          {"on"},
	}

	response := postGenerate(handler, form)
	if response.Code != http.StatusOK {
		t.Fatalf("POST /generate status = %d, want %d; body: %s", response.Code, http.StatusOK, response.Body.String())
	}
	body := response.Body.String()
	for _, want := range []string{
		"&lt;script&gt;reviewing&lt;/script&gt;",
		"&lt;strong&gt;Only this supported claim&lt;/strong&gt;.",
		"Approved &lt;script&gt;evidence text&lt;/script&gt;.",
		`href="#evidence-playbook-001"`,
		`id="evidence-playbook-001"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("generated page does not contain %q", want)
		}
	}
	for _, unsafe := range []string{"<script>", "<strong>", "<img src=x", "<em>"} {
		if strings.Contains(body, unsafe) {
			t.Errorf("generated page contains unescaped HTML %q", unsafe)
		}
	}
	if len(generator.calls) != 1 {
		t.Fatalf("generator call count = %d, want 1", len(generator.calls))
	}
	if got := generator.calls[0].brief; got != brief {
		t.Errorf("generator received brief %#v, want %#v", got, brief)
	}
	if !generator.calls[0].consent {
		t.Error("generator did not receive the current request's consent")
	}

	// A new GET starts without the preceding request's facts or generated draft.
	getResponse := httptest.NewRecorder()
	handler.ServeHTTP(getResponse, httptest.NewRequest(http.MethodGet, "/", nil))
	if getResponse.Code != http.StatusOK {
		t.Fatalf("fresh GET / status = %d, want %d", getResponse.Code, http.StatusOK)
	}
	for _, priorRequestData := range []string{brief.CustomerFacts, "Thanks for", "Only this supported claim"} {
		if strings.Contains(getResponse.Body.String(), priorRequestData) {
			t.Errorf("fresh GET / retained prior request data %q", priorRequestData)
		}
	}
}

func TestGenerateHidesBackendErrorsAndPartialDrafts(t *testing.T) {
	generator := &fakeGenerator{
		result: DraftResult{Script: sales.SalesScript{Opening: sales.ScriptText{Text: "partial-private-draft"}}},
		err:    errors.New("customer-record-secret api-key-secret"),
	}
	handler := NewHandler(generator)
	form := validForm()
	form.Set("consent", "on")

	response := postGenerate(handler, form)
	if response.Code != http.StatusBadGateway {
		t.Fatalf("POST /generate backend failure status = %d, want %d; body: %s", response.Code, http.StatusBadGateway, response.Body.String())
	}
	body := response.Body.String()
	for _, privateValue := range []string{"customer-record-secret", "api-key-secret", "partial-private-draft"} {
		if strings.Contains(body, privateValue) {
			t.Errorf("failure response disclosed %q", privateValue)
		}
	}
	if !strings.Contains(body, "No draft was returned") {
		t.Errorf("failure response lacks a safe no-draft message: %s", body)
	}
	if len(generator.calls) != 1 {
		t.Errorf("generator call count = %d, want 1", len(generator.calls))
	}
}

func TestGenerateRequiresSameLoopbackOrigin(t *testing.T) {
	const local = "http://127.0.0.1:8080"
	for _, tc := range []struct {
		name, target, metadata string
		origins                []string
		forwarded              bool
		allowed                bool
	}{
		{name: "same origin", target: local, origins: []string{local}, metadata: "same-origin", allowed: true},
		{name: "localhost without metadata", target: "http://localhost", origins: []string{"http://localhost"}, allowed: true},
		{name: "TLS IPv6 loopback", target: "https://[::1]:8080", origins: []string{"https://[::1]:8080"}, allowed: true},
		{name: "missing", target: local},
		{name: "opaque", target: local, origins: []string{"null"}},
		{name: "other loopback host", target: local, origins: []string{"http://localhost:8080"}},
		{name: "other port", target: local, origins: []string{"http://127.0.0.1:8081"}},
		{name: "other scheme", target: local, origins: []string{"https://127.0.0.1:8080"}},
		{name: "duplicate", target: local, origins: []string{local, local}},
		{name: "combined", target: local, origins: []string{local + ", " + local}},
		{name: "path", target: local, origins: []string{local + "/"}},
		{name: "unrecognized host", target: "http://workspace.example", origins: []string{"http://workspace.example"}},
		{name: "cross-site metadata", target: local, origins: []string{local}, metadata: "cross-site"},
		{name: "proxy headers", target: local, origins: []string{"https://localhost:8080"}, forwarded: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			generator := &fakeGenerator{result: validDraftResult()}
			form := validForm()
			form.Set("consent", "on")
			body := strings.NewReader(form.Encode())
			request := httptest.NewRequest(http.MethodPost, tc.target+"/generate", body)
			request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			for _, origin := range tc.origins {
				request.Header.Add("Origin", origin)
			}
			if tc.metadata != "" {
				request.Header.Set("Sec-Fetch-Site", tc.metadata)
			}
			if tc.forwarded {
				request.Header.Set("Forwarded", `host="localhost:8080";proto=https`)
				request.Header.Set("X-Forwarded-Host", "localhost:8080")
				request.Header.Set("X-Forwarded-Proto", "https")
			}
			response := httptest.NewRecorder()
			NewHandler(generator).ServeHTTP(response, request)

			if tc.allowed {
				want := generatorCall{brief: sales.CallBrief{
					CustomerFacts: form.Get("customerFacts"), Objective: form.Get("objective"), ApprovedPlaybook: form.Get("approvedPlaybook"),
				}, consent: true}
				if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "Thanks for making time.") {
					t.Errorf("same-origin response status = %d; want 200 and rendered draft", response.Code)
				}
				if len(generator.calls) != 1 || generator.calls[0] != want {
					t.Errorf("same-origin calls = %#v, want one call with the submitted brief and consent", generator.calls)
				}
				return
			}

			if response.Code != http.StatusForbidden || response.Body.String() != "Forbidden\n" {
				t.Errorf("rejected response = %d (generic Forbidden body: %t); want 403 and exact generic body", response.Code, response.Body.String() == "Forbidden\n")
			}
			for _, name := range []string{"customerFacts", "objective", "approvedPlaybook"} {
				if strings.Contains(response.Body.String(), form.Get(name)) {
					t.Errorf("rejected response echoed %s", name)
				}
			}
			if len(generator.calls) != 0 || body.Len() != int(body.Size()) {
				t.Errorf("rejected request caused %d generator calls and consumed %d body bytes; want neither", len(generator.calls), body.Size()-int64(body.Len()))
			}
		})
	}
}

func TestHomeDisclosesGeminiDataByStage(t *testing.T) {
	response := httptest.NewRecorder()
	NewHandler(nil).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8080/", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("GET / status = %d, want 200", response.Code)
	}
	const notice = `<p id="consent-details">For drafting, Google Gemini receives your customer facts and call objective and can retrieve approved excerpts from the playbook you supply. For a separate support verification check, Gemini receives the customer facts, call objective, generated draft, and retrieved excerpts. This app does not save this information. Your confirmation applies to this request only; no call is placed or recorded.</p>`
	if !strings.Contains(response.Body.String(), notice) {
		t.Error("GET / does not disclose the exact data shared with Gemini at each stage")
	}
	if got := response.Header().Get("Referrer-Policy"); got != "same-origin" {
		t.Errorf("Referrer-Policy = %q, want same-origin so the browser can send a non-opaque Origin on form submission", got)
	}
}

type fakeGenerator struct {
	result DraftResult
	err    error
	calls  []generatorCall
}

type generatorCall struct {
	brief   sales.CallBrief
	consent bool
}

func (generator *fakeGenerator) Generate(_ context.Context, brief sales.CallBrief, consent bool) (DraftResult, error) {
	generator.calls = append(generator.calls, generatorCall{brief: brief, consent: consent})
	return generator.result, generator.err
}

func validDraftResult() DraftResult {
	return DraftResult{
		Script: sales.SalesScript{
			Opening:        sales.ScriptText{Text: "Thanks for making time."},
			Questions:      []string{"What would you like to accomplish?"},
			Objections:     []sales.ObjectionResponse{{Objection: "What about evidence?", Response: sales.ScriptText{Text: "Use the approved passage.", EvidenceIDs: []string{"playbook-001"}}}},
			Claims:         []sales.ScriptText{{Text: "A supported claim.", EvidenceIDs: []string{"playbook-001"}}},
			StopConditions: []string{"Stop if the approved playbook does not support a claim."},
		},
		Evidence: []sales.EvidencePassage{{ID: "playbook-001", Text: "The product supports the approved use."}},
	}
}

func validForm() url.Values {
	return url.Values{
		"customerFacts":    {"Synthetic customer facts"},
		"objective":        {"Understand approved requirements"},
		"approvedPlaybook": {"Synthetic approved playbook"},
	}
}

func postGenerate(handler http.Handler, form url.Values) *httptest.ResponseRecorder {
	const origin = "http://127.0.0.1:8080"
	request := httptest.NewRequest(http.MethodPost, origin+"/generate", strings.NewReader(form.Encode()))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	request.Header.Set("Origin", origin)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}
