package generation

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"sync"

	"github.com/GhandyP/42-sales-scripts-calls/internal/playbook"
	"github.com/GhandyP/42-sales-scripts-calls/internal/sales"
	adkagent "google.golang.org/adk/v2/agent"
	"google.golang.org/adk/v2/agent/llmagent"
	"google.golang.org/adk/v2/model"
	"google.golang.org/adk/v2/model/gemini"
	"google.golang.org/adk/v2/runner"
	"google.golang.org/adk/v2/tool"
	"google.golang.org/genai"
)

const (
	drafterAgentName  = "sales_script_drafter"
	verifierAgentName = "sales_script_support_verifier"
	geminiAppName     = "local-sales-script"
	geminiUserID      = "local-sales-user"
)

const draftInstruction = `Create a reviewable sales call script from the supplied customer facts and objective. Use the search_playbook tool to retrieve approved evidence before making any factual claim or objection response. Do not invent facts, promises, policies, or guarantees. Every claim and objection response must cite one or more exact evidence IDs returned by the tool. Do not make a live call or take an external action. Return only one JSON object with these fields: opening (text and optional evidenceIds), questions (array of strings), objections (array of objection and response objects; response has text and evidenceIds), claims (array of text and evidenceIds), and stopConditions (array of strings).`

const verifierInstruction = `Check whether every factual claim and every objection response in the supplied sales script is supported by its cited passages. Use only the supplied customer facts, objective, script, and evidence passages; do not use outside knowledge. If any claim or objection response is unsupported, misleading, or cites a passage that does not entail it, return supported=false. Otherwise return supported=true. Return only a JSON object with exactly one boolean field named supported.`

// GeminiConfig contains server-side model configuration. APIKey must never be
// sent to the browser, logged, or included in error messages.
type GeminiConfig struct {
	APIKey    string
	ModelName string
}

// geminiBackend implements separate drafting and support-verification stages.
// It is package-private so production callers use the consent-guarded Service.
type geminiBackend struct {
	apiKey    string
	modelName string
}

// NewGeminiService constructs the consent-guarded service backed by Gemini.
// Each stage creates a fresh in-memory ADK runner and session for one call.
func NewGeminiService(config GeminiConfig) (*Service, error) {
	apiKey := strings.TrimSpace(config.APIKey)
	modelName := strings.TrimSpace(config.ModelName)
	if apiKey == "" {
		return nil, errors.New("Gemini API key is required")
	}
	if modelName == "" {
		return nil, errors.New("Gemini model name is required")
	}
	backend := &geminiBackend{apiKey: apiKey, modelName: modelName}
	return NewService(backend, backend)
}

func (backend *geminiBackend) Draft(ctx context.Context, brief sales.CallBrief) (Draft, error) {
	index, err := playbook.NewIndex(brief.ApprovedPlaybook)
	if err != nil {
		return Draft{}, errors.New("could not prepare the approved playbook")
	}

	evidence := &evidenceRecorder{}
	searchTool, err := playbook.NewSearchToolWithObserver(index, evidence.record)
	if err != nil {
		return Draft{}, errors.New("could not prepare the playbook search tool")
	}

	input, err := json.Marshal(struct {
		CustomerFacts string `json:"customerFacts"`
		Objective     string `json:"objective"`
	}{CustomerFacts: brief.CustomerFacts, Objective: brief.Objective})
	if err != nil {
		return Draft{}, errors.New("could not prepare the generation request")
	}

	llm, err := backend.newModel(ctx)
	if err != nil {
		return Draft{}, err
	}
	text, err := runAgent(ctx, llm, drafterAgentName, "Drafts a grounded sales call script.", draftInstruction, string(input), []tool.Tool{searchTool})
	if err != nil {
		return Draft{}, err
	}
	return Draft{JSON: text, Evidence: evidence.snapshot()}, nil
}

func (backend *geminiBackend) Verify(ctx context.Context, brief sales.CallBrief, script sales.SalesScript, evidence []sales.EvidencePassage) (bool, error) {
	input, err := json.Marshal(struct {
		CustomerFacts string                  `json:"customerFacts"`
		Objective     string                  `json:"objective"`
		Script        sales.SalesScript       `json:"script"`
		Evidence      []sales.EvidencePassage `json:"evidence"`
	}{
		CustomerFacts: brief.CustomerFacts,
		Objective:     brief.Objective,
		Script:        script,
		Evidence:      cloneEvidence(evidence),
	})
	if err != nil {
		return false, errors.New("could not prepare the support check")
	}

	llm, err := backend.newModel(ctx)
	if err != nil {
		return false, err
	}
	text, err := runAgent(ctx, llm, verifierAgentName, "Checks semantic support for a sales script.", verifierInstruction, string(input), nil)
	if err != nil {
		return false, err
	}
	return decodeSupportVerdict(text)
}

func decodeSupportVerdict(text string) (bool, error) {
	fields, err := decodeStrict[map[string]*bool](text)
	if err != nil || len(fields) != 1 {
		return false, errors.New("support check returned invalid JSON")
	}
	supported, ok := fields["supported"]
	if !ok || supported == nil {
		return false, errors.New("support check returned invalid JSON")
	}
	return *supported, nil
}

func (backend *geminiBackend) newModel(ctx context.Context) (model.LLM, error) {
	llm, err := gemini.NewModel(ctx, backend.modelName, &genai.ClientConfig{APIKey: backend.apiKey})
	if err != nil {
		return nil, errors.New("could not initialize Gemini model")
	}
	return llm, nil
}

func runAgent(ctx context.Context, llm model.LLM, name, description, instruction, input string, tools []tool.Tool) (string, error) {
	root, err := llmagent.New(llmagent.Config{
		Name:        name,
		Description: description,
		Model:       llm,
		Instruction: instruction,
		Tools:       tools,
	})
	if err != nil {
		return "", errors.New("could not initialize the ADK agent")
	}

	agentRunner, err := runner.NewInMemory(geminiAppName, root)
	if err != nil {
		return "", errors.New("could not initialize the in-memory ADK runner")
	}
	sessionID, err := newSessionID()
	if err != nil {
		return "", errors.New("could not create an in-memory ADK session")
	}

	var finalText string
	for event, runErr := range agentRunner.Run(ctx, geminiUserID, sessionID, genai.NewContentFromText(input, genai.RoleUser), adkagent.RunConfig{}) {
		if runErr != nil {
			return "", errors.New("Gemini generation failed")
		}
		if event == nil || event.Author != name || !event.IsFinalResponse() || event.Content == nil {
			continue
		}

		var response strings.Builder
		for _, part := range event.Content.Parts {
			if part != nil && !part.Thought {
				response.WriteString(part.Text)
			}
		}
		text := strings.TrimSpace(response.String())
		if text == "" {
			continue
		}
		if finalText != "" {
			return "", errors.New("ADK returned multiple final responses")
		}
		finalText = text
	}
	if finalText == "" {
		return "", errors.New("ADK returned no final response")
	}
	return finalText, nil
}

func newSessionID() (string, error) {
	var bytes [16]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(bytes[:]), nil
}

type evidenceRecorder struct {
	mu       sync.Mutex
	passages []sales.EvidencePassage
	seen     map[string]struct{}
}

func (recorder *evidenceRecorder) record(passages []sales.EvidencePassage) {
	recorder.mu.Lock()
	defer recorder.mu.Unlock()
	if recorder.seen == nil {
		recorder.seen = make(map[string]struct{}, len(passages))
	}
	for _, passage := range passages {
		if _, exists := recorder.seen[passage.ID]; exists {
			continue
		}
		recorder.seen[passage.ID] = struct{}{}
		recorder.passages = append(recorder.passages, passage)
	}
}

func (recorder *evidenceRecorder) snapshot() []sales.EvidencePassage {
	recorder.mu.Lock()
	defer recorder.mu.Unlock()
	return cloneEvidence(recorder.passages)
}
