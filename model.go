package main

import (
	"fmt"
	"os"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
)

type taskStatus int

const (
	taskPending taskStatus = iota
	taskRunning
	taskDone
	taskSkipped
	taskFailed
)

type taskState struct {
	task       Task
	status     taskStatus
	skipReason string
	err        error
	tail       []string
	startedAt  time.Time
	endedAt    time.Time
}

type model struct {
	tasks         []taskState
	current       int
	before        DiskUsage
	after         DiskUsage
	haveBefore    bool
	haveAfter     bool
	logs          []string
	logCap        int
	spinner       spinner.Model
	width, height int
	startedAt     time.Time
	demo          bool
	isRoot        bool
	finished      bool
	quitting      bool
}

type (
	diskBeforeMsg   DiskUsage
	diskAfterMsg    DiskUsage
	startNextMsg    struct{}
	taskLogMsg      struct{ line string }
	taskCompleteMsg struct {
		err        error
		skipReason string
	}
	fetchErrMsg struct{ err error }
)

var program *tea.Program

func newModel(tasks []Task, demo bool) model {
	sp := spinner.New()
	sp.Spinner = spinner.Dot
	sp.Style = accentStyle
	ts := make([]taskState, len(tasks))
	for i, t := range tasks {
		ts[i] = taskState{task: t, status: taskPending}
	}
	return model{
		tasks:     ts,
		spinner:   sp,
		logCap:    12,
		startedAt: time.Now(),
		demo:      demo,
		isRoot:    os.Geteuid() == 0,
	}
}

func (m model) Init() tea.Cmd {
	return tea.Batch(m.spinner.Tick, fetchDiskBefore)
}

func fetchDiskBefore() tea.Msg {
	du, err := GetDiskUsage("/")
	if err != nil {
		return fetchErrMsg{err}
	}
	return diskBeforeMsg(du)
}

func fetchDiskAfter() tea.Msg {
	du, err := GetDiskUsage("/")
	if err != nil {
		return fetchErrMsg{err}
	}
	return diskAfterMsg(du)
}

func startNext() tea.Cmd {
	return func() tea.Msg { return startNextMsg{} }
}

func runTask(t Task) tea.Cmd {
	return func() tea.Msg {
		go func() {
			logf := func(line string) {
				if program != nil {
					program.Send(taskLogMsg{line: line})
				}
			}
			var err error
			switch {
			case t.Command != nil:
				err = runCmd(t.Command, logf)
			case t.Func != nil:
				err = t.Func(logf)
			}
			if program != nil {
				program.Send(taskCompleteMsg{err: err})
			}
		}()
		return nil
	}
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil

	case tea.KeyMsg:
		switch msg.String() {
		case "q", "ctrl+c", "esc":
			m.quitting = true
			return m, tea.Quit
		}

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd

	case diskBeforeMsg:
		m.before = DiskUsage(msg)
		m.haveBefore = true
		return m, startNext()

	case startNextMsg:
		return m.startNext()

	case taskLogMsg:
		m.appendLog(msg.line)
		if m.current < len(m.tasks) {
			ts := &m.tasks[m.current]
			ts.tail = append(ts.tail, msg.line)
			if len(ts.tail) > 3 {
				ts.tail = ts.tail[len(ts.tail)-3:]
			}
		}
		return m, nil

	case taskCompleteMsg:
		if m.current < len(m.tasks) {
			ts := &m.tasks[m.current]
			ts.endedAt = time.Now()
			switch {
			case msg.skipReason != "":
				ts.status = taskSkipped
				ts.skipReason = msg.skipReason
			case msg.err != nil:
				ts.status = taskFailed
				ts.err = msg.err
				m.appendLog(fmt.Sprintf("! %s failed: %s", ts.task.Name, msg.err.Error()))
			default:
				ts.status = taskDone
			}
			m.current++
		}
		return m, startNext()

	case diskAfterMsg:
		m.after = DiskUsage(msg)
		m.haveAfter = true
		m.finished = true
		return m, nil

	case fetchErrMsg:
		m.appendLog("! disk usage error: " + msg.err.Error())
		return m, nil
	}
	return m, nil
}

func (m model) startNext() (tea.Model, tea.Cmd) {
	if m.current >= len(m.tasks) {
		return m, fetchDiskAfter
	}
	ts := &m.tasks[m.current]
	if ts.task.Skip != nil {
		if reason := ts.task.Skip(); reason != "" {
			return m, func() tea.Msg { return taskCompleteMsg{skipReason: reason} }
		}
	}
	if ts.task.NeedRoot && !m.isRoot && !m.demo {
		return m, func() tea.Msg { return taskCompleteMsg{skipReason: "needs root"} }
	}
	ts.status = taskRunning
	ts.startedAt = time.Now()
	return m, runTask(ts.task)
}

func (m *model) appendLog(line string) {
	m.logs = append(m.logs, line)
	if len(m.logs) > 500 {
		m.logs = m.logs[len(m.logs)-500:]
	}
}
