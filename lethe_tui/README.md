## Lethe Anonymization Pipeline TUI

A terminal UI for running the LETHE DICOM anonymization pipeline with Docker,
the terminal counterpart of the desktop app in [`../lethe_ui`](../lethe_ui).
Built with [Bubble Tea](https://github.com/charmbracelet/bubbletea),
[Bubbles](https://github.com/charmbracelet/bubbles) and
[Lip Gloss](https://github.com/charmbracelet/lipgloss).

```text
   LETHE  Anonymization Pipeline                                         ● docker 28.5.2
  FORTH-ICS · CBML — parameterize and run a new anonymization pipeline

    Site ID                 HOSP01
    Input folder            ~/dicom/study-2026
    Output folder           ~/anonymized/study-2026

  ── Options ───────────────────────────────────────────────────────────────────────
    Run CTP                 [✓] on
    Pseudonymize            [✓] on
    Pseudonym prefix        {site_id}_
    PII text redaction       No OCR   Tesseract OCR   PaddleOCR
    Threads                 10
    Hierarchical output     [✓] on
    Extract tags            [✓] on
    Verbose logging          Off   Basic (-v)   Detailed (-vv)

  ── Docker ────────────────────────────────────────────────────────────────────────
    Image                   ghcr.io/cbml-forth/eucaim_anon_pipeline
    Pull before run         [ ] off

  ▌    ▶ Run pipeline     ctrl+r

  Start the pipeline container
  docker command  ctrl+e show · ctrl+y copy
  state & config: ~/.config/Lethe-UI
  tab/↑↓ move · space/←→ change · enter browse/run · ctrl+r run · ctrl+c quit
```

### Build & run

```sh
cd lethe_tui
go build -o lethe-tui .
./lethe-tui
```

Cross-compile with e.g. `GOOS=linux GOARCH=amd64 go build` or `GOOS=windows go build`
(no cgo or webview needed). Docker must be running, and `DOCKER_HOST` and similar
variables are honoured.

### Features

- A form for all `lethe run` options: Site ID, input/output folders, CTP,
  pseudonymization (and prefix), OCR (Tesseract / PaddleOCR), threads,
  hierarchical output, tag extraction, verbose logging level (Off, `-v`,
  `-vv`), Docker image.
- Path inputs with inline completion (`→` to accept) and a floating folder browser window (`enter` / `ctrl+o`).
- A preview of the equivalent `docker run` command, hidden by default (`ctrl+e` shows or hides it, `ctrl+y` copies it).
- Runs the container through the Docker API: pulls the image if it is missing
  (or always, if "Pull before run" is on) and streams the logs into a scrollable view.
  You can stop the container from there (`s`) and open the output folder when it finishes (`o`).
- Remembers the last used settings.

### State folder

The config (`config.yaml`) and the pseudonym lookup tables (mounted at `/app/db`
in the container) live in the same folder as the desktop app's, so both frontends
produce consistent pseudonyms:

| OS      | Default                                     |
| ------- | ------------------------------------------- |
| macOS   | `~/Library/Application Support/Lethe-UI`    |
| Linux   | `~/.config/Lethe-UI`                        |
| Windows | `%AppData%\Lethe-UI`                        |

### Flags

```
-state-dir DIR   use another state/config folder
-image REF       override the Docker image
-print           print the docker command for the saved settings and exit
```

Containers are named `lethe-YYYYMMDD-HHMMSS` and kept after they exit, so
`docker logs <name>` works afterwards. They are labelled
`org.lethe.launcher=lethe-tui`, so you can clean them up with
`docker container prune --filter label=org.lethe.launcher=lethe-tui`.
