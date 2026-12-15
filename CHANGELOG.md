# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Changed

- `-v` and `-vv` now set what gets logged. By default only info messages
  and above are shown; `-v` adds lethe's debug messages (such as one line
  per OCR file); `-vv` also shows the output of CTP and the OCR engine,
  and logs the secret key.
- The OCR progress bar is shown only when `-v` is not given.
- In `lethe-tui` and Lethe-UI, verbose logging is a level: Off, Basic
  (`-v`) or Detailed (`-vv`). Saved settings with verbose on or off load
  as Basic or Off.

## [0.11.7] - 2026-12-15

### Added

- `lethe-tui`, a terminal UI for running the pipeline with Docker (in
  `lethe_tui/`), the terminal counterpart of the Lethe-UI desktop app. It
  shares its settings and pseudonym database with Lethe-UI.
- The UI build workflow also builds `lethe-tui` for Linux, macOS and Windows
  (amd64 and arm64) and attaches the binaries to releases.
- `-v`/`--verbose` can be repeated for more detail: `-v` makes OCR and the
  clinical CSV hashing verbose, `-vv` also makes CTP verbose and logs the
  secret key.
- Lethe-UI has the same options as `lethe-tui` and shares its settings. It
  runs the pipeline through the Docker API, shows the container log live
  and can stop the run, copy the log and open the output folder. It also
  shows the Docker status and its version.

### Changed

- CTP's output is shown live in the terminal, and a non-zero CTP exit code
  is logged as an error.
- Temporary folders (for OCR, and for CTP with hierarchical output) are
  created inside the output folder instead of the system's temp folder.

### Fixed

- `--ctp --pseudonymize` produced no output: CTP quarantined every file
  because PatientName was looked up by the patient's name instead of the
  PatientID. Broken since 0.11.4.
- Temporary folders were never deleted. They are now removed when the run
  ends, also when a step fails or the run is interrupted.

## [0.11.6] - 2026-12-11

### Changed

- The Docker image can run as any non-root user (`docker run --user`), so
  that on Linux the output files belong to the user running it. The image is
  also about 450 MB smaller. Images that support this carry the label
  `org.lethe.supports-non-root=true`.

## [0.11.5] - 2026-05-08

### Fixed

- Tag extraction.

## [0.11.4] - 2026-05-08

### Added

- Tag extraction (`--tags-extract`): series metadata is written to
  `dcm_series_metadata.csv` in the output folder.
- `utils` command to export studies information.

### Changed

- With `--pseudonymize`, PatientName is also replaced with the pseudonym.

## [0.11.3] - 2026-04-14

### Added

- Lethe-UI runs the pipeline using the Docker image.
- The UI build workflow packages the desktop app and uploads it as a build
  artifact.

## [0.11.2] - 2026-04-06

### Added

- Pseudonymization (`--pseudonymize`, `--pseudonym-prefix`): patient IDs are
  replaced with sequential pseudonyms, kept in a lookup table in the state
  folder.
- `utils export-lookup` command to export the pseudonym lookup table.
- Citation information.

## [0.10.1] - 2026-03-15

### Added

- DICOM data dictionary of the 2026a DICOM revision.

### Fixed

- Referenced UIDs in DICOM segmentations (#4).
- Some names in the DICOM data dictionary.

## [0.9.20] - 2026-01-23

### Fixed

- Files are copied to the output folder with `--no-ctp` too.

## [0.9.19] - 2026-01-23

### Changed

- Files are always copied to the output folder, so CTP can be used on its
  own.

## [0.9.18] - 2026-01-20

### Changed

- StudyDescription is set to the StudyInstanceUID.
- More labels in the Docker image.

## [0.9.17] - 2026-01-20

### Added

- Lethe-UI, a desktop app for the pipeline (#2).
- Multi-platform (amd64 and arm64) Docker images.

### Changed

- Diffusion private tags are kept (`@keep()`).

## [0.9.16] - 2025-11-18

### Changed

- `utils series-info` supports an ungrouped display, sorted by PatientID,
  StudyInstanceUID and SeriesInstanceUID.
- AdmittingDiagnosisCodeSeq and PatientSizeCodeSeq are removed.

### Fixed

- DICOM files are counted correctly in `series-info`.
- `series-info` works when the series and study descriptions are missing.
- Running the pipeline.

## [0.9.14] - 2025-11-04

No user-facing changes (version bump).

## [0.9.13] - 2025-11-04

### Fixed

- Running the pipeline.

## [0.9.12] - 2025-10-31

### Added

- `utils` command, with `series-info` showing the total studies and patients,
  also in CSV format.

## [0.9.10] - 2025-10-29

### Changed

- Secret keys use a Luhn check digit.
- OCR modules are loaded only when needed.

## [0.9.8] - 2025-10-25

### Added

- `--secret` to pass the secret key on the command line, and `--no-ctp`.
- The DICOM studies metadata CSV file is hashed too.

### Changed

- New UID root.

## [0.9.6] - 2025-10-20

### Changed

- The package is renamed to `lethe`.

## [0.9.5] - 2025-10-17

### Added

- Version information.

## [0.9.4] - 2025-10-17

### Changed

- StudyDescription is removed.

## [0.9.3] - 2025-10-17

### Changed

- Multiple clinical CSV files are processed, ignoring those whose names start
  with `_`.

## [0.9.2] - 2025-10-16

### Added

- Output files in a patient / study / series folder hierarchy
  (`--hierarchical`).

### Changed

- The project uses a `src` package layout.

## [0.8.3] - 2025-10-08

### Added

- Example clinical CSV file.

### Changed

- Shell completion of CLI options is disabled.

## [0.8.2] - 2025-10-08

### Changed

- PaddleOCR uses the default number of CPU threads.

## [0.8.1] - 2025-10-08

### Changed

- OCR reads all DICOM files, whatever their file names.
- Improved Dockerfile.

## [0.7.1] - 2025-10-06

### Added

- PaddleOCR as an alternative OCR engine for Presidio (`--paddle-ocr`).

## [0.6.1] - 2025-10-03

### Fixed

- Hashed patient IDs in clinical CSV files include the prefix.

## [0.6.0] - 2025-10-03

### Added

- First release: DICOM anonymization with Presidio and RSNA CTP, and hashing
  of patient IDs in clinical CSV files.
- Docker image built on tags.
- EUPL v1.2 license.

[Unreleased]: https://github.com/cbml-forth/lethe_anon_pipeline/compare/v0.11.7...HEAD
[0.11.7]: https://github.com/cbml-forth/lethe_anon_pipeline/compare/v0.11.6...v0.11.7
[0.11.6]: https://github.com/cbml-forth/lethe_anon_pipeline/compare/v0.11.5...v0.11.6
[0.11.5]: https://github.com/cbml-forth/lethe_anon_pipeline/compare/v0.11.4...v0.11.5
[0.11.4]: https://github.com/cbml-forth/lethe_anon_pipeline/compare/v0.11.3...v0.11.4
[0.11.3]: https://github.com/cbml-forth/lethe_anon_pipeline/compare/v0.11.2...v0.11.3
[0.11.2]: https://github.com/cbml-forth/lethe_anon_pipeline/compare/v0.10.1...v0.11.2
[0.10.1]: https://github.com/cbml-forth/lethe_anon_pipeline/compare/v0.9.20...v0.10.1
[0.9.20]: https://github.com/cbml-forth/lethe_anon_pipeline/compare/v0.9.19...v0.9.20
[0.9.19]: https://github.com/cbml-forth/lethe_anon_pipeline/compare/v0.9.18...v0.9.19
[0.9.18]: https://github.com/cbml-forth/lethe_anon_pipeline/compare/v0.9.17...v0.9.18
[0.9.17]: https://github.com/cbml-forth/lethe_anon_pipeline/compare/v0.9.16...v0.9.17
[0.9.16]: https://github.com/cbml-forth/lethe_anon_pipeline/compare/v0.9.14...v0.9.16
[0.9.14]: https://github.com/cbml-forth/lethe_anon_pipeline/compare/v0.9.13...v0.9.14
[0.9.13]: https://github.com/cbml-forth/lethe_anon_pipeline/compare/v0.9.12...v0.9.13
[0.9.12]: https://github.com/cbml-forth/lethe_anon_pipeline/compare/v0.9.10...v0.9.12
[0.9.10]: https://github.com/cbml-forth/lethe_anon_pipeline/compare/v0.9.8...v0.9.10
[0.9.8]: https://github.com/cbml-forth/lethe_anon_pipeline/compare/v0.9.6...v0.9.8
[0.9.6]: https://github.com/cbml-forth/lethe_anon_pipeline/compare/v0.9.5...v0.9.6
[0.9.5]: https://github.com/cbml-forth/lethe_anon_pipeline/compare/v0.9.4...v0.9.5
[0.9.4]: https://github.com/cbml-forth/lethe_anon_pipeline/compare/v0.9.3...v0.9.4
[0.9.3]: https://github.com/cbml-forth/lethe_anon_pipeline/compare/v0.9.2...v0.9.3
[0.9.2]: https://github.com/cbml-forth/lethe_anon_pipeline/compare/v0.8.3...v0.9.2
[0.8.3]: https://github.com/cbml-forth/lethe_anon_pipeline/compare/v0.8.2...v0.8.3
[0.8.2]: https://github.com/cbml-forth/lethe_anon_pipeline/compare/v0.8.1...v0.8.2
[0.8.1]: https://github.com/cbml-forth/lethe_anon_pipeline/compare/v0.7.1...v0.8.1
[0.7.1]: https://github.com/cbml-forth/lethe_anon_pipeline/compare/v0.6.1...v0.7.1
[0.6.1]: https://github.com/cbml-forth/lethe_anon_pipeline/compare/v0.6.0...v0.6.1
[0.6.0]: https://github.com/cbml-forth/lethe_anon_pipeline/releases/tag/v0.6.0
