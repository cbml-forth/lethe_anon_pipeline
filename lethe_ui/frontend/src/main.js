// Lethe-UI frontend. The Go side (app.go) does the work: it validates the
// form, renders the docker command, runs the container and streams its log
// with the run:log, run:phase and run:done events.

const MAX_LOG_LINES = 20000;
const DOCKER_RETRY_MS = 3000;

document.addEventListener("alpine:init", () => {
  Alpine.data("letheApp", () => ({
    view: "form",
    form: {
      siteId: "",
      inputDir: "",
      outputDir: "",
      ctp: true,
      pseudonymize: false,
      pseudonymPrefix: "{site_id}_",
      ocr: "",
      threads: "10",
      hierarchical: true,
      extractTags: true,
      verbose: 1, // 0 off, 1 -v, 2 -vv
      image: "",
      alwaysPull: false,
    },
    stateDir: "",
    version: "",
    configError: "",
    errors: {},
    attempted: false, // "required" errors show only after trying to run
    command: "",
    docker: { ok: false, checked: false, version: "", error: "" },
    flash: "",
    flashTimer: null,

    run: { phase: "", id: "", done: false, ok: false, exitCode: 0, error: "", stopped: false, started: 0, ended: 0 },
    now: Date.now(),
    follow: true,
    logLines: 0,

    // Alpine calls init() itself: do not also call it with x-init, or every
    // event listener is registered twice (and each log line shows twice).
    async init() {
      // On macOS the title bar is transparent and the page is drawn under it:
      // main.css leaves room for the window buttons.
      const env = await window.runtime.Environment();
      if (env.platform === "darwin") document.documentElement.classList.add("mac");

      const st = await window.go.main.App.Init();
      this.form = { ...this.form, ...st.form };
      this.stateDir = st.stateDir;
      // Not awaited: the version is cosmetic and must not hold up the form.
      window.go.main.App.Version().then((v) => (this.version = v), () => {});
      this.configError = st.error;

      let timer = null;
      this.$watch("form", () => {
        clearTimeout(timer);
        timer = setTimeout(() => this.refreshPreview(), 150);
      });
      this.refreshPreview();
      this.checkDocker();

      setInterval(() => (this.now = Date.now()), 1000);

      window.runtime.EventsOn("run:log", (lines) => this.appendLog(lines));
      window.runtime.EventsOn("run:phase", (ev) => {
        this.run.phase = ev.phase;
        if (ev.id) this.run.id = ev.id;
      });
      window.runtime.EventsOn("run:done", (ev) => {
        Object.assign(this.run, {
          done: true,
          ok: ev.exitCode === 0 && !ev.error,
          exitCode: ev.exitCode,
          error: ev.error,
          stopped: ev.stopped,
          ended: Date.now(),
        });
        if (ev.error) this.appendLog([{ text: "error: " + ev.error, system: true }]);
        this.appendLog([{ text: this.statusText(), system: true }]);
        // The image may have been pulled by the run: refresh --user.
        this.refreshPreview();
      });
    },

    async checkDocker() {
      const st = await window.go.main.App.CheckDocker();
      const wasOK = this.docker.ok;
      this.docker = { ...st, checked: true };
      if (st.ok && !wasOK) this.refreshPreview(); // --user depends on the daemon
      // Keep checking until Docker shows up (e.g. Docker Desktop starting).
      if (!st.ok) setTimeout(() => this.checkDocker(), DOCKER_RETRY_MS);
    },

    async refreshPreview() {
      const p = await window.go.main.App.Preview(this.form);
      this.command = p.command;
      this.errors = p.errors || {};
    },

    invalid(field) {
      const err = this.errors[field];
      return !!err && (this.attempted || err !== "required");
    },

    async browse(field, title) {
      const dir = await window.go.main.App.SelectDirectory(title, this.form[field]);
      if (dir) this.form[field] = dir;
    },

    async startRun() {
      this.attempted = true;
      await this.refreshPreview();
      const first = Object.keys(this.form).find((k) => this.errors[k]);
      if (first) {
        document.getElementById(first)?.focus();
        this.setFlash("Please fix the highlighted fields first");
        return;
      }
      this.resetLog();
      this.run = { phase: "starting", id: "", done: false, ok: false, exitCode: 0, error: "", stopped: false, started: Date.now(), ended: 0 };
      this.follow = true;
      const err = await window.go.main.App.StartRun(this.form);
      if (err) {
        this.setFlash(err);
        return;
      }
      this.flash = "";
      this.view = "run";
    },

    async stopRun() {
      const err = await window.go.main.App.StopRun();
      if (err) this.setFlash(err);
    },

    async openOutput() {
      const err = await window.go.main.App.OpenOutputFolder();
      if (err) this.setFlash("Cannot open the folder: " + err);
    },

    async copy(text, done) {
      const err = await window.go.main.App.CopyText(text);
      this.setFlash(err ? "Copy failed: " + err : done);
    },

    setFlash(msg) {
      this.flash = msg;
      clearTimeout(this.flashTimer);
      this.flashTimer = setTimeout(() => (this.flash = ""), 4000);
    },

    // ---- run status ----

    statusText() {
      const r = this.run;
      if (r.done) {
        if (r.stopped) return "Stopped";
        if (r.ok) return "Finished successfully";
        return r.exitCode >= 0 ? `Failed (exit code ${r.exitCode})` : "Failed";
      }
      return (
        { pulling: "Pulling image…", starting: "Starting container…", running: "Running…", stopping: "Stopping…" }[r.phase] ||
        "Starting…"
      );
    },

    elapsedText() {
      if (!this.run.started) return "";
      const end = this.run.done ? this.run.ended : this.now;
      const s = Math.max(0, Math.floor((end - this.run.started) / 1000));
      const mm = String(Math.floor(s / 60)).padStart(2, "0");
      const ss = String(s % 60).padStart(2, "0");
      return `${Math.floor(s / 3600) > 0 ? Math.floor(s / 3600) + ":" : ""}${mm}:${ss}`;
    },

    // ---- log (plain DOM: far cheaper than reactive lists for long logs) ----

    logEl() {
      return document.getElementById("log");
    },

    resetLog() {
      this.logEl().replaceChildren();
      this.logLines = 0;
    },

    appendLog(lines) {
      const el = this.logEl();
      const frag = document.createDocumentFragment();
      for (const l of lines) {
        const div = document.createElement("div");
        if (l.system) div.className = "sys";
        div.textContent = l.text || "​"; // keep empty lines visible
        frag.appendChild(div);
      }
      el.appendChild(frag);
      this.logLines += lines.length;
      while (this.logLines > MAX_LOG_LINES) {
        el.firstChild.remove();
        this.logLines--;
      }
      if (this.follow) this.scrollLog();
    },

    scrollLog() {
      const el = this.logEl();
      el.scrollTop = el.scrollHeight;
    },

    onLogScroll() {
      // Scrolling up pauses following; scrolling back to the end resumes it.
      const el = this.logEl();
      this.follow = el.scrollHeight - el.scrollTop - el.clientHeight < 8;
    },

    logText() {
      return Array.from(this.logEl().children, (d) => d.textContent.replace("​", "")).join("\n");
    },
  }));
});
