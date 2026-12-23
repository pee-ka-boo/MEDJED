// Package doctor is the toolkit's warm-up: it checks that every part a host
// session is about to use is present and that the runner, evidence store and
// ledger can complete one real loopback action.
//
// The checks are deliberately split into failures and warnings. A missing
// scanner is a capability warning: the toolkit still gates what it has. A
// missing Python package, rule corpus, instrument directory or corpus index is
// a failure, because the corresponding command cannot be functional.
package doctor

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"medjed.dev/kernel/internal/app"
	"medjed.dev/kernel/internal/buildinfo"
	"medjed.dev/kernel/internal/corpus"
	"medjed.dev/kernel/internal/egress"
	"medjed.dev/kernel/internal/instrument"
	"medjed.dev/kernel/internal/ledger"
	"medjed.dev/kernel/internal/tool"
)

// Check is one readiness line.
type Check struct {
	Name   string `json:"name"`
	Status string `json:"status"` // ok | warn | fail
	Detail string `json:"detail,omitempty"`
}

// ToolCheck is one external tool in the capability matrix.
type ToolCheck struct {
	Name   string `json:"name"`
	Status string `json:"status"` // ok | missing
	Path   string `json:"path,omitempty"`
}

// Report is the doctor's answer.
type Report struct {
	Version  string      `json:"version"`
	Home     string      `json:"home,omitempty"`
	Checks   []Check     `json:"checks"`
	Tools    []ToolCheck `json:"tools"`
	Ready    bool        `json:"ready"`
	Warnings int         `json:"warnings"`
	Failures int         `json:"failures"`
}

// Options selects what to check.
type Options struct {
	Home         string
	Instruments  string
	Corpus       string
	EgressSocket string
	Warmup       bool
}

// Run performs the checks. It never returns an error: a broken environment is
// a report, not a crash.
func Run(opt Options) Report {
	rep := Report{Version: buildinfo.String(), Checks: make([]Check, 0, 16)}
	add := func(name, status, detail string) {
		rep.Checks = append(rep.Checks, Check{Name: name, Status: status, Detail: detail})
		switch status {
		case "warn":
			rep.Warnings++
		case "fail":
			rep.Failures++
		}
	}

	home := strings.TrimSpace(opt.Home)
	if home == "" {
		found, err := tool.FindHome()
		if err != nil {
			add("home", "fail", err.Error())
		} else {
			home = found
			add("home", "ok", home)
		}
	} else {
		if _, err := os.Stat(home); err != nil {
			add("home", "fail", fmt.Sprintf("%s: %v", home, err))
		} else {
			add("home", "ok", home)
		}
	}
	rep.Home = home

	python := strings.TrimSpace(os.Getenv("MEDJED_PYTHON"))
	if python == "" {
		python = "python3"
	}
	if path, err := exec.LookPath(python); err != nil {
		add("python", "fail", fmt.Sprintf("%s not found", python))
	} else {
		out, err := exec.Command(path, "--version").CombinedOutput()
		if err != nil {
			add("python", "fail", strings.TrimSpace(string(out)))
		} else {
			add("python", "ok", strings.TrimSpace(string(out)))
		}
	}

	if home != "" {
		runner := tool.Runner{Home: home, Python: python}
		if exe, err := os.Executable(); err == nil {
			runner.Medjed = exe
		}
		for _, module := range []string{"medjed_recon", "medjed_intel"} {
			if err := runner.ImportCheck(module); err != nil {
				add("package."+module, "fail", err.Error())
			} else {
				add("package."+module, "ok", "importable")
			}
		}
	}

	sandboxStatus, sandboxDetail := sandboxCheck()
	add("sandbox", sandboxStatus, sandboxDetail)

	if home != "" {
		checkRuleDir := func(name, dir string) {
			n, err := countJSON(dir)
			if err != nil {
				add(name, "fail", err.Error())
				return
			}
			if n == 0 {
				add(name, "fail", fmt.Sprintf("%s has no rules", dir))
				return
			}
			add(name, "ok", fmt.Sprintf("%d rules", n))
		}
		checkRuleDir("rules.recon", filepath.Join(home, "recon", "rules"))
	}

	instruments := opt.Instruments
	if instruments == "" && home != "" {
		instruments = filepath.Join(home, "instruments")
	}
	if instruments == "" {
		add("instruments", "warn", "no instruments directory; only the built-in three are available")
	} else if reg, err := instrument.LoadDir(instruments); err != nil {
		add("instruments", "fail", err.Error())
	} else {
		add("instruments", "ok", fmt.Sprintf("%d instruments", len(reg)))
	}

	corpusDir := opt.Corpus
	if corpusDir == "" && home != "" {
		corpusDir = filepath.Join(home, "corpus")
	}
	if corpusDir == "" {
		add("corpus", "fail", "no corpus directory")
	} else if idx, err := corpus.Open(corpusDir); err != nil {
		add("corpus", "fail", err.Error())
	} else {
		stats := idx.Stats()
		if stats["cve"]+stats["poc"]+stats["techniques"]+stats["laws"] == 0 {
			add("corpus", "fail", fmt.Sprintf("%s holds no records; run the corpus builder", corpusDir))
		} else {
			add("corpus", "ok", fmt.Sprintf("%d CVE, %d PoC, %d techniques, %d laws",
				stats["cve"], stats["poc"], stats["techniques"], stats["laws"]))
		}
	}

	if home != "" {
		for _, dir := range []string{filepath.Join(home, "var", "ledger"), filepath.Join(home, "var", "evidence")} {
			if err := writableDir(dir); err != nil {
				add("state."+filepath.Base(dir), "fail", err.Error())
			} else {
				add("state."+filepath.Base(dir), "ok", dir)
			}
		}
	}

	causeway := ""
	for _, candidate := range causewayCandidates(home) {
		if _, err := os.Stat(candidate); err == nil {
			causeway = candidate
			break
		}
	}
	if causeway == "" {
		add("egress.binary", "warn", "causeway not found (build egress/ or install causeway)")
	} else {
		out, err := exec.Command(causeway, "--build-info").CombinedOutput()
		if err != nil {
			add("egress.binary", "warn", fmt.Sprintf("%s: %v", causeway, err))
		} else {
			add("egress.binary", "ok", fmt.Sprintf("%s: %s", causeway, causewayVersion(out)))
		}
	}
	if opt.EgressSocket == "" {
		add("egress.socket", "ok", "not configured")
	} else if err := egress.Ping(opt.EgressSocket, 5*time.Second); err != nil {
		add("egress.socket", "fail", err.Error())
	} else {
		add("egress.socket", "ok", opt.EgressSocket)
	}

	add("proxy", "ok", "built in; start with medjed proxy")

	rep.Tools = toolMatrix()
	for _, t := range rep.Tools {
		if t.Status == "missing" {
			rep.Warnings++
		}
	}

	if opt.Warmup {
		status, detail := warmup(home, instruments)
		add("warmup", status, detail)
	}

	rep.Ready = rep.Failures == 0
	return rep
}

func countJSON(dir string) (int, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", dir, err)
	}
	n := 0
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		b, err := os.ReadFile(path)
		if err != nil {
			return 0, fmt.Errorf("%s: %w", path, err)
		}
		var doc any
		if err := json.Unmarshal(b, &doc); err != nil {
			return 0, fmt.Errorf("%s is not valid JSON: %w", path, err)
		}
		n++
	}
	return n, nil
}

// discoverEgressSocket looks where CAUSEWAY puts its control socket.
func discoverEgressSocket(home string) string {
	candidates := []string{}
	if data := os.Getenv("XDG_DATA_HOME"); data != "" {
		candidates = append(candidates, filepath.Join(data, "causeway", "run", "control.sock"))
	}
	if userHome, err := os.UserHomeDir(); err == nil {
		candidates = append(candidates, filepath.Join(userHome, ".local", "share", "causeway", "run", "control.sock"))
	}
	if home != "" {
		candidates = append(candidates, filepath.Join(home, "var", "causeway.sock"))
	}
	for _, candidate := range candidates {
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	return ""
}

// sandboxCheck reports the isolation the runner will actually use: bwrap is
// the sandbox, and the detail is its version.
func sandboxCheck() (string, string) {
	if path, err := exec.LookPath("bwrap"); err == nil {
		out, _ := exec.Command(path, "--version").CombinedOutput()
		return "ok", strings.TrimSpace(string(out))
	}
	return "warn", "bwrap not found; exec fails closed unless --unsafe-direct is recorded"
}

func writableDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("%s: %w", dir, err)
	}
	f, err := os.CreateTemp(dir, ".doctor-*")
	if err != nil {
		return fmt.Errorf("%s: %w", dir, err)
	}
	name := f.Name()
	if err := f.Close(); err != nil {
		return err
	}
	return os.Remove(name)
}

func causewayCandidates(home string) []string {
	out := []string{}
	if home != "" {
		out = append(out,
			filepath.Join(home, "bin", "causeway"),
			// An installed seat keeps the binary in <prefix>/bin while the
			// toolkit root is <prefix>/share/medjed.
			filepath.Join(home, "..", "..", "bin", "causeway"),
			filepath.Join(home, "egress", "target", "release", "causeway"),
		)
	}
	if path, err := exec.LookPath("causeway"); err == nil {
		out = append(out, path)
	}
	return out
}

func oneLine(b []byte) string {
	s := strings.TrimSpace(string(b))
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 120 {
		s = s[:117] + "..."
	}
	return s
}

// causewayVersion turns `--build-info` JSON into one line. A build without
// parseable identity is reported verbatim rather than hidden.
func causewayVersion(b []byte) string {
	var info struct {
		Version   string `json:"version"`
		GitCommit string `json:"gitCommit"`
		GitDirty  bool   `json:"gitDirty"`
	}
	if err := json.Unmarshal(b, &info); err != nil || info.Version == "" {
		return oneLine(b)
	}
	commit := info.GitCommit
	if len(commit) > 12 {
		commit = commit[:12]
	}
	suffix := ""
	if info.GitDirty {
		suffix = " dirty"
	}
	return fmt.Sprintf("causeway %s (%s%s)", info.Version, commit, suffix)
}

var matrix = []string{
	"curl", "nmap", "httpx", "nuclei", "ffuf", "wpscan", "sqlmap",
	"dalfox", "katana", "subfinder", "amass", "arjun", "kr", "graphw00f",
	"jsluice", "trufflehog", "git-dumper", "h2csmuggler", "jwt_tool",
	"dnsx", "dnsrecon", "gau", "uncover", "whois", "enum4linux-ng",
}

func toolMatrix() []ToolCheck {
	out := make([]ToolCheck, 0, len(matrix))
	for _, name := range matrix {
		path, err := exec.LookPath(name)
		if err != nil {
			out = append(out, ToolCheck{Name: name, Status: "missing"})
			continue
		}
		out = append(out, ToolCheck{Name: name, Status: "ok", Path: path})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// warmup runs one real loopback action through the instrument renderer, the
// sandboxed runner, the evidence store and the ledger. A toolkit that cannot
// complete this loop is not ready, even if every file exists.
func warmup(home, instruments string) (string, string) {
	if home == "" {
		return "fail", "no toolkit root"
	}
	if _, err := exec.LookPath("curl"); err != nil {
		return "fail", "curl not found"
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, "medjed-doctor-ok")
	}))
	defer srv.Close()
	addr, ok := srv.Listener.Addr().(*net.TCPAddr)
	if !ok {
		return "fail", "test listener is not TCP"
	}

	tmp, err := os.MkdirTemp("", "medjed-doctor-")
	if err != nil {
		return "fail", err.Error()
	}
	defer os.RemoveAll(tmp)

	action, err := json.Marshal(map[string]any{
		"id":           "doctor-warmup-001",
		"engagement":   "doctor-warmup",
		"instrument":   "curl",
		"kind":         "probe",
		"target":       map[string]any{"host": "127.0.0.1", "port": addr.Port, "scheme": "http", "path": "/"},
		"params":       map[string]any{"timeout": 10},
		"requested_by": "medjed-doctor",
	})
	if err != nil {
		return "fail", err.Error()
	}
	ledgerDir := filepath.Join(tmp, "ledger")
	evidenceDir := filepath.Join(tmp, "evidence")
	res, err := app.Exec(app.Paths{
		LedgerDir:   ledgerDir,
		EvidenceDir: evidenceDir,
		Instruments: instruments,
	}, action, app.ExecOptions{Timeout: 15 * time.Second})
	if err != nil {
		return "fail", err.Error()
	}
	if !res.Decision.Allowed() {
		return "fail", fmt.Sprintf("kernel refused: %s", res.Decision.String())
	}
	if res.ExitCode != 0 {
		return "fail", fmt.Sprintf("curl exit %d: %s", res.ExitCode, strings.TrimSpace(res.Stderr))
	}
	if !bytes.Contains([]byte(res.Stdout), []byte("medjed-doctor-ok")) {
		return "fail", "response marker missing"
	}
	sum, err := ledger.VerifyFile(filepath.Join(ledgerDir, "doctor-warmup.jsonl"))
	if err != nil {
		return "fail", err.Error()
	}
	if sum.Records != 2 {
		return "fail", fmt.Sprintf("ledger has %d records, want 2", sum.Records)
	}
	return "ok", fmt.Sprintf("allow, curl exit 0, marker present, %d ledger records", sum.Records)
}
