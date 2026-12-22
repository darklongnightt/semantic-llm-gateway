package provider

const (
	defaultOllamaBaseURL = "http://localhost:11434"
	GroqBaseURL          = "https://api.groq.com/openai/v1"
	GeminiOpenAIBaseURL  = "https://generativelanguage.googleapis.com/v1beta/openai/"
)

// ProviderKind identifies target-specific OpenAI compatibility dialects.
type ProviderKind string

const (
	ProviderKindGeneric ProviderKind = ""
	ProviderKindGroq    ProviderKind = "groq"
	ProviderKindGemini  ProviderKind = "gemini"
)

// OllamaConfig holds environment-level settings for the native Ollama /api/chat adapter.
type OllamaConfig struct {
	BaseURL      string
	DefaultModel string
	DefaultThink bool
}

// OpenAIConfig holds environment-level settings for an OpenAI-compatible cloud adapter.
type OpenAIConfig struct {
	Name         string
	Kind         ProviderKind
	BaseURL      string
	APIKey       string
	DefaultModel string
}
