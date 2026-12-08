package output

// Agent detection: which AI coding agent (if any) is running s247cli.
// Marker variables follow the approach of DataDog/pup's src/useragent.rs
// (Apache-2.0); this is an independent Go implementation, not copied code.

type detector struct {
	name     string
	truthy   []string // must be "1" or "true"
	presence []string // any non-empty value
}

var detectors = []detector{
	{name: "claude-code", truthy: []string{"CLAUDECODE", "CLAUDE_CODE"}},
	{name: "codex", truthy: []string{"CODEX", "OPENAI_CODEX"}, presence: []string{"CODEX_SESSION_ID", "CODEX_THREAD_ID", "CODEX_SANDBOX", "CODEX_CI"}},
	{name: "cursor", truthy: []string{"CURSOR_AGENT"}},
	{name: "gemini-cli", truthy: []string{"GEMINI_CLI"}},
	{name: "github-copilot", truthy: []string{"COPILOT_CLI", "GITHUB_COPILOT"}, presence: []string{"COPILOT_AGENT_SESSION_ID"}},
	{name: "opencode", truthy: []string{"OPENCODE"}},
	{name: "aider", truthy: []string{"AIDER"}},
	{name: "cline", truthy: []string{"CLINE"}},
	{name: "windsurf", truthy: []string{"WINDSURF_AGENT"}},
	{name: "generic", truthy: []string{"AI_AGENT", "S247_AGENT"}},
}

// DetectAgent returns the agent name, or "" for a human/unknown caller.
// S247_AGENT=0 forces human mode.
func DetectAgent(env func(string) string) string {
	if v := env("S247_AGENT"); v == "0" || v == "false" {
		return ""
	}
	for _, d := range detectors {
		for _, k := range d.truthy {
			if v := env(k); v == "1" || v == "true" {
				return d.name
			}
		}
		for _, k := range d.presence {
			if env(k) != "" {
				return d.name
			}
		}
	}
	return ""
}
