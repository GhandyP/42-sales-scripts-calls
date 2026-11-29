package main

import (
	"errors"
	"log"
	"net/http"
	"os"

	"github.com/GhandyP/42-sales-scripts-calls/internal/generation"
	"github.com/GhandyP/42-sales-scripts-calls/internal/web"
)

func main() {
	generator, err := generation.NewGeminiService(generation.GeminiConfig{
		APIKey:    os.Getenv("GOOGLE_API_KEY"),
		ModelName: os.Getenv("GEMINI_MODEL"),
	})
	if err != nil {
		log.Fatalf("Gemini configuration is required: %v", err)
	}

	server := web.NewServer(web.NewHandler(generator))
	log.Printf("Sales script app listening at http://%s", server.Addr)

	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
