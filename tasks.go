package main

import (
	"bufio"
	"fmt"
	"io"
	"io/fs"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

type Task struct {
	Name     string
	Command  []string
	Func     func(logf func(string)) error
	NeedRoot bool
	Skip     func() string
}

func haveCmd(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

func dirExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

func BuildTasks() []Task {
	dockerAvailable := func() string {
		if !haveCmd("docker") {
			return "docker not installed"
		}
		return ""
	}
	linuxOnly := func(extra func() string) func() string {
		return func() string {
			if runtime.GOOS != "linux" {
				return "linux only"
			}
			if extra != nil {
				return extra()
			}
			return ""
		}
	}

	return []Task{
		{
			Name:    "Docker: prune stopped containers",
			Command: []string{"docker", "container", "prune", "-f"},
			Skip:    dockerAvailable,
		},
		{
			Name:    "Docker: prune dangling & unused images",
			Command: []string{"docker", "image", "prune", "-af"},
			Skip:    dockerAvailable,
		},
		{
			Name:    "Docker: prune unused networks",
			Command: []string{"docker", "network", "prune", "-f"},
			Skip:    dockerAvailable,
		},
		{
			Name:    "Docker: prune build cache",
			Command: []string{"docker", "builder", "prune", "-af"},
			Skip:    dockerAvailable,
		},
		{
			Name:    "Docker: prune unattached volumes",
			Command: []string{"docker", "volume", "prune", "-f"},
			Skip:    dockerAvailable,
		},
		{
			Name:     "Docker: truncate container logs > 50MB",
			NeedRoot: true,
			Func: func(logf func(string)) error {
				return findAndTruncate("/var/lib/docker/containers", "*-json.log", 50*1024*1024, logf)
			},
			Skip: linuxOnly(func() string {
				if !dirExists("/var/lib/docker/containers") {
					return "no docker containers dir"
				}
				return ""
			}),
		},
		{
			Name:     "Dokploy: remove logs older than 7 days",
			NeedRoot: true,
			Func: func(logf func(string)) error {
				return removeOlderThan("/etc/dokploy/logs", 7*24*time.Hour, logf)
			},
			Skip: func() string {
				if !dirExists("/etc/dokploy/logs") {
					return "no dokploy logs dir"
				}
				return ""
			},
		},
		{
			Name:     "Dokploy: truncate Traefik logs > 100MB",
			NeedRoot: true,
			Func: func(logf func(string)) error {
				return findAndTruncate("/etc/dokploy/traefik", "*.log", 100*1024*1024, logf)
			},
			Skip: func() string {
				if !dirExists("/etc/dokploy/traefik") {
					return "no traefik dir"
				}
				return ""
			},
		},
		{
			Name:     "APT: clean package cache",
			Command:  []string{"apt-get", "clean", "-y"},
			NeedRoot: true,
			Skip: linuxOnly(func() string {
				if !haveCmd("apt-get") {
					return "apt-get not installed"
				}
				return ""
			}),
		},
		{
			Name:     "APT: autoremove unused packages",
			Command:  []string{"apt-get", "autoremove", "--purge", "-y"},
			NeedRoot: true,
			Skip: linuxOnly(func() string {
				if !haveCmd("apt-get") {
					return "apt-get not installed"
				}
				return ""
			}),
		},
		{
			Name:     "Journal: vacuum to 200MB",
			Command:  []string{"journalctl", "--vacuum-size=200M"},
			NeedRoot: true,
			Skip: func() string {
				if !haveCmd("journalctl") {
					return "journalctl not installed"
				}
				return ""
			},
		},
		{
			Name:     "Journal: vacuum older than 7 days",
			Command:  []string{"journalctl", "--vacuum-time=7d"},
			NeedRoot: true,
			Skip: func() string {
				if !haveCmd("journalctl") {
					return "journalctl not installed"
				}
				return ""
			},
		},
		{
			Name:     "/var/log: truncate files > 100MB",
			NeedRoot: true,
			Func: func(logf func(string)) error {
				return findAndTruncate("/var/log", "*.log", 100*1024*1024, logf)
			},
			Skip: linuxOnly(nil),
		},
		{
			Name:     "/var/log: remove rotated logs older than 7 days",
			NeedRoot: true,
			Func: func(logf func(string)) error {
				return removeRotatedLogs("/var/log", 7*24*time.Hour, logf)
			},
			Skip: linuxOnly(nil),
		},
		{
			Name: "/tmp: clear files older than 3 days",
			Func: func(logf func(string)) error {
				return removeOlderThan("/tmp", 3*24*time.Hour, logf)
			},
		},
		{
			Name:     "Snap: remove disabled revisions",
			NeedRoot: true,
			Func:     removeSnapDisabled,
			Skip: func() string {
				if !haveCmd("snap") {
					return "snap not installed"
				}
				return ""
			},
		},
	}
}

func runCmd(args []string, logf func(string)) error {
	cmd := exec.Command(args[0], args[1:]...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	var wg sync.WaitGroup
	stream := func(r io.Reader) {
		defer wg.Done()
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		for sc.Scan() {
			logf(sc.Text())
		}
	}
	wg.Add(2)
	go stream(stdout)
	go stream(stderr)
	wg.Wait()
	return cmd.Wait()
}

func findAndTruncate(root, pattern string, minSize int64, logf func(string)) error {
	count := 0
	var reclaimed int64
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		matched, _ := filepath.Match(pattern, d.Name())
		if !matched {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		if info.Size() < minSize {
			return nil
		}
		logf(fmt.Sprintf("truncate %s (%s)", path, FormatBytes(uint64(info.Size()))))
		if err := os.Truncate(path, 0); err != nil {
			logf("  ! " + err.Error())
			return nil
		}
		reclaimed += info.Size()
		count++
		return nil
	})
	if count > 0 {
		logf(fmt.Sprintf("truncated %d files, reclaimed %s", count, FormatBytes(uint64(reclaimed))))
	} else {
		logf("nothing to truncate")
	}
	return err
}

func removeOlderThan(root string, age time.Duration, logf func(string)) error {
	cutoff := time.Now().Add(-age)
	count := 0
	var reclaimed int64
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		if info.ModTime().After(cutoff) {
			return nil
		}
		size := info.Size()
		if err := os.Remove(path); err != nil {
			return nil
		}
		reclaimed += size
		count++
		if count <= 20 {
			logf(fmt.Sprintf("remove %s (%s)", path, FormatBytes(uint64(size))))
		} else if count == 21 {
			logf("... (further removals suppressed)")
		}
		return nil
	})
	logf(fmt.Sprintf("removed %d files, reclaimed %s", count, FormatBytes(uint64(reclaimed))))
	return err
}

func removeRotatedLogs(root string, age time.Duration, logf func(string)) error {
	cutoff := time.Now().Add(-age)
	count := 0
	var reclaimed int64
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			return nil
		}
		name := d.Name()
		if !(strings.HasSuffix(name, ".gz") || strings.HasSuffix(name, ".1") || strings.HasSuffix(name, ".old")) {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		if info.ModTime().After(cutoff) {
			return nil
		}
		size := info.Size()
		if err := os.Remove(path); err != nil {
			return nil
		}
		reclaimed += size
		count++
		if count <= 20 {
			logf(fmt.Sprintf("remove %s (%s)", path, FormatBytes(uint64(size))))
		} else if count == 21 {
			logf("... (further removals suppressed)")
		}
		return nil
	})
	logf(fmt.Sprintf("removed %d files, reclaimed %s", count, FormatBytes(uint64(reclaimed))))
	return err
}

func removeSnapDisabled(logf func(string)) error {
	out, err := exec.Command("snap", "list", "--all").Output()
	if err != nil {
		return err
	}
	sc := bufio.NewScanner(strings.NewReader(string(out)))
	sc.Scan() // header
	count := 0
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 6 {
			continue
		}
		if !strings.Contains(fields[5], "disabled") {
			continue
		}
		name, rev := fields[0], fields[2]
		logf(fmt.Sprintf("snap remove %s revision=%s", name, rev))
		if err := runCmd([]string{"snap", "remove", name, "--revision=" + rev}, logf); err != nil {
			logf("  ! " + err.Error())
			continue
		}
		count++
	}
	logf(fmt.Sprintf("removed %d disabled snap revisions", count))
	return nil
}

// BuildDemoTasks builds a set of fake tasks for showcasing the UI.
func BuildDemoTasks() []Task {
	demo := func(name string, minMs, maxMs int, lines ...string) Task {
		return Task{
			Name: name,
			Func: func(logf func(string)) error {
				total := time.Duration(minMs+rand.Intn(maxMs-minMs+1)) * time.Millisecond
				per := total / time.Duration(len(lines)+1)
				for _, l := range lines {
					time.Sleep(per)
					logf(l)
				}
				time.Sleep(per)
				return nil
			},
		}
	}
	return []Task{
		demo("Docker: prune stopped containers", 400, 900,
			"Deleted Containers: 3",
			"Total reclaimed space: 128.4 MB",
		),
		demo("Docker: prune dangling & unused images", 1500, 3000,
			"untagged: nginx@sha256:1a2b3c...",
			"deleted: sha256:abcdef012345",
			"deleted: sha256:12345678abcd",
			"deleted: sha256:fedcba987654",
			"Total reclaimed space: 12.7 GB",
		),
		demo("Docker: prune unused networks", 200, 500,
			"Deleted Networks: bridge_1, tmp_ci",
		),
		demo("Docker: prune build cache", 1200, 2200,
			"Deleted build cache objects: 214",
			"Total reclaimed space: 4.8 GB",
		),
		demo("Docker: prune unattached volumes", 500, 1000,
			"Deleted Volumes: postgres-old, redis-tmp",
			"Total reclaimed space: 812 MB",
		),
		demo("Docker: truncate container logs > 50MB", 400, 900,
			"truncate /var/lib/docker/containers/abc/abc-json.log (312 MB)",
			"truncate /var/lib/docker/containers/def/def-json.log (98 MB)",
			"truncated 2 files, reclaimed 410 MB",
		),
		demo("Dokploy: remove logs older than 7 days", 300, 700,
			"remove /etc/dokploy/logs/build-2023-11-01.log (14 MB)",
			"remove /etc/dokploy/logs/build-2023-11-02.log (11 MB)",
			"removed 12 files, reclaimed 148 MB",
		),
		demo("Dokploy: truncate Traefik logs > 100MB", 200, 500,
			"truncate /etc/dokploy/traefik/access.log (1.2 GB)",
			"truncated 1 file, reclaimed 1.2 GB",
		),
		demo("APT: clean package cache", 200, 500,
			"Reading package lists...",
		),
		demo("APT: autoremove unused packages", 1000, 2000,
			"Removing linux-image-5.15.0-91-generic",
			"Removing linux-modules-5.15.0-91-generic",
			"Freed 780 MB",
		),
		demo("Journal: vacuum to 200MB", 400, 900,
			"Deleted archived journal /var/log/journal/abc.journal (312 MB)",
			"Vacuuming done, freed 1.4 GB",
		),
		demo("Journal: vacuum older than 7 days", 200, 500,
			"Vacuuming done, freed 0 B",
		),
		demo("/var/log: truncate files > 100MB", 400, 900,
			"truncate /var/log/syslog (218 MB)",
			"truncated 1 files, reclaimed 218 MB",
		),
		demo("/var/log: remove rotated logs older than 7 days", 300, 600,
			"remove /var/log/syslog.1 (98 MB)",
			"remove /var/log/kern.log.2.gz (12 MB)",
			"removed 8 files, reclaimed 340 MB",
		),
		demo("/tmp: clear files older than 3 days", 200, 500,
			"removed 42 files, reclaimed 128 MB",
		),
		demo("Snap: remove disabled revisions", 800, 1600,
			"snap remove core20 revision=1974",
			"snap remove firefox revision=3600",
			"removed 2 disabled snap revisions",
		),
	}
}
