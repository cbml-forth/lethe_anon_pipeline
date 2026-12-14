package main

import (
	"context"
	"errors"
	"log"
	"os"
	"os/exec"
	goruntime "runtime"
	"sync"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/client"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// Events sent to the frontend during a run.
const (
	evLog   = "run:log"   // []LogLine
	evPhase = "run:phase" // PhaseEvent
	evDone  = "run:done"  // DoneEvent
)

type PhaseEvent struct {
	Phase string `json:"phase"` // "pulling", "starting", "running", "stopping"
	ID    string `json:"id"`
}

type DoneEvent struct {
	ExitCode int64  `json:"exitCode"`
	Error    string `json:"error"`
	Stopped  bool   `json:"stopped"` // the user asked to stop the run
}

// App is bound to the frontend: its exported methods are callable from
// JavaScript as window.go.main.App.<Method>.
type App struct {
	ctx      context.Context
	cli      *client.Client
	cliErr   error
	stateDir string

	mu         sync.Mutex
	userTarget string // "uid:gid" to run as on this host ("" = not needed)
	run        *activeRun
}

type activeRun struct {
	name          string
	id            string
	outputDir     string
	stopRequested bool
	done          bool
}

func NewApp() *App {
	return &App{stateDir: defaultStateDir()}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	a.cli, a.cliErr = client.NewClientWithOpts(client.FromEnv, client.WithAPIVersionNegotiation())
	if a.cliErr != nil {
		log.Println("docker client:", a.cliErr)
	}
}

// beforeClose asks for confirmation while a run is in progress.
func (a *App) beforeClose(ctx context.Context) (prevent bool) {
	a.mu.Lock()
	running := a.run != nil && !a.run.done
	a.mu.Unlock()
	if !running {
		return false
	}
	answer, err := runtime.MessageDialog(ctx, runtime.MessageDialogOptions{
		Type:          runtime.QuestionDialog,
		Title:         "Quit Lethe-UI?",
		Message:       "The pipeline is still running. Its container keeps running in Docker after you quit.",
		Buttons:       []string{"Quit", "Cancel"},
		DefaultButton: "Cancel",
		CancelButton:  "Cancel",
	})
	return err == nil && answer != "Quit" && answer != "Yes"
}

func (a *App) shutdown(ctx context.Context) {
	if a.cli != nil {
		a.cli.Close()
	}
}

// ---- methods called by the frontend ----

// InitState is what the frontend needs at start.
type InitState struct {
	Form     Form   `json:"form"`
	StateDir string `json:"stateDir"`
	Error    string `json:"error"` // problem with the config file
}

// Init returns the saved settings.
func (a *App) Init() InitState {
	cfg, err := loadConfig(a.stateDir)
	st := InitState{Form: formFromConfig(cfg), StateDir: a.stateDir}
	if err != nil {
		st.Error = err.Error()
	}
	return st
}

type DockerStatus struct {
	OK      bool   `json:"ok"`
	Version string `json:"version"`
	Error   string `json:"error"`
}

// CheckDocker reports whether the Docker daemon is reachable.
func (a *App) CheckDocker() DockerStatus {
	if a.cli == nil {
		msg := "no Docker client"
		if a.cliErr != nil {
			msg = a.cliErr.Error()
		}
		return DockerStatus{Error: msg}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	v, err := a.cli.ServerVersion(ctx)
	if err != nil {
		return DockerStatus{Error: err.Error()}
	}
	target, _ := hostUserTarget(ctx, a.cli)
	a.mu.Lock()
	a.userTarget = target
	a.mu.Unlock()
	return DockerStatus{OK: true, Version: v.Version}
}

type Preview struct {
	Command string            `json:"command"`
	Errors  map[string]string `json:"errors"`
}

// Preview validates the form and renders the docker command. The command
// includes --user when the run will use it; for an image not pulled yet this
// is decided after the pull.
func (a *App) Preview(f Form) Preview {
	return Preview{
		Command: f.params(a.stateDir, a.previewUser(f.Image)).shellCommand(),
		Errors:  f.validate(),
	}
}

func (a *App) previewUser(ref string) string {
	a.mu.Lock()
	target := a.userTarget
	a.mu.Unlock()
	if target == "" || a.cli == nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	labels, _ := imageLabels(ctx, a.cli, ref)
	return runAsUser(target, labels)
}

// StartRun saves the settings and starts the pipeline. Progress is reported
// with the run:* events. It returns an error message, or "".
func (a *App) StartRun(f Form) string {
	if errs := f.validate(); len(errs) > 0 {
		return "Please fix the highlighted fields first"
	}
	if st := a.CheckDocker(); !st.OK {
		return "Docker is not available: " + st.Error
	}
	a.mu.Lock()
	if a.run != nil && !a.run.done {
		a.mu.Unlock()
		return "A run is already in progress"
	}
	a.mu.Unlock()

	p := f.params(a.stateDir, a.previewUser(f.Image))
	if err := os.MkdirAll(p.OutputDir, 0o755); err != nil {
		return "Cannot create the output folder: " + err.Error()
	}
	if err := saveConfig(a.stateDir, f.toConfig()); err != nil {
		log.Println("saving config:", err)
	}

	run := &activeRun{name: containerName(time.Now()), outputDir: p.OutputDir}
	a.mu.Lock()
	a.run = run
	a.mu.Unlock()

	logs := newLogBatcher(func(lines []LogLine) { runtime.EventsEmit(a.ctx, evLog, lines) })
	logs.add(LogLine{Text: "$ " + p.shellCommand(), System: true})
	go func() {
		runPipeline(context.Background(), a.cli, p, run.name, runEvents{
			log: logs.add,
			phase: func(phase, id string) {
				logs.flush()
				a.mu.Lock()
				if id != "" {
					run.id = id
				}
				a.mu.Unlock()
				runtime.EventsEmit(a.ctx, evPhase, PhaseEvent{Phase: phase, ID: id})
			},
			done: func(code int64, err error) {
				logs.close()
				a.mu.Lock()
				run.done = true
				ev := DoneEvent{ExitCode: code, Stopped: run.stopRequested}
				a.mu.Unlock()
				if err != nil {
					ev.Error = err.Error()
				}
				runtime.EventsEmit(a.ctx, evDone, ev)
			},
		})
	}()
	return ""
}

// StopRun stops the running container (SIGTERM, then SIGKILL after 10s).
func (a *App) StopRun() string {
	a.mu.Lock()
	run := a.run
	if run == nil || run.done || run.id == "" {
		a.mu.Unlock()
		return "Nothing to stop yet"
	}
	run.stopRequested = true
	id := run.id
	a.mu.Unlock()

	runtime.EventsEmit(a.ctx, evPhase, PhaseEvent{Phase: "stopping", ID: id})
	go func() {
		timeout := 10
		if err := a.cli.ContainerStop(context.Background(), id, container.StopOptions{Timeout: &timeout}); err != nil {
			runtime.EventsEmit(a.ctx, evLog, []LogLine{{Text: "stop failed: " + err.Error(), System: true}})
		}
	}()
	return ""
}

// SelectDirectory opens a native folder picker, starting from current.
func (a *App) SelectDirectory(title, current string) string {
	opts := runtime.OpenDialogOptions{
		Title:                title,
		CanCreateDirectories: true,
		ResolvesAliases:      true,
	}
	if d := absPath(current); d != "" {
		if st, err := os.Stat(d); err == nil && st.IsDir() {
			opts.DefaultDirectory = d
		}
	}
	dir, err := runtime.OpenDirectoryDialog(a.ctx, opts)
	if err != nil {
		log.Println("folder dialog:", err)
		return ""
	}
	return dir
}

// OpenOutputFolder opens the last run's output folder in the file manager.
func (a *App) OpenOutputFolder() string {
	a.mu.Lock()
	run := a.run
	a.mu.Unlock()
	if run == nil {
		return "No run yet"
	}
	if err := openFolder(run.outputDir); err != nil {
		return err.Error()
	}
	return ""
}

// CopyText puts text on the clipboard.
func (a *App) CopyText(text string) string {
	if err := runtime.ClipboardSetText(a.ctx, text); err != nil {
		return err.Error()
	}
	return ""
}

func openFolder(path string) error {
	if path == "" {
		return errors.New("no folder")
	}
	var cmd *exec.Cmd
	switch goruntime.GOOS {
	case "darwin":
		cmd = exec.Command("open", path)
	case "windows":
		cmd = exec.Command("explorer", path)
	default:
		cmd = exec.Command("xdg-open", path)
	}
	return cmd.Start()
}

// logBatcher sends log lines to the frontend in batches, at most every
// 100ms, so that a chatty container does not flood the event bus.
type logBatcher struct {
	mu      sync.Mutex
	pending []LogLine
	send    func([]LogLine)
	stop    chan struct{}
	stopped chan struct{}
}

func newLogBatcher(send func([]LogLine)) *logBatcher {
	b := &logBatcher{send: send, stop: make(chan struct{}), stopped: make(chan struct{})}
	go func() {
		defer close(b.stopped)
		t := time.NewTicker(100 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				b.flush()
			case <-b.stop:
				b.flush()
				return
			}
		}
	}()
	return b
}

func (b *logBatcher) add(l LogLine) {
	b.mu.Lock()
	b.pending = append(b.pending, l)
	b.mu.Unlock()
}

func (b *logBatcher) flush() {
	b.mu.Lock()
	lines := b.pending
	b.pending = nil
	b.mu.Unlock()
	if len(lines) > 0 {
		b.send(lines)
	}
}

// close flushes what is left and stops the batcher.
func (b *logBatcher) close() {
	close(b.stop)
	<-b.stopped
}
