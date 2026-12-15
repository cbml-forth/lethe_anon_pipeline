package main

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textinput"
)

type fieldKind int

const (
	kindText fieldKind = iota
	kindPath
	kindToggle
	kindChoice
	kindButton
	kindSection // non-focusable heading
)

type field struct {
	kind   fieldKind
	label  string
	help   string
	input  textinput.Model
	on     bool
	values []string // choice values
	names  []string // choice display names
	sel    int

	suggestDir string // directory the current path suggestions were built from
}

// Field indices. The order here is the on-screen order.
const (
	fSiteID = iota
	fInput
	fOutput
	fSecOptions
	fCTP
	fPseudo
	fPrefix
	fOCR
	fThreads
	fHier
	fTags
	fVerbose
	fSecDocker
	fImage
	fPull
	fRun
	numFields
)

func newTextInput(value, placeholder string, limit int) textinput.Model {
	ti := textinput.New()
	ti.Prompt = ""
	ti.Placeholder = placeholder
	ti.CharLimit = limit
	ti.Width = 50 // set before the value so the visible window is computed
	ti.SetValue(value)
	ti.PlaceholderStyle = faintStyle
	ti.Cursor.Style = accStyle
	return ti
}

func newPathInput(value, placeholder string) textinput.Model {
	ti := newTextInput(value, placeholder, 4096)
	ti.ShowSuggestions = true
	ti.CompletionStyle = faintStyle
	// Tab moves between fields, so accept the inline completion with → instead.
	ti.KeyMap.AcceptSuggestion = key.NewBinding(key.WithKeys("right", "end"))
	return ti
}

func choiceIndex(values []string, v string) int {
	for i, x := range values {
		if x == v {
			return i
		}
	}
	return 0
}

func buildFields(cfg Config) []*field {
	fs := make([]*field, numFields)
	fs[fSiteID] = &field{kind: kindText, label: "Site ID",
		help:  "The SITE-ID provided by the EUCAIM technical team",
		input: newTextInput(cfg.SiteID, "e.g. MOZ", 64)}
	fs[fInput] = &field{kind: kindPath, label: "Input folder",
		help:  "Folder to read the DICOM files from (mounted read-only) · enter/ctrl+o: browse · →: accept completion",
		input: newPathInput(cfg.InputDir, "folder with the source DICOM files")}
	fs[fOutput] = &field{kind: kindPath, label: "Output folder",
		help:  "Folder to write the anonymized DICOM files to (created if missing) · enter/ctrl+o: browse · →: accept completion",
		input: newPathInput(cfg.OutputDir, "folder for the anonymized output")}

	fs[fSecOptions] = &field{kind: kindSection, label: "Options"}
	fs[fCTP] = &field{kind: kindToggle, label: "Run CTP", on: cfg.CTP,
		help: "De-identify the DICOM metadata using the RSNA CTP anonymizer and the custom script"}
	fs[fPseudo] = &field{kind: kindToggle, label: "Pseudonymize", on: cfg.Pseudonymize,
		help: "Keep a lookup table of patient IDs in the state folder and generate sequential pseudonyms"}
	fs[fPrefix] = &field{kind: kindText, label: "Pseudonym prefix",
		help:  "Prefix of the generated pseudonyms; '{site_id}' is replaced by the Site ID",
		input: newTextInput(cfg.PseudonymPrefix, "{site_id}_", 64)}
	fs[fOCR] = &field{kind: kindChoice, label: "PII text redaction",
		help:   "Detect and redact burned-in text in the pixel data",
		values: []string{"", "tesseract", "paddle"},
		names:  []string{"No OCR", "Tesseract OCR", "PaddleOCR"}}
	fs[fOCR].sel = choiceIndex(fs[fOCR].values, cfg.OCR)
	fs[fThreads] = &field{kind: kindText, label: "Threads",
		help:  "Number of threads used by RSNA CTP and PaddleOCR",
		input: newTextInput(strconv.Itoa(cfg.Threads), "10", 3)}
	fs[fHier] = &field{kind: kindToggle, label: "Hierarchical output", on: cfg.Hierarchical,
		help: "Organize the output into Patient / Study / Series folders named by the anonymized UIDs"}
	fs[fTags] = &field{kind: kindToggle, label: "Extract tags", on: cfg.ExtractTags,
		help: "Save the extracted DICOM tags to dcm_series_metadata.csv"}
	fs[fVerbose] = &field{kind: kindChoice, label: "Verbose logging",
		help:   "Basic (-v): lethe's debug messages · Detailed (-vv): also CTP and OCR engine output, and the secret key",
		values: []string{"0", "1", "2"},
		names:  []string{"Off", "Basic (-v)", "Detailed (-vv)"}}
	fs[fVerbose].sel = int(min(max(cfg.Verbose, 0), maxVerbosity))

	fs[fSecDocker] = &field{kind: kindSection, label: "Docker"}
	fs[fImage] = &field{kind: kindText, label: "Image",
		help:  "Docker image of the LETHE pipeline",
		input: newTextInput(cfg.Image, defaultImage, 256)}
	fs[fPull] = &field{kind: kindToggle, label: "Pull before run", on: cfg.AlwaysPull,
		help: "Pull the latest version of the image before running (otherwise only pulled when missing)"}
	fs[fRun] = &field{kind: kindButton, label: "Run pipeline"}

	for _, f := range fs {
		if f.kind == kindPath {
			updatePathSuggestions(f)
		}
	}
	return fs
}

// focusable reports whether field i can receive focus in the current state.
func (m model) focusable(i int) bool {
	switch m.fields[i].kind {
	case kindSection:
		return false
	}
	if i == fPrefix && !m.fields[fPseudo].on {
		return false
	}
	return true
}

// ---- values → params ----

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

func (m model) val(i int) string { return strings.TrimSpace(m.fields[i].input.Value()) }

func (m model) params() runParams {
	f := m.fields
	args := []string{"run"}
	if f[fCTP].on {
		args = append(args, "--ctp")
	} else {
		args = append(args, "--no-ctp")
	}
	if f[fPseudo].on {
		args = append(args, "--pseudonymize")
		if p := m.val(fPrefix); p != "" {
			args = append(args, "--pseudonym-prefix", p)
		}
	}
	switch f[fOCR].values[f[fOCR].sel] {
	case "tesseract":
		args = append(args, "--ocr")
	case "paddle":
		args = append(args, "--paddle-ocr")
	}
	args = append(args, "--threads", m.val(fThreads))
	if f[fHier].on {
		args = append(args, "--hierarchical")
	} else {
		args = append(args, "--no-hierarchical")
	}
	if f[fTags].on {
		args = append(args, "--tags-extract")
	} else {
		args = append(args, "--no-tags-extract")
	}
	if v := Verbosity(f[fVerbose].sel).flag(); v != "" {
		args = append(args, v)
	}
	args = append(args, m.val(fSiteID))

	return runParams{
		Image:      m.val(fImage),
		InputDir:   absPath(m.val(fInput)),
		OutputDir:  absPath(m.val(fOutput)),
		StateDir:   m.stateDir,
		Args:       args,
		AlwaysPull: f[fPull].on,
		User:       m.runUser(),
	}
}

// runUser is the --user value for the current image, as far as known: images
// not available locally yet are decided when the run pulls them.
func (m model) runUser() string {
	if m.nonRoot[m.val(fImage)] {
		return m.userTarget
	}
	return ""
}

func (m model) toConfig() Config {
	f := m.fields
	threads, _ := strconv.Atoi(m.val(fThreads))
	return Config{
		SiteID:          m.val(fSiteID),
		PseudonymPrefix: m.val(fPrefix),
		Image:           m.val(fImage),
		InputDir:        m.val(fInput),
		OutputDir:       m.val(fOutput),
		CTP:             f[fCTP].on,
		Pseudonymize:    f[fPseudo].on,
		OCR:             f[fOCR].values[f[fOCR].sel],
		Threads:         threads,
		Hierarchical:    f[fHier].on,
		ExtractTags:     f[fTags].on,
		Verbose:         Verbosity(f[fVerbose].sel),
		AlwaysPull:      f[fPull].on,
	}
}

var siteIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// validate returns per-field problems that block running.
func (m model) validate() map[int]string {
	errs := map[int]string{}
	if s := m.val(fSiteID); s == "" {
		errs[fSiteID] = "required"
	} else if !siteIDRe.MatchString(s) {
		errs[fSiteID] = "only letters, digits, '-' and '_'"
	}
	in := absPath(m.val(fInput))
	if in == "" {
		errs[fInput] = "required"
	} else if st, err := os.Stat(in); err != nil {
		errs[fInput] = "does not exist"
	} else if !st.IsDir() {
		errs[fInput] = "not a folder"
	}
	out := absPath(m.val(fOutput))
	if out == "" {
		errs[fOutput] = "required"
	} else if st, err := os.Stat(out); err == nil && !st.IsDir() {
		errs[fOutput] = "not a folder"
	} else if out == in {
		errs[fOutput] = "must differ from the input folder"
	}
	if n, err := strconv.Atoi(m.val(fThreads)); err != nil || n < 1 || n > 512 {
		errs[fThreads] = "a number between 1 and 512"
	}
	if m.val(fImage) == "" {
		errs[fImage] = "required"
	}
	return errs
}

// updatePathSuggestions lists the sub-folders of the directory being typed so
// the text input can offer inline completion.
func updatePathSuggestions(f *field) {
	v := f.input.Value()
	i := strings.LastIndexAny(v, "/"+string(os.PathSeparator))
	if i < 0 {
		f.input.SetSuggestions(nil)
		f.suggestDir = ""
		return
	}
	rawDir := v[:i+1]
	if rawDir == f.suggestDir {
		return
	}
	f.suggestDir = rawDir
	des, err := os.ReadDir(expandPath(rawDir))
	if err != nil {
		f.input.SetSuggestions(nil)
		return
	}
	var sugg []string
	for _, de := range des {
		name := de.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		if de.IsDir() {
			sugg = append(sugg, rawDir+name+string(os.PathSeparator))
		}
	}
	f.input.SetSuggestions(sugg)
}

func itoa(i int) string { return strconv.Itoa(i) }

func plural(n int, s string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, s)
	}
	return fmt.Sprintf("%d %ss", n, s)
}
