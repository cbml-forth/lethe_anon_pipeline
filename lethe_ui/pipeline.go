package main

// Pipeline parameters, the docker command and the container run. This mirrors
// lethe_tui (docker.go, form.go, ownership.go): keep the two in sync.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	goruntime "runtime"
	"strconv"
	"strings"
	"time"

	"github.com/docker/docker/api/types/container"
	"github.com/docker/docker/api/types/image"
	"github.com/docker/docker/api/types/system"
	"github.com/docker/docker/client"
	"github.com/docker/docker/pkg/jsonmessage"
	"github.com/docker/docker/pkg/stdcopy"
)

// Form is the run form as edited in the frontend.
type Form struct {
	SiteID          string    `json:"siteId"`
	InputDir        string    `json:"inputDir"`
	OutputDir       string    `json:"outputDir"`
	CTP             bool      `json:"ctp"`
	Pseudonymize    bool      `json:"pseudonymize"`
	PseudonymPrefix string    `json:"pseudonymPrefix"`
	OCR             string    `json:"ocr"` // "", "tesseract" or "paddle"
	Threads         string    `json:"threads"`
	Hierarchical    bool      `json:"hierarchical"`
	ExtractTags     bool      `json:"extractTags"`
	Verbose         Verbosity `json:"verbose"` // 0, 1 or 2
	Image           string    `json:"image"`
	AlwaysPull      bool      `json:"alwaysPull"`
}

func formFromConfig(c Config) Form {
	return Form{
		SiteID:          c.SiteID,
		InputDir:        c.InputDir,
		OutputDir:       c.OutputDir,
		CTP:             c.CTP,
		Pseudonymize:    c.Pseudonymize,
		PseudonymPrefix: c.PseudonymPrefix,
		OCR:             c.OCR,
		Threads:         strconv.Itoa(c.Threads),
		Hierarchical:    c.Hierarchical,
		ExtractTags:     c.ExtractTags,
		Verbose:         c.Verbose,
		Image:           c.Image,
		AlwaysPull:      c.AlwaysPull,
	}
}

func (f Form) toConfig() Config {
	threads, err := strconv.Atoi(strings.TrimSpace(f.Threads))
	if err != nil || threads <= 0 {
		threads = 10
	}
	return Config{
		SiteID:          strings.TrimSpace(f.SiteID),
		PseudonymPrefix: f.PseudonymPrefix,
		Image:           strings.TrimSpace(f.Image),
		InputDir:        strings.TrimSpace(f.InputDir),
		OutputDir:       strings.TrimSpace(f.OutputDir),
		CTP:             f.CTP,
		Pseudonymize:    f.Pseudonymize,
		OCR:             f.OCR,
		Threads:         threads,
		Hierarchical:    f.Hierarchical,
		ExtractTags:     f.ExtractTags,
		Verbose:         min(max(f.Verbose, 0), maxVerbosity),
		AlwaysPull:      f.AlwaysPull,
	}
}

var siteIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// validate returns an error message per invalid field, keyed by the field's
// JSON name.
func (f Form) validate() map[string]string {
	errs := map[string]string{}
	if s := strings.TrimSpace(f.SiteID); s == "" {
		errs["siteId"] = "required"
	} else if !siteIDRe.MatchString(s) {
		errs["siteId"] = "only letters, digits, '-' and '_'"
	}
	in := absPath(f.InputDir)
	if in == "" {
		errs["inputDir"] = "required"
	} else if st, err := os.Stat(in); err != nil {
		errs["inputDir"] = "does not exist"
	} else if !st.IsDir() {
		errs["inputDir"] = "not a folder"
	}
	out := absPath(f.OutputDir)
	if out == "" {
		errs["outputDir"] = "required"
	} else if st, err := os.Stat(out); err == nil && !st.IsDir() {
		errs["outputDir"] = "not a folder"
	} else if out == in {
		errs["outputDir"] = "must differ from the input folder"
	}
	if n, err := strconv.Atoi(strings.TrimSpace(f.Threads)); err != nil || n < 1 || n > 512 {
		errs["threads"] = "a number between 1 and 512"
	}
	if strings.TrimSpace(f.Image) == "" {
		errs["image"] = "required"
	}
	return errs
}

// args builds the lethe CLI arguments (after the image name).
func (f Form) args() []string {
	args := []string{"run"}
	if f.CTP {
		args = append(args, "--ctp")
	} else {
		args = append(args, "--no-ctp")
	}
	if f.Pseudonymize {
		args = append(args, "--pseudonymize")
		if p := strings.TrimSpace(f.PseudonymPrefix); p != "" {
			args = append(args, "--pseudonym-prefix", p)
		}
	}
	switch f.OCR {
	case "tesseract":
		args = append(args, "--ocr")
	case "paddle":
		args = append(args, "--paddle-ocr")
	}
	args = append(args, "--threads", strings.TrimSpace(f.Threads))
	if f.Hierarchical {
		args = append(args, "--hierarchical")
	} else {
		args = append(args, "--no-hierarchical")
	}
	if f.ExtractTags {
		args = append(args, "--tags-extract")
	} else {
		args = append(args, "--no-tags-extract")
	}
	if v := f.Verbose.flag(); v != "" {
		args = append(args, v)
	}
	return append(args, strings.TrimSpace(f.SiteID))
}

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

func (f Form) params(stateDir, user string) runParams {
	return runParams{
		Image:      strings.TrimSpace(f.Image),
		InputDir:   absPath(f.InputDir),
		OutputDir:  absPath(f.OutputDir),
		StateDir:   stateDir,
		Args:       f.args(),
		AlwaysPull: f.AlwaysPull,
		User:       user,
	}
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

func expandPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			p = filepath.Join(home, p[1:])
		}
	}
	return p
}

func absPath(p string) string {
	p = expandPath(p)
	if p == "" {
		return ""
	}
	if a, err := filepath.Abs(p); err == nil {
		return a
	}
	return filepath.Clean(p)
}

// ---- file ownership on Linux ----
//
// With a regular (rootful) Docker daemon on Linux, files a container writes to
// bind mounts belong to the container's user: root by default. Images
// labelled org.lethe.supports-non-root=true can run as any user, so the
// container runs with --user <uid>:<gid> and the files belong to the user
// running the app. Older images run as root.
//
// --user is not needed, and would be wrong, on macOS/Windows and Docker
// Desktop for Linux (which map ownership already), with rootless
// Docker/Podman (container root already maps to the user), and when the app
// itself runs as root.

const labelNonRoot = "org.lethe.supports-non-root"

// userTarget returns "uid:gid" if the container should run as the current
// user, or "" with the reason why not.
func userTarget(goos string, uid, gid int, info system.Info) (target, reason string) {
	switch {
	case goos != "linux":
		return "", "not needed on " + goos
	case uid == 0:
		return "", "running as root"
	case uid < 0 || gid < 0:
		return "", "unknown user id"
	case strings.Contains(strings.ToLower(info.OperatingSystem), "docker desktop"):
		return "", "Docker Desktop maps file ownership"
	}
	for _, opt := range info.SecurityOptions {
		if strings.Contains(opt, "name=rootless") {
			return "", "rootless Docker maps file ownership"
		}
	}
	return fmt.Sprintf("%d:%d", uid, gid), ""
}

// hostUserTarget is userTarget for this host and Docker daemon.
func hostUserTarget(ctx context.Context, cli *client.Client) (string, error) {
	if goruntime.GOOS != "linux" {
		return "", nil
	}
	info, err := cli.Info(ctx)
	if err != nil {
		return "", err
	}
	target, _ := userTarget(goruntime.GOOS, os.Getuid(), os.Getgid(), info)
	return target, nil
}

// runAsUser returns the --user value: target if the image supports running
// as a non-root user, "" (the image default, root) otherwise.
func runAsUser(target string, imageLabels map[string]string) string {
	if imageLabels[labelNonRoot] == "true" {
		return target
	}
	return ""
}

// imageLabels returns the labels of a local image; found is false if the
// image is not available locally.
func imageLabels(ctx context.Context, cli *client.Client, ref string) (labels map[string]string, found bool) {
	img, err := cli.ImageInspect(ctx, ref)
	if err != nil {
		return nil, false
	}
	if img.Config != nil {
		labels = img.Config.Labels
	}
	return labels, true
}

// ---- running the container ----

// LogLine is a line of the run log.
type LogLine struct {
	Text   string `json:"text"`
	System bool   `json:"system"` // a message from the app itself, not container output
}

// runEvents receives the progress of a run.
type runEvents struct {
	log   func(LogLine)
	phase func(phase, id string) // "pulling", "starting", "running"
	done  func(exitCode int64, err error)
}

// runPipeline pulls the image if needed, runs the container and streams its
// logs until it exits. It reports exactly one done event.
func runPipeline(ctx context.Context, cli *client.Client, p runParams, name string, ev runEvents) {
	sys := func(format string, args ...any) {
		ev.log(LogLine{Text: fmt.Sprintf(format, args...), System: true})
	}
	fail := func(err error) { ev.done(-1, err) }

	// 1. Make sure the image is available.
	_, err := cli.ImageInspect(ctx, p.Image)
	switch {
	case err == nil && !p.AlwaysPull:
		sys("Using local image %s", p.Image)
	case err == nil || client.IsErrNotFound(err):
		ev.phase("pulling", "")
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

	// 2. Create the container, as the current user if the image supports it.
	ev.phase("starting", "")
	labels, _ := imageLabels(ctx, cli, p.Image)
	user := ""
	if target, err := hostUserTarget(ctx, cli); err != nil {
		sys("could not query Docker (%v): output files may be owned by root", err)
	} else if user = runAsUser(target, labels); user != "" {
		sys("Running the container as user %s", user)
	} else if target != "" {
		sys("This image must run as root: output files will be owned by root (use a newer image to avoid this)")
	}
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
		// No TTY: ask Rich (used by lethe) for a sensible width, no colours.
		Env:    []string{"COLUMNS=120", "NO_COLOR=1"},
		Labels: map[string]string{"org.lethe.launcher": "lethe-ui"},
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
	ev.phase("running", resp.ID)

	// 3. Stream logs until the container exits.
	rc, err := cli.ContainerLogs(ctx, resp.ID, container.LogsOptions{
		ShowStdout: true, ShowStderr: true, Follow: true,
	})
	if err != nil {
		sys("cannot attach to logs: %v", err)
	} else {
		w := &lineWriter{emit: func(s string) { ev.log(LogLine{Text: stripANSI(s)}) }}
		if _, err := stdcopy.StdCopy(w, w, rc); err != nil && !errors.Is(err, io.EOF) {
			sys("log stream ended: %v", err)
		}
		w.flush()
		rc.Close()
	}

	// 4. Exit status.
	select {
	case r := <-waitCh:
		var err error
		if r.Error != nil && r.Error.Message != "" {
			err = errors.New(r.Error.Message)
		}
		ev.done(r.StatusCode, err)
	case err := <-waitErrCh:
		ev.done(-1, fmt.Errorf("waiting for container: %w", err))
	}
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

func containerName(t time.Time) string {
	return "lethe-" + t.Format("20060102-150405")
}

func shortID(id string) string {
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

// ansiRe matches CSI and OSC escape sequences.
var ansiRe = regexp.MustCompile("\x1b\\[[0-9;?]*[ -/]*[@-~]|\x1b\\][^\x07\x1b]*(?:\x07|\x1b\\\\)")

func stripANSI(s string) string { return ansiRe.ReplaceAllString(s, "") }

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
