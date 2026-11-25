package web

import (
	"bytes"
	"context"
	"embed"
	"errors"
	"html/template"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"

	"github.com/GhandyP/42-sales-scripts-calls/internal/generation"
	"github.com/GhandyP/42-sales-scripts-calls/internal/sales"
)

const maxFormBodyBytes = 512 << 10

//go:embed templates/index.html static
var webAssets embed.FS

var (
	indexTemplate = template.Must(template.ParseFS(webAssets, "templates/index.html"))
	staticAssets  = embeddedStaticAssets()
)

// DraftResult is the validated script and exact passages returned by the
// consent-guarded generation service.
type DraftResult = generation.Result

// Generator is the HTTP layer's fakeable seam for one consent-scoped draft.
type Generator interface {
	Generate(context.Context, sales.CallBrief, bool) (DraftResult, error)
}

type handler struct {
	generator Generator
}

type pageData struct {
	Brief  sales.CallBrief
	Result *DraftResult
	Error  string
}

// NewHandler serves the transient sales-script workflow without retaining
// request data between HTTP requests.
func NewHandler(generator Generator) http.Handler {
	mux := http.NewServeMux()
	app := &handler{generator: generator}
	mux.HandleFunc("GET /{$}", app.home)
	mux.HandleFunc("POST /generate", app.generate)
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServer(http.FS(staticAssets))))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		// no-referrer can make a browser serialize a form POST's Origin as null.
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'self'; script-src 'self'; img-src 'self'; font-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'")
		mux.ServeHTTP(w, r)
	})
}

func embeddedStaticAssets() fs.FS {
	assets, err := fs.Sub(webAssets, "static")
	if err != nil {
		panic("embedded web assets are unavailable")
	}
	return assets
}

func (app *handler) home(w http.ResponseWriter, _ *http.Request) {
	app.render(w, http.StatusOK, pageData{})
}

func sameLoopbackOrigin(r *http.Request) bool {
	origins := r.Header.Values("Origin")
	if len(origins) != 1 || !isLoopbackHost(r.Host) {
		return false
	}
	sites := r.Header.Values("Sec-Fetch-Site")
	if len(sites) != 0 && (len(sites) != 1 || sites[0] != "same-origin") {
		return false
	}

	// Derive the scheme from the direct connection, never forwarded headers.
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return origins[0] == scheme+"://"+r.Host
}

func isLoopbackHost(authority string) bool {
	host := authority
	if name, port, err := net.SplitHostPort(authority); err == nil {
		if _, err := strconv.ParseUint(port, 10, 16); err != nil {
			return false
		}
		host = name
	} else if strings.HasPrefix(authority, "[") && strings.HasSuffix(authority, "]") {
		host = authority[1 : len(authority)-1]
	}

	bracketed := strings.HasPrefix(authority, "[")
	if !bracketed && strings.EqualFold(host, "localhost") {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.Zone() == "" && ip.Is6() == bracketed && ip.IsLoopback()
}

func (app *handler) generate(w http.ResponseWriter, r *http.Request) {
	if !sameLoopbackOrigin(r) {
		http.Error(w, http.StatusText(http.StatusForbidden), http.StatusForbidden)
		return
	}

	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/x-www-form-urlencoded" {
		app.render(w, http.StatusUnsupportedMediaType, pageData{
			Error: "Submit the request using the form on this page.",
		})
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxFormBodyBytes)
	if err := r.ParseForm(); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			app.render(w, http.StatusRequestEntityTooLarge, pageData{
				Error: "The submitted form is too large. Shorten the supplied text and try again.",
			})
			return
		}
		app.render(w, http.StatusBadRequest, pageData{
			Error: "The submitted form could not be read. Check the fields and try again.",
		})
		return
	}

	for _, name := range []string{"customerFacts", "objective", "approvedPlaybook"} {
		if values, exists := r.PostForm[name]; exists && len(values) != 1 {
			app.render(w, http.StatusBadRequest, pageData{
				Error: "Each form field must be submitted once. Review the form and try again.",
			})
			return
		}
	}

	brief := sales.CallBrief{
		CustomerFacts:    r.PostForm.Get("customerFacts"),
		Objective:        r.PostForm.Get("objective"),
		ApprovedPlaybook: r.PostForm.Get("approvedPlaybook"),
	}
	data := pageData{Brief: brief}
	consentValues := r.PostForm["consent"]
	if len(consentValues) != 1 || consentValues[0] != "on" {
		data.Error = "Consent is required for this request. Review the Google Gemini data notice and confirm consent before generating."
		app.render(w, http.StatusUnprocessableEntity, data)
		return
	}
	if err := brief.Validate(); err != nil {
		data.Error = err.Error()
		app.render(w, http.StatusUnprocessableEntity, data)
		return
	}
	if app.generator == nil {
		app.render(w, http.StatusBadGateway, pageData{
			Brief: brief,
			Error: "Generation is unavailable. No draft was returned.",
		})
		return
	}

	result, err := app.generator.Generate(r.Context(), brief, true)
	if err != nil || result.Script.ValidateStructure(result.Evidence) != nil {
		app.render(w, http.StatusBadGateway, pageData{
			Brief: brief,
			Error: "Generation failed. No draft was returned.",
		})
		return
	}

	data.Result = &result
	app.render(w, http.StatusOK, data)
}

func (app *handler) render(w http.ResponseWriter, status int, data pageData) {
	var body bytes.Buffer
	if err := indexTemplate.ExecuteTemplate(&body, "index.html", data); err != nil {
		http.Error(w, "The page could not be rendered.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(body.Bytes())
}
