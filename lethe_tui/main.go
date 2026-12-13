// lethe-tui is a terminal frontend for running the LETHE DICOM anonymization
// pipeline in Docker. It is the TUI counterpart of the Wails desktop app in
// ../lethe_ui and shares its state folder (config + pseudonym lookup tables).
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/docker/docker/client"
)

func main() {
	stateDir := flag.String("state-dir", defaultStateDir(),
		"folder for the config file and the pseudonym lookup tables (mounted as /app/db)")
	image := flag.String("image", "", "override the Docker image (default: from config, else "+defaultImage+")")
	printCmd := flag.Bool("print", false, "print the docker command for the saved configuration and exit")
	flag.Parse()

	dir, err := filepath.Abs(*stateDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, "invalid -state-dir:", err)
		os.Exit(2)
	}

	cfg, cfgErr := loadConfig(dir)
	if *image != "" {
		cfg.Image = *image
	}

	// Errors here only concern a malformed DOCKER_HOST etc.; reachability is
	// checked asynchronously by the UI.
	cli, err := client.NewClientWithOpts(client.FromEnv, client.WithAPIVersionNegotiation())
	if err != nil {
		fmt.Fprintln(os.Stderr, "docker client:", err)
		cli = nil
	} else {
		defer cli.Close()
	}

	m := newModel(cfg, cfgErr, dir, cli)
	if *printCmd {
		if cfgErr != nil {
			fmt.Fprintln(os.Stderr, "config:", cfgErr)
		}
		if cli != nil {
			// Same --user decision as the UI makes asynchronously.
			if msg, ok := checkDocker(cli)().(dockerStatusMsg); ok && msg.err == nil {
				m.userTarget = msg.target
				if info, ok := inspectImage(cli, m.val(fImage))().(imageInfoMsg); ok && info.found {
					m.nonRoot[info.image] = info.nonRoot
				}
			}
		}
		fmt.Println(m.params().shellCommand())
		return
	}

	if _, err := tea.NewProgram(m, tea.WithAltScreen()).Run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}
