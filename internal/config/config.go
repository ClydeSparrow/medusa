package config

// Config holds the application configuration
type Config struct {
	Paths         *Paths
	PortStart     int
	PortRangeSize int
	Assistants    map[string]AssistantConfig
	UI            UISettings
	// Commands are the valid entries of the "commands" array; CommandWarnings
	// names each entry that was skipped and why, for a startup toast.
	Commands        []UserCommand
	CommandWarnings []string
	// TicketLaunch is the "ticket_launch" object, nil when absent or unusable;
	// TicketLaunchWarnings name what was dropped, for the same startup toast.
	TicketLaunch         *TicketLaunch
	TicketLaunchWarnings []string
}

// AssistantConfig defines how to launch an AI assistant
type AssistantConfig struct {
	Command          string // Shell command to launch the assistant
	InterruptCount   int    // Number of Ctrl-C signals to send (default 1, claude needs 2)
	InterruptDelayMs int    // Delay between interrupts in milliseconds
}

// DefaultConfig returns the default configuration
func DefaultConfig() (*Config, error) {
	paths, err := DefaultPaths()
	if err != nil {
		return nil, err
	}

	cfg := &Config{
		Paths:         paths,
		PortStart:     6200,
		PortRangeSize: 10,
		UI:            loadUISettings(paths.ConfigPath),
		Assistants: map[string]AssistantConfig{
			"claude": {
				Command:          "claude",
				InterruptCount:   2,
				InterruptDelayMs: 200,
			},
			// Codex interrupts the running turn on the first Ctrl-C; a second
			// one is its quit gesture, so a repeat would kill the session
			// medusa was only trying to interrupt.
			"codex": {
				Command:        "codex",
				InterruptCount: 1,
			},
			// Gemini tabs run Google's Antigravity CLI. One Ctrl-C cancels the
			// running turn ("Interrupted · What should Antigravity CLI do
			// instead?"); more at an idle prompt quit it, so one is the count.
			"gemini": {
				Command:        "agy",
				InterruptCount: 1,
			},
		},
	}
	cfg.Commands, cfg.CommandWarnings = loadUserCommands(paths.ConfigPath)
	cfg.TicketLaunch, cfg.TicketLaunchWarnings = loadTicketLaunch(paths.ConfigPath)
	return cfg, nil
}
