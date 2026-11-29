package generation

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"

	"github.com/GhandyP/42-sales-scripts-calls/internal/sales"
)

const (
	consentRequiredError    = "explicit consent is required for each generation"
	generationFailedError   = "generation failed; no draft was returned"
	invalidDraftError       = "draft was not valid JSON"
	invalidStructureError   = "draft failed structural validation"
	verificationFailedError = "support verification failed; no draft was returned"
	unsupportedDraftError   = "draft could not be supported by the supplied evidence"
)

// Draft is the untrusted structured response and request-scoped evidence
// returned by the drafting backend.
type Draft struct {
	JSON     string
	Evidence []sales.EvidencePassage
}

// Result is returned only after strict parsing, citation validation, and the
// semantic support gate all succeed.
type Result struct {
	Script   sales.SalesScript
	Evidence []sales.EvidencePassage
}

// Drafter and SupportVerifier are separate seams so tests and deployments can
// independently control script generation and semantic support checking.
type Drafter interface {
	Draft(context.Context, sales.CallBrief) (Draft, error)
}

type SupportVerifier interface {
	Verify(context.Context, sales.CallBrief, sales.SalesScript, []sales.EvidencePassage) (bool, error)
}

// Service validates each transient request and withholds the draft until both
// structural and semantic checks pass.
type Service struct {
	drafter  Drafter
	verifier SupportVerifier
}

func NewService(drafter Drafter, verifier SupportVerifier) (*Service, error) {
	if drafter == nil {
		return nil, errors.New("drafting backend is required")
	}
	if verifier == nil {
		return nil, errors.New("support verifier is required")
	}
	return &Service{drafter: drafter, verifier: verifier}, nil
}

// Generate performs one consent-scoped generation request. Consent is never
// retained between calls; it covers the drafting and verification stages of
// this single request as described by the UI notice.
func (service *Service) Generate(ctx context.Context, brief sales.CallBrief, consent bool) (Result, error) {
	if !consent {
		return Result{}, errors.New(consentRequiredError)
	}
	if err := brief.Validate(); err != nil {
		return Result{}, err
	}

	draft, err := service.drafter.Draft(ctx, brief)
	if err != nil {
		return Result{}, errors.New(generationFailedError)
	}

	script, err := decodeStrict[sales.SalesScript](draft.JSON)
	if err != nil {
		return Result{}, errors.New(invalidDraftError)
	}
	if err := script.ValidateStructure(draft.Evidence); err != nil {
		return Result{}, errors.New(invalidStructureError)
	}

	verified, err := service.verifier.Verify(ctx, brief, cloneScript(script), cloneEvidence(draft.Evidence))
	if err != nil {
		return Result{}, errors.New(verificationFailedError)
	}
	if !verified {
		return Result{}, errors.New(unsupportedDraftError)
	}

	return Result{Script: script, Evidence: cloneEvidence(draft.Evidence)}, nil
}

func decodeStrict[T any](input string) (T, error) {
	var value T
	if err := rejectDuplicateJSONKeys(input); err != nil {
		return value, err
	}

	decoder := json.NewDecoder(strings.NewReader(input))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&value); err != nil {
		return value, err
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return value, errors.New("multiple JSON values")
		}
		return value, err
	}
	return value, nil
}

func rejectDuplicateJSONKeys(input string) error {
	decoder := json.NewDecoder(strings.NewReader(input))
	if err := scanJSONValue(decoder); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		if err == nil {
			return errors.New("multiple JSON values")
		}
		return err
	}
	return nil
}

func scanJSONValue(decoder *json.Decoder) error {
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	delimiter, isContainer := token.(json.Delim)
	if !isContainer {
		return nil
	}

	switch delimiter {
	case '{':
		seen := make(map[string]struct{})
		for decoder.More() {
			keyToken, err := decoder.Token()
			if err != nil {
				return err
			}
			key, ok := keyToken.(string)
			if !ok {
				return errors.New("invalid JSON object key")
			}
			if _, exists := seen[key]; exists {
				return errors.New("duplicate JSON object key")
			}
			seen[key] = struct{}{}
			if err := scanJSONValue(decoder); err != nil {
				return err
			}
		}
		closing, err := decoder.Token()
		if err != nil {
			return err
		}
		if closing != json.Delim('}') {
			return errors.New("invalid JSON object")
		}
	case '[':
		for decoder.More() {
			if err := scanJSONValue(decoder); err != nil {
				return err
			}
		}
		closing, err := decoder.Token()
		if err != nil {
			return err
		}
		if closing != json.Delim(']') {
			return errors.New("invalid JSON array")
		}
	default:
		return errors.New("unexpected JSON delimiter")
	}
	return nil
}

func cloneEvidence(evidence []sales.EvidencePassage) []sales.EvidencePassage {
	return append([]sales.EvidencePassage(nil), evidence...)
}

func cloneScript(script sales.SalesScript) sales.SalesScript {
	cloned := script
	cloned.Questions = append([]string(nil), script.Questions...)
	cloned.StopConditions = append([]string(nil), script.StopConditions...)
	cloned.Claims = make([]sales.ScriptText, len(script.Claims))
	for i, claim := range script.Claims {
		cloned.Claims[i] = claim
		cloned.Claims[i].EvidenceIDs = append([]string(nil), claim.EvidenceIDs...)
	}
	cloned.Objections = make([]sales.ObjectionResponse, len(script.Objections))
	for i, objection := range script.Objections {
		cloned.Objections[i] = objection
		cloned.Objections[i].Response.EvidenceIDs = append([]string(nil), objection.Response.EvidenceIDs...)
	}
	cloned.Opening.EvidenceIDs = append([]string(nil), script.Opening.EvidenceIDs...)
	return cloned
}
