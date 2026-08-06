package main

import (
	"flag"
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"
)

// version is set at build time via -ldflags "-X main.version=..."
var version = "dev"

func main() {
	demo := flag.Bool("demo", false, "run with simulated tasks (no changes made)")
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "diskclean %s\n\n", version)
		fmt.Fprintf(os.Stderr, "usage: diskclean [--demo]\n\n")
		fmt.Fprintf(os.Stderr, "Interactive disk cleanup for Docker / Dokploy / Ubuntu.\n")
		fmt.Fprintf(os.Stderr, "Run as root to perform system-level cleanup.\n\n")
		flag.PrintDefaults()
	}
	flag.Parse()

	if *showVersion {
		fmt.Println("diskclean", version)
		return
	}

	var tasks []Task
	if *demo {
		tasks = BuildDemoTasks()
	} else {
		tasks = BuildTasks()
	}

	m := newModel(tasks, *demo)
	p := tea.NewProgram(m, tea.WithAltScreen())
	program = p

	if _, err := p.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}
