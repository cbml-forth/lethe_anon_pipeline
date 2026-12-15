## Lethe Anonymization Pipeline UI

A desktop app for running the Lethe anonymization pipeline with Docker, built
with [Wails](https://wails.io). Its terminal counterpart is
[`../lethe_tui`](../lethe_tui): both have the same options and share their
settings and pseudonym database.

<img src="lethe_ui.png">

### Features

- A form with all the pipeline options: site ID, input and output folders
  (native folder pickers), CTP, pseudonymization and prefix, OCR (none,
  Tesseract or PaddleOCR), threads, hierarchical output, tag extraction,
  verbose logging level (Off, Basic `-v`, Detailed `-vv`), image and "pull
  before run". Invalid fields are flagged as
  you type.
- The equivalent `docker run` command is hidden by default: open "Docker
  command" to see or copy it.
- Runs the pipeline through the Docker API, pulling the image if needed, and
  shows the container's log live, with the elapsed time. You can stop the run,
  copy the log, and open the output folder when it finishes.
- Shows whether Docker is available, and keeps checking until it is (e.g.
  while Docker Desktop starts).
- On Linux, images labelled `org.lethe.supports-non-root=true` run as you
  (`--user <uid>:<gid>`), so the output files are yours; older images run as
  root. Not needed (and not done) on macOS and Windows, Docker Desktop,
  rootless Docker or Podman.
- Remembers the last used settings.

### State folder

Settings (`config.yaml`) and the pseudonym database (`<site>/cache.db`) live
in `<user config dir>/Lethe-UI`, mounted in the container at `/app/db`:

| OS      | Folder                                  |
| ------- | --------------------------------------- |
| Linux   | `~/.config/Lethe-UI`                    |
| macOS   | `~/Library/Application Support/Lethe-UI` |
| Windows | `%AppData%\Lethe-UI`                    |

Containers are named `lethe-YYYYMMDD-HHMMSS`, labelled
`org.lethe.launcher=lethe-ui`, and kept after they exit so that their logs
stay available. Remove them with
`docker container prune --filter label=org.lethe.launcher=lethe-ui`.

### Build

```sh
wails build        # or `wails dev` for live development
go test ./...
```

The version shown in the About box and at the bottom of the window comes from
`version.txt`, which the CI build fills with `git describe --tags --always
--dirty` (it is committed empty). To get it in a local build too:

```sh
git describe --tags --always --dirty > version.txt && wails build; : > version.txt
```

Otherwise local builds show "development build".
