// Command medjed is the kernel's only binary.
//
// Every subcommand is one gated action or one query over the record, JSON in /
// JSON out, so a host session can drive it as a subprocess without an SDK. The
// MCP subcommand serves the same functions over stdio for hosts that prefer
// tools to processes.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"time"

	"medjed.dev/kernel/internal/app"
	"medjed.dev/kernel/internal/buildinfo"
	"medjed.dev/kernel/internal/claim"
	"medjed.dev/kernel/internal/corpus"
	"medjed.dev/kernel/internal/decision"
	"medjed.dev/kernel/internal/instrument"
	"medjed.dev/kernel/internal/ledger"
	"medjed.dev/kernel/internal/mcp"
	"medjed.dev/kernel/internal/tool"
)

// Exit codes. A denial is not an error: it is a decision, and it gets its own
// code so a caller can distinguish "the gate said no" from "the kernel broke".
const (
	exitOK     = 0
	exitError  = 1
	exitUsage  = 2
	exitDenied = 3
)

func main() {
	code, err := dispatch(os.Args[1:])
	if err != nil {
		// -h/--help on a flag-based subcommand is a successful request for
		// usage, not a usage error; the flag package already printed it.
		if errors.Is(err, flag.ErrHelp) {
			os.Exit(exitOK)
		}
		fmt.Fprintf(os.Stderr, "medjed: %v\n", err)
		if code == exitOK {
			code = exitError
		}
	}
	os.Exit(code)
}

func dispatch(args []string) (int, error) {
	if len(args) == 0 {
		usage(os.Stderr)
		return exitUsage, nil
	}
	switch args[0] {
	case "version", "--version", "-v":
		fmt.Println(buildinfo.String())
		return exitOK, nil
	case "help", "--help", "-h":
		usage(os.Stdout)
		return exitOK, nil
	case "instruments":
		return cmdInstruments(args[1:])
	case "check":
		return cmdCheck(args[1:])
	case "exec":
		return cmdExec(args[1:])
	case "ledger":
		return cmdLedger(args[1:])
	case "seal":
		return cmdSeal(args[1:])
	case "mcp":
		return cmdMCP(args[1:])
	case "intel":
		return cmdIntel(args[1:])
	case "claim":
		return cmdClaim(args[1:])
	case "swarm":
		return cmdSwarm(args[1:])
	case "recon":
		return cmdRecon(args[1:])
	case "egress":
		return cmdEgress(args[1:])
	case "proxy":
		return cmdProxy(args[1:])
	case "doctor":
		return cmdDoctor(args[1:])
	default:
		return exitUsage, fmt.Errorf("unknown command %q (see medjed help)", args[0])
	}
}

func usage(w io.Writer) {
	fmt.Fprint(w, `medjed — action kernel

usage:
  medjed check          --action FILE [--ledger DIR]
  medjed exec           --action FILE --ledger DIR --evidence DIR
                        [--unsafe-direct] [--timeout 300] [--env K=V]...
  medjed ledger verify  --ledger FILE [--allow-missing-head]
  medjed seal           --ledger FILE --out FILE [--proxy-index FILE]
  medjed seal verify    --seal FILE --ledger FILE [--proxy-index FILE]
  medjed instruments    [--instruments DIR]
  medjed intel          --corpus DIR (--cve ID | --search TERM | --fingerprint TERM
                        | --technique NAME [--full] | --law TERM | --query TERM) [--limit 20]
  medjed intel live     lookup-product|cve|exploit|prioritize|advisory ...   # Python intel
  medjed intel mcp      [--corpus DIR] [--cache DIR]                        # intel MCP server
  medjed recon          run|report|rules|parsers|doctor ...                 # Python recon
  medjed egress         status|switch|reload|probe|probe-now|events|start|stop ...
  medjed proxy          --listen 127.0.0.1:8080 --evidence DIR --index FILE
                        [--max-body BYTES]
                        # --ledger is accepted for parity and ignored; the proxy
                        # records to --index (default var/proxy/index.jsonl)
                        # --upstream is accepted but unsupported: plain HTTP and
                        # CONNECT are refused while it is set
  medjed doctor         [--warmup] [--json]                                 # toolkit warm-up;
                        # creates var/ledger and var/evidence when absent
  medjed claim add      --claims FILE --evidence DIR --claim FILE|-
  medjed claim report   --claims FILE [--markdown]
  medjed swarm digest   --plan FILE
  medjed swarm preview  --state DIR --plan FILE --authorization FILE
                        [--workers N] [--timeout SECONDS] [--sandbox bwrap|none]
                        [--unsafe-direct] [--ledger DIR] [--evidence DIR]
                        [--instruments DIR]
                        # --workers defaults to available CPUs (bounded by the
                        # plan's task capacity and grant max_concurrent)
  medjed swarm start    --state DIR --preview PREVIEW_ID [--wait]
  medjed swarm status   --state DIR [--run RUN_ID]
  medjed swarm result   --state DIR --run RUN_ID [--task TASK_ID]
  medjed swarm logs     --state DIR --run RUN_ID [--task TASK_ID]
  medjed swarm pause    --state DIR --run RUN_ID
  medjed swarm resume   --state DIR --run RUN_ID
  medjed swarm cancel   --state DIR --run RUN_ID
  medjed swarm verify   --state DIR [--run RUN_ID]
  medjed mcp            [--ledger DIR] [--evidence DIR]
  medjed version

Action documents are JSON. Unknown fields are refused, and there is no field
that carries a free-form command line: the kernel renders argv from typed
parameters declared by the instrument registry.

exit codes: 0 ok, 1 error, 2 usage
`)
}

func bindPaths(fs *flag.FlagSet) *app.Paths {
	p := &app.Paths{}
	fs.StringVar(&p.LedgerDir, "ledger", "var/ledger", "directory holding per-engagement ledgers")
	fs.StringVar(&p.EvidenceDir, "evidence", "var/evidence", "content-addressed evidence directory")
	fs.StringVar(&p.Instruments, "instruments", os.Getenv("MEDJED_INSTRUMENTS"), "directory of JSON tool manifests (empty uses the built-in registry)")
	fs.StringVar(&p.Corpus, "corpus", os.Getenv("MEDJED_CORPUS"), "directory of derived corpus indexes")
	fs.StringVar(&p.Claims, "claims", os.Getenv("MEDJED_CLAIMS"), "path to the append-only claim ledger")
	return p
}

func cmdCheck(args []string) (int, error) {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	p := bindPaths(fs)
	actionPath := fs.String("action", "", "path to the action document, or - for stdin")
	text := fs.Bool("text", false, "print a one-line human verdict instead of JSON")
	if err := fs.Parse(args); err != nil {
		return exitUsage, err
	}
	b, err := readAction(*actionPath)
	if err != nil {
		return exitError, err
	}
	res, err := app.Check(*p, b)
	if err != nil {
		return exitError, err
	}
	if *text {
		fmt.Println(res.Decision.String())
	} else if code, err := printJSON(res); err != nil {
		return code, err
	}
	return codeFor(res.Decision), nil
}

func cmdExec(args []string) (int, error) {
	fs := flag.NewFlagSet("exec", flag.ContinueOnError)
	p := bindPaths(fs)
	actionPath := fs.String("action", "", "path to the action document, or - for stdin")
	unsafe := fs.Bool("unsafe-direct", false, "allow execution when no sandbox is available (recorded as sandbox=none)")
	timeout := fs.Int("timeout", 300, "execution timeout in seconds")
	scratch := fs.String("scratch", "", "writable directory shared across actions and kept after the run")
	var env stringList
	fs.Var(&env, "env", "extra environment entry K=V (repeatable)")
	if err := fs.Parse(args); err != nil {
		return exitUsage, err
	}
	appendExtraEnv(&env)
	b, err := readAction(*actionPath)
	if err != nil {
		return exitError, err
	}
	res, err := app.Exec(*p, b, app.ExecOptions{
		AllowUnsandboxed: *unsafe,
		Timeout:          time.Duration(*timeout) * time.Second,
		ExtraEnv:         env,
		Scratch:          *scratch,
	})
	if err != nil {
		return exitError, err
	}
	if code, err := printJSON(res); err != nil {
		return code, err
	}
	if !res.Decision.Allowed() {
		return codeFor(res.Decision), nil
	}
	if res.ExitCode != 0 {
		return exitError, nil
	}
	return exitOK, nil
}

// cmdIntel queries the derived corpus. It never fetches: a hit names a source
// path, and reading that source is a separate recorded action.
func cmdIntel(args []string) (int, error) {
	if len(args) > 0 && (args[0] == "live" || args[0] == "mcp") {
		runner, err := tool.New()
		if err != nil {
			return exitError, err
		}
		if args[0] == "live" {
			return runner.Run("medjed_intel", args[1:])
		}
		return runner.Run("medjed_intel", args)
	}
	fs := flag.NewFlagSet("intel", flag.ContinueOnError)
	p := bindPaths(fs)
	cve := fs.String("cve", "", "look up one CVE id")
	search := fs.String("search", "", "search reproduction titles, categories and CVE ids")
	fingerprint := fs.String("fingerprint", "", "match a banner against the shipped FOFA fingerprints")
	technique := fs.String("technique", "", "look up a payload-corpus technique")
	law := fs.String("law", "", "search the regulatory citation index")
	query := fs.String("query", "", "unified lookup: CVE id, product, banner or technique")
	limit := fs.Int("limit", 20, "maximum hits")
	full := fs.Bool("full", false, "include the vendored technique page when --technique matches")
	if err := fs.Parse(args); err != nil {
		return exitUsage, err
	}
	if *cve == "" && *search == "" && *fingerprint == "" && *technique == "" && *law == "" && *query == "" {
		return exitUsage, fmt.Errorf("intel needs one of --cve, --search, --fingerprint, --technique, --law, --query")
	}
	idx, err := corpus.Open(p.Corpus)
	if err != nil {
		return exitError, err
	}
	out := map[string]any{"stats": idx.Stats()}
	switch {
	case *cve != "":
		out["kind"] = "cve"
		out["hits"] = idx.CVEs(*cve)
	case *search != "":
		out["kind"] = "poc"
		out["hits"] = idx.POCs(*search, *limit)
	case *fingerprint != "":
		out["kind"] = "fingerprint"
		out["hits"] = idx.Fingerprints(*fingerprint, *limit)
	case *technique != "":
		out["kind"] = "technique"
		hits := idx.TechniquesNamed(*technique, *limit)
		out["hits"] = hits
		if *full && len(hits) > 0 {
			body, err := idx.Body(hits[0].Name)
			if err != nil {
				return exitError, err
			}
			out["body"] = body
		}
	case *law != "":
		out["kind"] = "law"
		out["hits"] = idx.LawsMatching(*law, *limit)
	case *query != "":
		out["kind"] = "lookup"
		out["hits"] = idx.Lookup(*query, *limit)
	default:
		return exitUsage, fmt.Errorf("intel needs one of --cve, --search, --fingerprint, --technique, --law, --query")
	}
	return printJSON(out)
}

func cmdClaim(args []string) (int, error) {
	if len(args) == 0 {
		return exitUsage, fmt.Errorf("usage: medjed claim add|report")
	}
	switch args[0] {
	case "add":
		fs := flag.NewFlagSet("claim add", flag.ContinueOnError)
		p := bindPaths(fs)
		claimPath := fs.String("claim", "", "path to the claim document, or - for stdin")
		if err := fs.Parse(args[1:]); err != nil {
			return exitUsage, err
		}
		b, err := readAction(*claimPath)
		if err != nil {
			return exitError, err
		}
		c, err := app.AddClaim(*p, b)
		if err != nil {
			return exitError, err
		}
		return printJSON(c)
	case "report":
		fs := flag.NewFlagSet("claim report", flag.ContinueOnError)
		p := bindPaths(fs)
		markdown := fs.Bool("markdown", false, "print the report table instead of JSON")
		if err := fs.Parse(args[1:]); err != nil {
			return exitUsage, err
		}
		claims, err := app.ClaimsReport(*p)
		if err != nil {
			return exitError, err
		}
		if *markdown {
			fmt.Print(claim.Markdown(claims))
			return exitOK, nil
		}
		return printJSON(map[string]any{"summary": claim.Summarize(claims), "claims": claims})
	default:
		return exitUsage, fmt.Errorf("usage: medjed claim add|report")
	}
}

func cmdLedger(args []string) (int, error) {
	if len(args) == 0 || args[0] != "verify" {
		return exitUsage, fmt.Errorf("usage: medjed ledger verify --ledger FILE [--allow-missing-head]")
	}
	fs := flag.NewFlagSet("ledger verify", flag.ContinueOnError)
	path := fs.String("ledger", "", "path to the ledger file")
	allowMissingHead := fs.Bool("allow-missing-head", false, "accept a non-empty ledger written before the head anchor existed")
	if err := fs.Parse(args[1:]); err != nil {
		return exitUsage, err
	}
	if *path == "" {
		return exitUsage, fmt.Errorf("ledger verify needs --ledger FILE")
	}
	sum, err := ledger.VerifyFileWithOptions(*path, ledger.Options{AllowMissingHead: *allowMissingHead})
	if err != nil {
		return exitError, err
	}
	return printJSON(sum)
}

func cmdSeal(args []string) (int, error) {
	if len(args) > 0 && args[0] == "verify" {
		fs := flag.NewFlagSet("seal verify", flag.ContinueOnError)
		manifest := fs.String("seal", "", "path to the manifest")
		ledgerPath := fs.String("ledger", "", "path to the ledger file")
		proxyIndex := fs.String("proxy-index", "", "path to the proxy index the seal covers")
		if err := fs.Parse(args[1:]); err != nil {
			return exitUsage, err
		}
		if *manifest == "" || *ledgerPath == "" {
			return exitUsage, fmt.Errorf("seal verify needs --seal and --ledger")
		}
		if err := app.VerifySeal(*manifest, *ledgerPath, *proxyIndex); err != nil {
			return exitError, err
		}
		fmt.Println("seal verified")
		return exitOK, nil
	}
	fs := flag.NewFlagSet("seal", flag.ContinueOnError)
	p := bindPaths(fs)
	out := fs.String("out", "", "path to write the manifest")
	proxyIndex := fs.String("proxy-index", "", "optional proxy index to bind to the seal")
	if err := fs.Parse(args); err != nil {
		return exitUsage, err
	}
	if p.LedgerDir == "" || *out == "" {
		return exitUsage, fmt.Errorf("seal needs --ledger and --out")
	}
	m, err := app.Seal(p.LedgerDir, *out, *proxyIndex)
	if err != nil {
		return exitError, err
	}
	return printJSON(m)
}

func cmdMCP(args []string) (int, error) {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	p := bindPaths(fs)
	unsafe := fs.Bool("unsafe-direct", false, "allow execution when no sandbox is available")
	timeout := fs.Int("timeout", 300, "default execution timeout in seconds")
	if err := fs.Parse(args); err != nil {
		return exitUsage, err
	}
	srv := &mcp.Server{
		In:    os.Stdin,
		Out:   os.Stdout,
		Paths: *p,
		Exec:  app.ExecOptions{AllowUnsandboxed: *unsafe, Timeout: time.Duration(*timeout) * time.Second},
	}
	if err := srv.Serve(); err != nil {
		return exitError, err
	}
	return exitOK, nil
}

func cmdInstruments(args []string) (int, error) {
	fs := flag.NewFlagSet("instruments", flag.ContinueOnError)
	dir := fs.String("instruments", os.Getenv("MEDJED_INSTRUMENTS"), "directory of JSON tool manifests")
	if err := fs.Parse(args); err != nil {
		return exitUsage, err
	}
	reg, err := instrument.LoadDir(*dir)
	if err != nil {
		return exitError, err
	}
	names := make([]string, 0, len(reg))
	for name := range reg {
		names = append(names, name)
	}
	sort.Strings(names)
	out := make([]map[string]any, 0, len(names))
	for _, name := range names {
		e := reg[name]
		kinds := make([]string, 0, len(e.Kinds))
		for _, k := range e.Kinds {
			kinds = append(kinds, string(k))
		}
		params := make([]string, 0, len(e.Params))
		for p := range e.Params {
			params = append(params, p)
		}
		sort.Strings(params)
		out = append(out, map[string]any{
			"name":          e.Name,
			"kinds":         kinds,
			"reversibility": string(e.Reversibility),
			"prefers_lane":  e.PrefersLane,
			"params":        params,
		})
	}
	return printJSON(out)
}

func readAction(path string) ([]byte, error) {
	if path == "" {
		return nil, fmt.Errorf("--action is required")
	}
	if path == "-" {
		return io.ReadAll(os.Stdin)
	}
	return os.ReadFile(path)
}

func printJSON(v any) (int, error) {
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return exitError, err
	}
	return exitOK, nil
}

// codeFor maps a decision to its exit code.
func codeFor(d decision.Decision) int {
	if d.Verdict == decision.Allow {
		return exitOK
	}
	return exitDenied
}

type stringList []string

func (s *stringList) String() string { return fmt.Sprint(*s) }

func (s *stringList) Set(v string) error {
	*s = append(*s, v)
	return nil
}

// extraEnvName lets a caller supply extra environment entries once for a
// session instead of repeating --env on every exec. Entries are newline
// separated K=V pairs; an explicit --env for the same key takes precedence.
const extraEnvName = "MEDJED_EXTRA_ENV"

func appendExtraEnv(env *stringList) {
	raw := os.Getenv(extraEnvName)
	if raw == "" {
		return
	}
	seen := make(map[string]bool, len(*env))
	for _, entry := range *env {
		if key, _, ok := strings.Cut(entry, "="); ok {
			seen[key] = true
		}
	}
	for _, entry := range strings.Split(raw, "\n") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		key, _, ok := strings.Cut(entry, "=")
		if !ok || key == "" || strings.ContainsRune(entry, 0) || seen[key] {
			continue
		}
		*env = append(*env, entry)
		seen[key] = true
	}
}
