// Package ticketlaunch is the "new workspace for a Jira ticket" dialog: a
// ticket field, the skill and profile the first prompt uses, and the repo
// checklist. It is a pure view; the App acts on the returned Action.
package ticketlaunch

import (
	"regexp"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"

	"github.com/Skowt/medusa/internal/repoindex"
	"github.com/Skowt/medusa/internal/ui/repolist"
)

var ticketKeyPattern = regexp.MustCompile(`[A-Z][A-Z0-9]+-\d+`)

// ExtractKey finds the first Jira key ("PE-42871") in a bare key, a URL or any
// pasted text.
func ExtractKey(text string) (string, bool) {
	key := ticketKeyPattern.FindString(text)
	return key, key != ""
}

// KeyPrefix returns the project part of a key: "PE" for "PE-42871".
func KeyPrefix(key string) string {
	prefix, _, _ := strings.Cut(key, "-")
	return prefix
}

// ActionKind is what the App should do after a key.
type ActionKind int

const (
	ActionNone ActionKind = iota
	ActionClose
	ActionSubmit
)

// Action is the result of one key press. Submit carries everything the App
// needs to create the workspace and start its first prompt.
type Action struct {
	Kind    ActionKind
	Key     string
	Skill   string
	Profile string
	Paths   []string
}

// Config is what the App hands the dialog. SkillFor returns an index into
// Skills; ProfileFor returns a profile name; Validate returns an error text
// for a key and the ticked repo paths, or "".
type Config struct {
	Skills     []string
	Profiles   []string
	SkillFor   func(prefix string) int
	ProfileFor func(prefix string) string
	Link       func(key string) string
	Validate   func(key string, paths []string) string
}

type focusArea int

const (
	focusTicket focusArea = iota
	focusRepos
)

// Dialog is the ticket launch dialog state.
type Dialog struct {
	cfg             Config
	input           textinput.Model
	list            *repolist.Checklist
	focus           focusArea
	key             string
	skillIdx        int
	profileIdx      int
	skillPicked     bool
	profilePicked   bool
	errText         string
	visible         bool
	width, height   int
	showKeymapHints bool
}

// New returns a visible dialog with an empty ticket field.
func New(cfg Config) *Dialog {
	if len(cfg.Profiles) == 0 {
		cfg.Profiles = []string{"Default"}
	}
	input := textinput.New()
	input.Placeholder = "PE-42871 or a Jira link"
	input.CharLimit = 300
	input.SetWidth(48)
	input.Focus()
	d := &Dialog{cfg: cfg, input: input, list: repolist.New(false), visible: true}
	d.applyPrefixDefaults("")
	return d
}

// SetRepos hands the scan result to the checklist.
func (d *Dialog) SetRepos(repos []repoindex.Repo, presets []repolist.Preset) {
	d.list.SetPresets(presets)
	d.list.SetRepos(repos)
	d.revalidate()
}

// SetSize sets the screen size.
func (d *Dialog) SetSize(width, height int) { d.width, d.height = width, height }

// SetShowKeymapHints controls the footer.
func (d *Dialog) SetShowKeymapHints(show bool) { d.showKeymapHints = show }

// Visible reports whether the dialog is up.
func (d *Dialog) Visible() bool { return d != nil && d.visible }

// Hide closes the dialog.
func (d *Dialog) Hide() { d.visible = false }

// Update handles one key press or paste.
func (d *Dialog) Update(msg tea.Msg) Action {
	if paste, ok := msg.(tea.PasteMsg); ok {
		if d.focus == focusTicket {
			d.editTicket(paste)
		}
		return Action{}
	}
	keyMsg, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return Action{}
	}
	switch keyMsg.String() {
	case "esc":
		return d.escape()
	case "enter":
		return d.submit()
	case "tab":
		d.skillIdx = (d.skillIdx + 1) % max(len(d.cfg.Skills), 1)
		d.skillPicked = true
		return Action{}
	case "ctrl+p":
		d.profileIdx = (d.profileIdx + 1) % len(d.cfg.Profiles)
		d.profilePicked = true
		return Action{}
	}
	if d.focus == focusTicket {
		d.updateTicketFocus(keyMsg)
	} else {
		d.updateReposFocus(keyMsg)
	}
	return Action{}
}

func (d *Dialog) escape() Action {
	if d.focus == focusRepos && d.list.Filter() != "" {
		d.list.ClearFilter()
		return Action{}
	}
	d.Hide()
	return Action{Kind: ActionClose}
}

func (d *Dialog) updateTicketFocus(msg tea.KeyPressMsg) {
	if msg.String() == "down" {
		d.focus = focusRepos
		d.input.Blur()
		return
	}
	d.editTicket(msg)
}

func (d *Dialog) updateReposFocus(msg tea.KeyPressMsg) {
	before := strings.Join(d.list.Selected(), "\n")
	if d.list.HandleKey(msg) == repolist.KeyLeftTop {
		d.focus = focusTicket
		d.input.Focus()
	}
	// Validation runs git per ticked repo, so only a changed selection pays.
	if strings.Join(d.list.Selected(), "\n") != before {
		d.revalidate()
	}
}

// editTicket feeds the ticket field and re-derives the key; a new prefix
// resets the skill and profile unless the user picked one by hand.
func (d *Dialog) editTicket(msg tea.Msg) {
	d.input, _ = d.input.Update(msg)
	key, _ := ExtractKey(d.input.Value())
	if KeyPrefix(key) != KeyPrefix(d.key) {
		d.applyPrefixDefaults(KeyPrefix(key))
	}
	d.key = key
	d.revalidate()
}

func (d *Dialog) applyPrefixDefaults(prefix string) {
	if !d.skillPicked && d.cfg.SkillFor != nil {
		d.skillIdx = d.cfg.SkillFor(prefix)
	}
	if d.profilePicked || d.cfg.ProfileFor == nil {
		return
	}
	want := d.cfg.ProfileFor(prefix)
	for i, p := range d.cfg.Profiles {
		if p == want {
			d.profileIdx = i
		}
	}
}

// revalidate recomputes the inline error shown under the ticket field.
func (d *Dialog) revalidate() {
	d.errText = ""
	switch {
	case strings.TrimSpace(d.input.Value()) == "":
	case d.key == "":
		d.errText = "No ticket key found — expected something like PE-42871"
	case d.cfg.Validate != nil:
		d.errText = d.cfg.Validate(d.key, d.list.Selected())
	}
}

func (d *Dialog) submit() Action {
	d.revalidate()
	paths := d.list.Selected()
	switch {
	case d.key == "":
		d.errText = "Enter a ticket key or Jira link"
	case d.errText != "":
	case len(paths) == 0:
		d.errText = "Tick at least one repo with space"
	default:
		d.Hide()
		return Action{Kind: ActionSubmit, Key: d.key, Skill: d.skill(), Profile: d.profile(), Paths: paths}
	}
	return Action{}
}

func (d *Dialog) skill() string {
	if d.skillIdx < len(d.cfg.Skills) {
		return d.cfg.Skills[d.skillIdx]
	}
	return ""
}

func (d *Dialog) profile() string { return d.cfg.Profiles[d.profileIdx] }
