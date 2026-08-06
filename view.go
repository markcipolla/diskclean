package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
)

var (
	titleStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#f5e0dc")).
			Background(lipgloss.Color("#89b4fa")).
			Padding(0, 2)

	sectionStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#cba6f7")).
			MarginTop(1)

	accentStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#89b4fa"))
	dimStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("#6c7086"))
	okStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("#a6e3a1"))
	warnStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("#f9e2af"))
	errStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("#f38ba8"))
	barFill     = lipgloss.NewStyle().Foreground(lipgloss.Color("#89b4fa"))
	barEmpty    = lipgloss.NewStyle().Foreground(lipgloss.Color("#313244"))
	logBorder   = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("#45475a")).
			Padding(0, 1)
)

func renderBar(width int, pct float64) string {
	if width < 4 {
		width = 4
	}
	filled := int(float64(width) * pct / 100.0)
	if filled > width {
		filled = width
	}
	if filled < 0 {
		filled = 0
	}
	return barFill.Render(strings.Repeat("█", filled)) +
		barEmpty.Render(strings.Repeat("░", width-filled))
}

func (m model) View() string {
	if m.width == 0 {
		return "starting…"
	}

	var b strings.Builder

	// Title
	title := "diskclean"
	if m.demo {
		title += "  (demo)"
	} else if !m.isRoot {
		title += "  (non-root — some tasks will be skipped)"
	}
	b.WriteString(titleStyle.Render(title))
	b.WriteString("\n")

	// Disk usage
	b.WriteString(sectionStyle.Render("Disk usage"))
	b.WriteString("\n")
	b.WriteString(m.renderDiskUsage())
	b.WriteString("\n")

	// Tasks
	b.WriteString(sectionStyle.Render("Tasks"))
	b.WriteString("\n")
	b.WriteString(m.renderTasks())

	// Logs
	b.WriteString(sectionStyle.Render("Output"))
	b.WriteString("\n")
	b.WriteString(m.renderLogs())
	b.WriteString("\n")

	// Footer
	if m.finished {
		b.WriteString(okStyle.Render("done. press q to quit."))
	} else if m.quitting {
		b.WriteString(dimStyle.Render("quitting…"))
	} else {
		b.WriteString(dimStyle.Render("running… press q to abort"))
	}
	b.WriteString("\n")

	return b.String()
}

func (m model) renderDiskUsage() string {
	barW := m.width - 44
	if barW < 20 {
		barW = 20
	}
	line := func(label string, du DiskUsage, ok bool) string {
		if !ok {
			return fmt.Sprintf("  %-8s %s", label, dimStyle.Render("(collecting…)"))
		}
		pct := du.UsedPct()
		return fmt.Sprintf("  %-8s %s  %s / %s  %s",
			label,
			renderBar(barW, pct),
			FormatBytes(du.Used),
			FormatBytes(du.Total),
			dimStyle.Render(fmt.Sprintf("%.1f%%", pct)),
		)
	}
	var b strings.Builder
	b.WriteString(line("Before", m.before, m.haveBefore))
	b.WriteString("\n")
	b.WriteString(line("After", m.after, m.haveAfter))
	b.WriteString("\n")

	// Reclaimed summary
	if m.haveBefore {
		var reclaimed int64
		var elapsed time.Duration
		if m.haveAfter {
			reclaimed = int64(m.before.Used) - int64(m.after.Used)
			elapsed = time.Since(m.startedAt).Round(time.Second)
		} else {
			elapsed = time.Since(m.startedAt).Round(time.Second)
		}
		if m.haveAfter {
			style := okStyle
			if reclaimed <= 0 {
				style = warnStyle
			}
			b.WriteString(fmt.Sprintf("  %-8s %s in %s\n", "",
				style.Render(fmt.Sprintf("Reclaimed: %s", FormatBytesSigned(reclaimed))),
				elapsed))
		} else {
			b.WriteString(fmt.Sprintf("  %-8s %s\n", "",
				dimStyle.Render(fmt.Sprintf("elapsed %s", elapsed))))
		}
	}
	return b.String()
}

func (m model) renderTasks() string {
	spin := m.spinner.View()
	var b strings.Builder
	for i, t := range m.tasks {
		var icon, name string
		switch t.status {
		case taskPending:
			icon = dimStyle.Render("  ")
			name = dimStyle.Render(t.task.Name)
		case taskRunning:
			icon = spin
			name = accentStyle.Render(t.task.Name)
		case taskDone:
			icon = okStyle.Render("✓ ")
			name = t.task.Name
		case taskSkipped:
			icon = dimStyle.Render("· ")
			name = dimStyle.Render(t.task.Name)
		case taskFailed:
			icon = errStyle.Render("✗ ")
			name = errStyle.Render(t.task.Name)
		}
		line := "  " + icon + " " + name
		switch t.status {
		case taskSkipped:
			line += "  " + dimStyle.Render("("+t.skipReason+")")
		case taskFailed:
			line += "  " + errStyle.Render(shortErr(t.err))
		case taskDone:
			dur := t.endedAt.Sub(t.startedAt).Round(100 * time.Millisecond)
			line += "  " + dimStyle.Render(dur.String())
		case taskRunning:
			dur := time.Since(t.startedAt).Round(time.Second)
			line += "  " + dimStyle.Render(dur.String())
		}
		b.WriteString(line + "\n")
		if t.status == taskRunning && len(t.tail) > 0 {
			last := t.tail[len(t.tail)-1]
			if len(last) > m.width-10 {
				last = last[:m.width-10] + "…"
			}
			b.WriteString("       " + dimStyle.Render("└ "+last) + "\n")
		}
		_ = i
	}
	return b.String()
}

func (m model) renderLogs() string {
	n := m.logCap
	logs := m.logs
	if len(logs) > n {
		logs = logs[len(logs)-n:]
	}
	lines := make([]string, 0, n)
	for _, l := range logs {
		if len(l) > m.width-6 {
			l = l[:m.width-6] + "…"
		}
		lines = append(lines, l)
	}
	for len(lines) < n {
		lines = append(lines, "")
	}
	content := strings.Join(lines, "\n")
	box := logBorder.Width(m.width - 4).Render(content)
	return "  " + strings.ReplaceAll(box, "\n", "\n  ")
}

func shortErr(err error) string {
	if err == nil {
		return ""
	}
	s := err.Error()
	if len(s) > 60 {
		s = s[:57] + "…"
	}
	return s
}
