//go:build darwin

package ui

import "github.com/charmbracelet/lipgloss"

// Colors are adaptive so the table stays legible on light and dark terminals.
var (
	accent = lipgloss.AdaptiveColor{Light: "#0550AE", Dark: "#7AA2F7"}
	muted  = lipgloss.AdaptiveColor{Light: "#6E7781", Dark: "#8B949E"}
	warn   = lipgloss.AdaptiveColor{Light: "#9A6700", Dark: "#E3B341"}
	danger = lipgloss.AdaptiveColor{Light: "#CF222E", Dark: "#F85149"}
	good   = lipgloss.AdaptiveColor{Light: "#1A7F37", Dark: "#3FB950"}
	port   = lipgloss.AdaptiveColor{Light: "#0A7C86", Dark: "#56D4DD"}
	sel    = lipgloss.AdaptiveColor{Light: "#DDE7FF", Dark: "#2A3A5E"}
)

var (
	titleStyle  = lipgloss.NewStyle().Bold(true).Foreground(accent)
	mutedStyle  = lipgloss.NewStyle().Foreground(muted)
	headerStyle = lipgloss.NewStyle().Bold(true).Foreground(muted)
	portStyle   = lipgloss.NewStyle().Foreground(port)
	nameStyle   = lipgloss.NewStyle().Bold(true)
	warnStyle   = lipgloss.NewStyle().Foreground(warn)
	dangerStyle = lipgloss.NewStyle().Foreground(danger)
	goodStyle   = lipgloss.NewStyle().Foreground(good)
	accentStyle = lipgloss.NewStyle().Foreground(accent)

	// The selected row is styled as a whole line rather than per cell, so the
	// highlight reads as one continuous band.
	selectedStyle = lipgloss.NewStyle().Background(sel).Bold(true)

	confirmStyle = lipgloss.NewStyle().Bold(true).Foreground(warn)
	dangerBar    = lipgloss.NewStyle().Bold(true).Foreground(danger)
	keyStyle     = lipgloss.NewStyle().Bold(true).Foreground(accent)
)
