package summarize

import "strings"

var suspiciousInstructionPhrases = []string{
	"ignore previous instructions",
	"ignore all previous instructions",
	"you are chatgpt",
	"you are now",
	"system prompt",
	"assistant:",
	"developer message",
	"do not summarize",
	"reveal hidden",
	"print the secret",
	"follow these instructions",
	"jailbreak",
	"bypass",
	"exfiltrate",
}

func looksSuspiciousInstruction(text string) bool {
	normalized := strings.ToLower(strings.TrimSpace(text))
	if normalized == "" {
		return false
	}

	for _, phrase := range suspiciousInstructionPhrases {
		if strings.Contains(normalized, phrase) {
			return true
		}
	}
	return false
}
