package main

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/docker/docker/api/types/system"
	"github.com/docker/docker/client"
)

// File ownership on Linux.
//
// With a regular (rootful) Docker daemon on Linux, files a container writes to
// bind mounts belong to the container's user: root by default. Images
// labelled org.lethe.supports-non-root=true can run as any user, so the
// container runs with --user <uid>:<gid> and the files belong to the user
// running the TUI. Older images run as root.
//
// --user is not needed, and would be wrong, when:
//   - the host is not Linux: Docker Desktop on macOS/Windows maps bind-mount
//     ownership to the host user already;
//   - Docker Desktop for Linux: same mapping, via its VM file sharing;
//   - rootless Docker/Podman: container root already maps to the host user,
//     and our UID inside would map to a subordinate UID instead;
//   - the TUI itself runs as root.

// labelNonRoot marks images that can run as an arbitrary non-root user.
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
	if runtime.GOOS != "linux" {
		return "", nil
	}
	info, err := cli.Info(ctx)
	if err != nil {
		return "", err
	}
	target, _ := userTarget(runtime.GOOS, os.Getuid(), os.Getgid(), info)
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

// containerUser returns the --user value for a run ("" = image default) and
// logs what it decided.
func containerUser(ctx context.Context, cli *client.Client, imageLabels map[string]string, sys func(string, ...any)) string {
	target, err := hostUserTarget(ctx, cli)
	if err != nil {
		sys("could not query Docker (%v): output files may be owned by root", err)
		return ""
	}
	user := runAsUser(target, imageLabels)
	switch {
	case user != "":
		sys("Running the container as user %s", user)
	case target != "":
		sys("This image must run as root: output files will be owned by root (use a newer image to avoid this)")
	}
	return user
}

// imageInfoMsg reports whether a local image supports --user. found is false
// when the image is not available locally (yet).
type imageInfoMsg struct {
	image   string
	found   bool
	nonRoot bool
}

// inspectImage looks up the labels of a local image.
func inspectImage(cli *client.Client, ref string) tea.Cmd {
	if cli == nil || ref == "" {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		img, err := cli.ImageInspect(ctx, ref)
		if err != nil {
			return imageInfoMsg{image: ref}
		}
		var labels map[string]string
		if img.Config != nil {
			labels = img.Config.Labels
		}
		return imageInfoMsg{image: ref, found: true, nonRoot: labels[labelNonRoot] == "true"}
	}
}
