package agentcore

// PromptOption overrides a session-level parameter for a single Prompt call.
// Use WithMaxTokens or WithTemperature to build one.
type PromptOption func(*promptOverride)

type promptOverride struct {
	maxTokens   int
	temperature *float64
}

// WithMaxTokens overrides the session MaxTokens for one Prompt call.
func WithMaxTokens(n int) PromptOption {
	return func(o *promptOverride) { o.maxTokens = n }
}

// WithTemperature overrides the session Temperature for one Prompt call.
func WithTemperature(t float64) PromptOption {
	return func(o *promptOverride) { o.temperature = &t }
}

func applyPromptOptions(opts []PromptOption) promptOverride {
	var o promptOverride
	for _, opt := range opts {
		opt(&o)
	}
	return o
}
