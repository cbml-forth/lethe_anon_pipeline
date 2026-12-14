package main

import (
	"errors"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/docker/docker/client"
)

func TestDockerRetryWhileUnavailable(t *testing.T) {
	cli, err := client.NewClientWithOpts(client.WithHost("unix:///nonexistent/docker.sock"))
	if err != nil {
		t.Fatal(err)
	}
	var m tea.Model = newModel(defaultConfig(), nil, "/state", cli)
	down := dockerStatusMsg{err: errors.New("cannot connect")}

	m, cmd := m.Update(down)
	if cmd == nil || !m.(model).dockerRetry {
		t.Fatal("an unavailable Docker should schedule a re-check")
	}
	// A second failure (e.g. from ctrl+r) must not start another retry loop.
	if m, cmd = m.Update(down); cmd != nil {
		t.Fatal("only one retry loop should run")
	}
	// The retry tick runs a check.
	m, cmd = m.Update(dockerRetryMsg{})
	if cmd == nil || m.(model).dockerRetry {
		t.Fatal("the retry tick should run a check")
	}
	if _, ok := cmd().(dockerStatusMsg); !ok {
		t.Fatal("the check should report a dockerStatusMsg")
	}
	// Once Docker is up, retrying stops: only the image is looked up.
	m, cmd = m.Update(dockerStatusMsg{version: "29.0"})
	if !m.(model).dockerOK || m.(model).dockerRetry {
		t.Fatal("no more checks once Docker is available")
	}
	if cmd == nil {
		t.Fatal("the image should be inspected once Docker is available")
	}
	if _, ok := cmd().(imageInfoMsg); !ok {
		t.Fatal("expected an image lookup, not another check")
	}
}

func TestNoRetryWithoutClient(t *testing.T) {
	var m tea.Model = newModel(defaultConfig(), nil, "/state", nil)
	if _, cmd := m.Update(dockerStatusMsg{err: errors.New("no docker client")}); cmd != nil {
		t.Fatal("retrying is pointless without a client")
	}
}
