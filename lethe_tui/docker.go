package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/image"
	"github.com/docker/docker/client"
	"github.com/docker/docker/pkg/jsonmessage"
	"github.com/docker/docker/pkg/stdcopy"
)

// runParams is everything needed to launch the pipeline container. It is the
// single source of truth for both the command preview and the actual run.
type runParams struct {
	Image      string
	InputDir   string
	OutputDir  string
	StateDir   string
	Args       []string // arguments after the image (the lethe CLI args)
	AlwaysPull bool
	User       string // --user value ("" = image default, root)
}

func (p runParams) binds() []string {
	return []string{
		p.InputDir + ":/input:ro",
		p.OutputDir + ":/output",
		p.StateDir + ":/app/db", // pseudonym lookup tables (--state-dir default)
	}
}

// shellCommand renders an equivalent `docker run` command line.
func (p runParams) shellCommand() string {
	parts := []string{"docker", "run", "--rm", "-it"}
	if p.User != "" {
		parts = append(parts, "--user", p.User)
	}
	for _, b := range p.binds() {
		parts = append(parts, "-v", shellQuote(b))
	}
	parts = append(parts, p.Image)
	for _, a := range p.Args {
		parts = append(parts, shellQuote(a))
	}
	return strings.Join(parts, " ")
}

func shellQuote(s string) string {
	if s == "" {
		return "''"
	}
	if strings.ContainsAny(s, " \t\n'\"\\$`!*?[]{}()<>|&;#~") {
		return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
	}
	return s
}

// ---- messages sent from the run goroutine to the UI ----

type runPhase int

const (
	phasePulling runPhase = iota
	phaseStarting
	phaseRunning
	phaseStopping
	phaseDone
)

type logLine struct {
	text   string
	system bool // a message from the TUI itself, not container output
}

type logMsg struct{ lines []logLine }

type phaseMsg struct {
	phase runPhase
	id    string
}

type doneMsg struct {
	exitCode int64
	err      error
}

// batchMsg carries several run messages drained from the channel at once, so
// that a chatty container does not trigger a re-render per line.
type batchMsg struct {
	msgs   []tea.Msg
	closed bool
}

type dockerStatusMsg struct {
	version string
	target  string // "uid:gid" to run as on this host, if needed (see userTarget)
	err     error
}

type stopResultMsg struct{ err error }

func checkDocker(cli *client.Client) tea.Cmd {
	return func() tea.Msg {
		if cli == nil {
			return dockerStatusMsg{err: errors.New("no docker client")}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		v, err := cli.ServerVersion(ctx)
		if err != nil {
			return dockerStatusMsg{err: err}
		}
		target, _ := hostUserTarget(ctx, cli)
		return dockerStatusMsg{version: v.Version, target: target}
	}
}

// listen waits for the next message from the run goroutine, then drains
// whatever else is immediately available.
func listen(ch <-chan tea.Msg) tea.Cmd {
	return func() tea.Msg {
		first, ok := <-ch
		if !ok {
			return batchMsg{closed: true}
		}
		b := batchMsg{msgs: []tea.Msg{first}}
		for len(b.msgs) < 1000 {
			select {
			case m, ok := <-ch:
				if !ok {
					b.closed = true
					return b
				}
				b.msgs = append(b.msgs, m)
			default:
				return b
			}
		}
		return b
	}
}

func stopContainer(cli *client.Client, id string) tea.Cmd {
	return func() tea.Msg {
		timeout := 10
		err := cli.ContainerStop(context.Background(), id, container.StopOptions{Timeout: &timeout})
		return stopResultMsg{err: err}
	}
}

// runPipeline pulls the image if needed, creates and starts the container,
// streams its logs and reports the exit code. It closes ch when done.
func runPipeline(cli *client.Client, p runParams, name string, cols int, ch chan<- tea.Msg) {
	defer close(ch)
	ctx := context.Background()
	sys := func(format string, args ...any) {
		ch <- logMsg{lines: []logLine{{text: fmt.Sprintf(format, args...), system: true}}}
	}
	fail := func(err error) { ch <- doneMsg{exitCode: -1, err: err} }

	// 1. Make sure the image is available.
	_, err := cli.ImageInspect(ctx, p.Image)
	switch {
	case err == nil && !p.AlwaysPull:
		sys("Using local image %s", p.Image)
	case err == nil || client.IsErrNotFound(err):
		ch <- phaseMsg{phase: phasePulling}
		if err != nil {
			sys("Image %s not found locally, pulling it…", p.Image)
		} else {
			sys("Pulling latest %s…", p.Image)
		}
		if err := pullImage(ctx, cli, p.Image, sys); err != nil {
			fail(fmt.Errorf("pulling image: %w", err))
			return
		}
	default:
		fail(fmt.Errorf("inspecting image: %w", err))
		return
	}

	// 2. Create the container.
	ch <- phaseMsg{phase: phaseStarting}
	var imageLabels map[string]string
	if img, err := cli.ImageInspect(ctx, p.Image); err == nil && img.Config != nil {
		imageLabels = img.Config.Labels
	}
	user := containerUser(ctx, cli, imageLabels, sys)
	if user != p.User {
		// The decision changed since the preview (e.g. the image was just
		// pulled): show the command that actually runs.
		p.User = user
		sys("$ %s", p.shellCommand())
	}
	cfg := &container.Config{
		Image: p.Image,
		Cmd:   p.Args,
		User:  user, // "" keeps the image default (root)
		// No TTY, but ask Rich (used by lethe) for colours and a sensible width.
		Env:    []string{"FORCE_COLOR=1", fmt.Sprintf("COLUMNS=%d", max(cols, 80))},
		Labels: map[string]string{"org.lethe.launcher": "lethe-tui"},
	}
	hostCfg := &container.HostConfig{Binds: p.binds()}
	resp, err := cli.ContainerCreate(ctx, cfg, hostCfg, nil, nil, name)
	if err != nil {
		fail(fmt.Errorf("creating container: %w", err))
		return
	}
	for _, w := range resp.Warnings {
		sys("warning: %s", w)
	}
	sys("Created container %s (%s)", name, shortID(resp.ID))

	// Register the wait before starting to avoid missing a fast exit.
	waitCh, waitErrCh := cli.ContainerWait(ctx, resp.ID, container.WaitConditionNextExit)
	if err := cli.ContainerStart(ctx, resp.ID, container.StartOptions{}); err != nil {
		fail(fmt.Errorf("starting container: %w", err))
		return
	}
	ch <- phaseMsg{phase: phaseRunning, id: resp.ID}

	// 3. Stream logs until the container exits.
	rc, err := cli.ContainerLogs(ctx, resp.ID, container.LogsOptions{
		ShowStdout: true, ShowStderr: true, Follow: true,
	})
	if err != nil {
		sys("cannot attach to logs: %v", err)
	} else {
		w := &lineWriter{emit: func(s string) { ch <- logMsg{lines: []logLine{{text: s}}} }}
		if _, err := stdcopy.StdCopy(w, w, rc); err != nil && !errors.Is(err, io.EOF) {
			sys("log stream ended: %v", err)
		}
		w.flush()
		rc.Close()
	}

	// 4. Exit status.
	var result doneMsg
	select {
	case r := <-waitCh:
		result = doneMsg{exitCode: r.StatusCode}
		if r.Error != nil && r.Error.Message != "" {
			result.err = errors.New(r.Error.Message)
		}
	case err := <-waitErrCh:
		result = doneMsg{exitCode: -1, err: fmt.Errorf("waiting for container: %w", err)}
	}

	ch <- result
}

func pullImage(ctx context.Context, cli *client.Client, ref string, sys func(string, ...any)) error {
	rc, err := cli.ImagePull(ctx, ref, image.PullOptions{})
	if err != nil {
		return err
	}
	defer rc.Close()
	dec := json.NewDecoder(rc)
	for {
		var m jsonmessage.JSONMessage
		if err := dec.Decode(&m); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		if m.Error != nil {
			return errors.New(m.Error.Message)
		}
		// Skip the very chatty per-chunk progress updates.
		if m.Progress != nil || m.Status == "Downloading" || m.Status == "Extracting" || m.Status == "Waiting" {
			continue
		}
		if m.ID != "" {
			sys("%s: %s", m.ID, m.Status)
		} else if m.Status != "" {
			sys("%s", m.Status)
		}
	}
}

func shortID(id string) string {
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

// lineWriter splits a byte stream into lines. Carriage-return "redraws" are
// collapsed to the last segment, since the log view is append-only.
type lineWriter struct {
	buf  []byte
	emit func(string)
}

func (w *lineWriter) Write(p []byte) (int, error) {
	w.buf = append(w.buf, p...)
	for {
		i := bytes.IndexByte(w.buf, '\n')
		if i < 0 {
			break
		}
		w.emit(collapseCR(string(w.buf[:i])))
		w.buf = w.buf[i+1:]
	}
	return len(p), nil
}

func (w *lineWriter) flush() {
	if len(w.buf) > 0 {
		w.emit(collapseCR(string(w.buf)))
		w.buf = nil
	}
}

func collapseCR(s string) string {
	s = strings.TrimRight(s, "\r")
	if i := strings.LastIndexByte(s, '\r'); i >= 0 {
		return s[i+1:]
	}
	return s
}
