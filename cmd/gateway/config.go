package main

import (
	"os"
	"strings"

	"github.com/darklongnightt/semantic-llm-gateway/internal/provider"
)

type config struct {
	Port             string
	LogLevel         string
	PostgresHost     string
	PostgresPort     string
	PostgresUser     string
	PostgresPassword string
	PostgresDB       string
	PostgresSSLMode  string
	LLMProvider      string
	Ollama           provider.OllamaConfig
	Gemini           provider.OpenAIConfig
	Groq             provider.OpenAIConfig
}

func loadConfig() config {
	return config{
		Port:             envOrDefault("PORT", "8080"),
		LogLevel:         envOrDefault("LOG_LEVEL", "info"),
		PostgresHost:     envOrDefault("POSTGRES_HOST", "localhost"),
		PostgresPort:     envOrDefault("POSTGRES_PORT", "5432"),
		PostgresUser:     envOrDefault("POSTGRES_USER", "gateway"),
		PostgresPassword: envOrDefault("POSTGRES_PASSWORD", "gateway"),
		PostgresDB:       envOrDefault("POSTGRES_DB", "semantic_gateway"),
		PostgresSSLMode:  envOrDefault("POSTGRES_SSLMODE", "disable"),
		LLMProvider:      envOrDefault("LLM_PROVIDER", "ollama"),
		Ollama: provider.OllamaConfig{
			BaseURL:      envOrDefault("OLLAMA_BASE_URL", "http://localhost:11434"),
			DefaultModel: envOrDefault("OLLAMA_MODEL", "qwen3.5:4b"),
			DefaultThink: envBoolOrDefault("OLLAMA_THINK", false),
		},
		Gemini: provider.OpenAIConfig{
			Name:         "gemini",
			Kind:         provider.ProviderKindGemini,
			BaseURL:      provider.GeminiOpenAIBaseURL,
			APIKey:       envOrDefault("GEMINI_API_KEY", ""),
			DefaultModel: envOrDefault("GEMINI_MODEL", "gemini-2.5-flash"),
		},
		Groq: provider.OpenAIConfig{
			Name:         "groq",
			Kind:         provider.ProviderKindGroq,
			BaseURL:      provider.GroqBaseURL,
			APIKey:       envOrDefault("GROQ_API_KEY", ""),
			DefaultModel: envOrDefault("GROQ_MODEL", "llama-3.3-70b-versatile"),
		},
	}
}

func envOrDefault(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envBoolOrDefault(key string, fallback bool) bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
	case "1", "true", "yes":
		return true
	case "0", "false", "no":
		return false
	default:
		return fallback
	}
}
