package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"medjed.dev/kernel/internal/grant"
	"medjed.dev/kernel/internal/swarm"
)

func cmdSwarm(args []string) (int, error) {
	if len(args) == 0 {
		return exitUsage, fmt.Errorf("usage: medjed swarm digest|preview|start|status|result|logs|pause|resume|cancel|prune|verify|inventory|keygen|sign|checkpoint")
	}
	switch args[0] {
	case "digest":
		fs := flag.NewFlagSet("swarm digest", flag.ContinueOnError)
		planPath := fs.String("plan", "", "path to the plan document")
		if err := fs.Parse(args[1:]); err != nil {
			return exitUsage, err
		}
		if *planPath == "" {
			return exitUsage, fmt.Errorf("swarm digest needs --plan FILE")
		}
		b, err := os.ReadFile(*planPath)
		if err != nil {
			return exitError, fmt.Errorf("swarm digest: %w", err)
		}
		if _, err := swarm.DecodePlan(b); err != nil {
			return exitError, err
		}
		return printJSON(map[string]string{"plan_digest": swarm.PlanDigest(b)})
	case "preview":
		return cmdSwarmPreview(args[1:])
	case "start":
		return cmdSwarmStart(args[1:])
	case "supervise":
		return cmdSwarmSupervise(args[1:])
	case "status", "result":
		return cmdSwarmStatus(args[0], args[1:])
	case "logs":
		return cmdSwarmLogs(args[1:])
	case "pause", "resume", "cancel":
		return cmdSwarmControl(args[0], args[1:])
	case "prune":
		return cmdSwarmPrune(args[1:])
	case "verify":
		return cmdSwarmVerify(args[1:])
	case "inventory":
		return cmdSwarmInventory(args[1:])
	case "keygen":
		return cmdSwarmKeygen(args[1:])
	case "sign":
		return cmdSwarmSign(args[1:])
	case "checkpoint":
		return cmdSwarmCheckpoint(args[1:])
	default:
		return exitUsage, fmt.Errorf("unknown swarm command %q", args[0])
	}
}

func swarmStateDefault() string {
	if v := os.Getenv("MEDJED_SWARM_STATE"); strings.TrimSpace(v) != "" {
		return v
	}
	return "var/swarm"
}

func cmdSwarmPreview(args []string) (int, error) {
	fs := flag.NewFlagSet("swarm preview", flag.ContinueOnError)
	state := fs.String("state", swarmStateDefault(), "swarm state directory")
	session := fs.String("session", os.Getenv("MEDJED_SWARM_SESSION"), "session id binding")
	planPath := fs.String("plan", "", "path to the plan document")
	authPath := fs.String("authorization", "", "path to the authorization grant")
	workers := fs.Int("workers", 0, "number of local workers (0/omitted: available CPUs, capped by grant max_concurrent)")
	timeout := fs.Int("timeout", swarm.DefaultTimeout, "default task timeout in seconds")
	unsafe := fs.Bool("unsafe-direct", false, "allow sandbox=none for this preview")
	sandbox := fs.String("sandbox", "", "sandbox mode: empty (auto), bwrap, or none")
	ledgerDir := fs.String("ledger", "var/ledger", "ledger directory")
	evidenceDir := fs.String("evidence", "var/evidence", "evidence directory")
	instruments := fs.String("instruments", os.Getenv("MEDJED_INSTRUMENTS"), "instrument manifest directory")
	inventory := fs.String("inventory", "", "shared inventory directory (default state/inventory/<engagement>)")
	trustedKey := fs.String("trusted-key", os.Getenv("MEDJED_SWARM_TRUSTED_KEY"), "Ed25519 public key file for signed grants")
	readOnly := fs.Bool("read-only", false, "align with a read-only main-loop permission mode (rejects write tasks)")
	if err := fs.Parse(args); err != nil {
		return exitUsage, err
	}
	if *planPath == "" {
		return exitUsage, fmt.Errorf("swarm preview needs --plan FILE")
	}
	planBytes, err := os.ReadFile(*planPath)
	if err != nil {
		return exitError, fmt.Errorf("swarm preview: %w", err)
	}
	var authBytes []byte
	if *authPath != "" {
		authBytes, err = os.ReadFile(*authPath)
		if err != nil {
			return exitError, fmt.Errorf("swarm preview: %w", err)
		}
	}
	var pub []byte
	if *trustedKey != "" {
		keyBytes, err := os.ReadFile(*trustedKey)
		if err != nil {
			return exitError, fmt.Errorf("swarm preview: trusted key: %w", err)
		}
		parsed, err := grant.ParsePublicKey(keyBytes)
		if err != nil {
			return exitError, err
		}
		pub = []byte(parsed)
	}
	res, err := swarm.CreatePreview(planBytes, authBytes, swarm.PreviewOptions{
		StateDir:         *state,
		SessionID:        *session,
		LedgerDir:        *ledgerDir,
		EvidenceDir:      *evidenceDir,
		InstrumentsDir:   *instruments,
		InventoryDir:     *inventory,
		TrustedKey:       pub,
		AutoGrant:        *authPath == "",
		ReadOnly:         *readOnly,
		Workers:          *workers,
		TimeoutSeconds:   *timeout,
		AllowUnsandboxed: *unsafe,
		Sandbox:          *sandbox,
	}, time.Now().UTC())
	if err != nil {
		return exitError, err
	}
	return printJSON(res)
}

func cmdSwarmStart(args []string) (int, error) {
	fs := flag.NewFlagSet("swarm start", flag.ContinueOnError)
	state := fs.String("state", swarmStateDefault(), "swarm state directory")
	previewID := fs.String("preview", "", "preview id from swarm preview")
	session := fs.String("session", os.Getenv("MEDJED_SWARM_SESSION"), "session id binding")
	wait := fs.Bool("wait", false, "run the local worker pool synchronously")
	readOnly := fs.Bool("read-only", false, "reject write previews when aligned with a read-only main loop")
	if err := fs.Parse(args); err != nil {
		return exitUsage, err
	}
	if *previewID == "" {
		return exitUsage, fmt.Errorf("swarm start needs --preview PREVIEW_ID")
	}
	stateAbs, err := filepath.Abs(*state)
	if err != nil {
		return exitError, fmt.Errorf("swarm start: %w", err)
	}
	pv, err := swarm.LoadPreview(stateAbs, *previewID)
	if err != nil {
		return exitError, err
	}
	if *session != "" && pv.SessionID != *session {
		return exitError, fmt.Errorf("swarm start: session %q does not match preview session %q", *session, pv.SessionID)
	}
	if *session != "" {
		_ = os.Setenv("MEDJED_SWARM_SESSION", *session)
	}
	run, err := swarm.StartPreviewReadOnly(stateAbs, *previewID, time.Now().UTC(), *readOnly)
	if err != nil {
		return exitError, err
	}
	if *wait {
		summary, err := swarm.RunLocal(context.Background(), swarm.RunOptions{StateDir: stateAbs, RunID: run.RunID})
		if err != nil {
			return exitError, err
		}
		return printJSON(summary)
	}
	if err := spawnSupervisor(stateAbs, run.RunID, run.SessionID); err != nil {
		return exitError, err
	}
	return printJSON(map[string]any{
		"run":          run,
		"continuation": "none",
		"message":      "local supervisor started; inspect with medjed swarm status --run " + run.RunID,
	})
}

func cmdSwarmSupervise(args []string) (int, error) {
	fs := flag.NewFlagSet("swarm supervise", flag.ContinueOnError)
	state := fs.String("state", "", "swarm state directory")
	runID := fs.String("run", "", "run id")
	if err := fs.Parse(args); err != nil {
		return exitUsage, err
	}
	if *state == "" || *runID == "" {
		return exitUsage, fmt.Errorf("swarm supervise needs --state DIR --run RUN_ID")
	}
	summary, err := swarm.RunLocal(context.Background(), swarm.RunOptions{StateDir: *state, RunID: *runID})
	if err != nil {
		return exitError, err
	}
	return printJSON(summary)
}

func cmdSwarmStatus(mode string, args []string) (int, error) {
	fs := flag.NewFlagSet("swarm "+mode, flag.ContinueOnError)
	state := fs.String("state", swarmStateDefault(), "swarm state directory")
	runID := fs.String("run", "", "run id (default: latest)")
	taskID := fs.String("task", "", "filter to one task id")
	if err := fs.Parse(args); err != nil {
		return exitUsage, err
	}
	stateAbs, err := filepath.Abs(*state)
	if err != nil {
		return exitError, err
	}
	if *runID == "" {
		run, err := swarm.LatestRun(stateAbs)
		if err != nil {
			return exitError, err
		}
		*runID = run.RunID
	}
	summary, err := swarm.BuildSummary(stateAbs, *runID)
	if err != nil {
		return exitError, err
	}
	if *taskID != "" {
		var filtered []swarm.TaskView
		for _, t := range summary.Tasks {
			if t.TaskID == *taskID {
				filtered = append(filtered, t)
			}
		}
		if len(filtered) == 0 {
			return exitError, fmt.Errorf("swarm %s: task %q not found", mode, *taskID)
		}
		summary.Tasks = filtered
		summary.Counts = swarm.TaskCounts{Total: len(filtered)}
		for _, t := range filtered {
			switch t.State {
			case "ok":
				summary.Counts.Ok++
			case "expanded":
				summary.Counts.Expanded++
			case "failed":
				summary.Counts.Failed++
			case "denied":
				summary.Counts.Denied++
			case "blocked":
				summary.Counts.Blocked++
			case "error":
				summary.Counts.Error++
			case "cancelled":
				summary.Counts.Cancelled++
			case "running":
				summary.Counts.Running++
			case "pending":
				summary.Counts.Pending++
			case "indeterminate":
				summary.Counts.Indeterminate++
			}
		}
	}
	return printJSON(summary)
}

func cmdSwarmInventory(args []string) (int, error) {
	if len(args) == 0 {
		return exitUsage, fmt.Errorf("usage: medjed swarm inventory show|verify|import ...")
	}
	switch args[0] {
	case "show", "verify":
		fs := flag.NewFlagSet("swarm inventory "+args[0], flag.ContinueOnError)
		invDir := fs.String("inventory", "", "shared inventory directory")
		engagement := fs.String("engagement", "", "engagement id (optional for show)")
		if err := fs.Parse(args[1:]); err != nil {
			return exitUsage, err
		}
		if *invDir == "" {
			return exitUsage, fmt.Errorf("swarm inventory %s needs --inventory DIR", args[0])
		}
		summary, issues, err := swarm.VerifyInventory(*invDir, *engagement)
		if err != nil {
			return exitError, err
		}
		if issues == nil {
			issues = []string{}
		}
		return printJSON(map[string]any{"inventory": summary, "issues": issues})
	case "import":
		fs := flag.NewFlagSet("swarm inventory import", flag.ContinueOnError)
		invDir := fs.String("inventory", "", "shared inventory directory")
		engagement := fs.String("engagement", "", "engagement id")
		from := fs.String("from", "", "graph JSON file to import")
		source := fs.String("source", "", "provenance source label")
		if err := fs.Parse(args[1:]); err != nil {
			return exitUsage, err
		}
		if *invDir == "" || *engagement == "" || *from == "" {
			return exitUsage, fmt.Errorf("swarm inventory import needs --inventory DIR --engagement ID --from FILE")
		}
		inv, err := swarm.OpenInventory(*invDir, *engagement, true, time.Now().UTC())
		if err != nil {
			return exitError, err
		}
		nodes, edges, err := swarm.ImportGraphFile(inv, *from, *source, time.Now().UTC())
		if err != nil {
			return exitError, err
		}
		summary, issues, err := swarm.VerifyInventory(*invDir, *engagement)
		if err != nil {
			return exitError, err
		}
		if issues == nil {
			issues = []string{}
		}
		return printJSON(map[string]any{"nodes_imported": nodes, "edges_imported": edges, "inventory": summary, "issues": issues})
	case "path":
		fs := flag.NewFlagSet("swarm inventory path", flag.ContinueOnError)
		invDir := fs.String("inventory", "", "shared inventory directory")
		engagement := fs.String("engagement", "", "engagement id")
		from := fs.String("from", "", "source node id")
		to := fs.String("to", "", "destination node id")
		if err := fs.Parse(args[1:]); err != nil {
			return exitUsage, err
		}
		if *invDir == "" || *from == "" || *to == "" {
			return exitUsage, fmt.Errorf("swarm inventory path needs --inventory DIR --from ID --to ID")
		}
		inv, err := swarm.OpenInventory(*invDir, *engagement, false, time.Now().UTC())
		if err != nil {
			return exitError, err
		}
		path, err := inv.Path(*from, *to)
		if err != nil {
			return exitError, err
		}
		return printJSON(map[string]any{"inventory": *invDir, "path": path})
	default:
		return exitUsage, fmt.Errorf("unknown swarm inventory command %q", args[0])
	}
}

func cmdSwarmLogs(args []string) (int, error) {
	fs := flag.NewFlagSet("swarm logs", flag.ContinueOnError)
	state := fs.String("state", swarmStateDefault(), "swarm state directory")
	runID := fs.String("run", "", "run id")
	taskID := fs.String("task", "", "filter to one task id")
	if err := fs.Parse(args); err != nil {
		return exitUsage, err
	}
	stateAbs, err := filepath.Abs(*state)
	if err != nil {
		return exitError, err
	}
	if *runID == "" {
		run, err := swarm.LatestRun(stateAbs)
		if err != nil {
			return exitError, err
		}
		*runID = run.RunID
	}
	events, err := swarm.Events(stateAbs, *runID, *taskID)
	if err != nil {
		return exitError, err
	}
	if events == nil {
		events = []swarm.Event{}
	}
	return printJSON(map[string]any{"run_id": *runID, "events": events})
}

func cmdSwarmControl(action string, args []string) (int, error) {
	fs := flag.NewFlagSet("swarm "+action, flag.ContinueOnError)
	state := fs.String("state", swarmStateDefault(), "swarm state directory")
	runID := fs.String("run", "", "run id")
	if err := fs.Parse(args); err != nil {
		return exitUsage, err
	}
	if *runID == "" {
		return exitUsage, fmt.Errorf("swarm %s needs --run RUN_ID", action)
	}
	stateAbs, err := filepath.Abs(*state)
	if err != nil {
		return exitError, err
	}
	now := time.Now().UTC()
	var run swarm.Run
	switch action {
	case "pause":
		run, err = swarm.Pause(stateAbs, *runID, now)
	case "resume":
		run, err = swarm.Resume(stateAbs, *runID, now)
	case "cancel":
		run, err = swarm.Cancel(stateAbs, *runID, now)
	}
	if err != nil {
		return exitError, err
	}
	return printJSON(run)
}

func cmdSwarmPrune(args []string) (int, error) {
	fs := flag.NewFlagSet("swarm prune", flag.ContinueOnError)
	state := fs.String("state", swarmStateDefault(), "swarm state directory")
	dryRun := fs.Bool("dry-run", false, "report what would be removed without deleting")
	retentionDays := fs.Int("retention-days", 30, "retain terminal runs for N days after finish")
	previewGraceMin := fs.Int("preview-grace-min", 5, "grace period in minutes after preview expiry")
	if err := fs.Parse(args); err != nil {
		return exitUsage, err
	}
	if *retentionDays < 0 {
		return exitUsage, fmt.Errorf("swarm prune: --retention-days must be >= 0")
	}
	if *previewGraceMin < 0 {
		return exitUsage, fmt.Errorf("swarm prune: --preview-grace-min must be >= 0")
	}
	stateAbs, err := filepath.Abs(*state)
	if err != nil {
		return exitError, fmt.Errorf("swarm prune: %w", err)
	}
	now := time.Now().UTC()
	opt := swarm.DefaultPruneOptions(now)
	opt.RunRetention = time.Duration(*retentionDays) * 24 * time.Hour
	opt.PreviewGrace = time.Duration(*previewGraceMin) * time.Minute
	opt.DryRun = *dryRun
	report, err := swarm.PruneState(stateAbs, opt)
	if err != nil {
		return exitError, err
	}
	return printJSON(report)
}

func cmdSwarmVerify(args []string) (int, error) {
	fs := flag.NewFlagSet("swarm verify", flag.ContinueOnError)
	state := fs.String("state", swarmStateDefault(), "swarm state directory")
	runID := fs.String("run", "", "run id (default: latest)")
	trustedKey := fs.String("trusted-key", os.Getenv("MEDJED_SWARM_TRUSTED_KEY"), "Ed25519 public key file for signed grants")
	if err := fs.Parse(args); err != nil {
		return exitUsage, err
	}
	stateAbs, err := filepath.Abs(*state)
	if err != nil {
		return exitError, err
	}
	var pub []byte
	if *trustedKey != "" {
		keyBytes, err := os.ReadFile(*trustedKey)
		if err != nil {
			return exitError, fmt.Errorf("swarm verify: trusted key: %w", err)
		}
		parsed, err := grant.ParsePublicKey(keyBytes)
		if err != nil {
			return exitError, err
		}
		pub = []byte(parsed)
	}
	var res swarm.VerifyResult
	if *runID == "" {
		latest, lerr := swarm.LatestRun(stateAbs)
		if lerr != nil {
			return exitError, lerr
		}
		res, err = swarm.VerifyWithPublicKey(stateAbs, latest.RunID, pub)
	} else {
		res, err = swarm.VerifyWithPublicKey(stateAbs, *runID, pub)
	}
	if err != nil {
		return exitError, err
	}
	if code, err := printJSON(res); err != nil {
		return code, err
	}
	return exitOK, nil
}

func spawnSupervisor(stateDir, runID, sessionID string) error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("swarm start: locate kernel binary: %w", err)
	}
	runDir := filepath.Join(stateDir, "runs", runID)
	logPath := filepath.Join(runDir, "supervisor.log")
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("swarm start: open supervisor log: %w", err)
	}
	defer logFile.Close()
	cmd := exec.Command(exe, "swarm", "supervise", "--state", stateDir, "--run", runID)
	cmd.Env = os.Environ()
	if sessionID != "" {
		cmd.Env = append(cmd.Env, "MEDJED_SWARM_SESSION="+sessionID)
	}
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.Stdin = nil
	configureDetached(cmd)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("swarm start: launch supervisor: %w", err)
	}
	if err := os.WriteFile(filepath.Join(runDir, "supervisor.pid"), []byte(fmt.Sprintf("%d\n", cmd.Process.Pid)), 0o600); err != nil {
		return fmt.Errorf("swarm start: record supervisor pid: %w", err)
	}
	_ = cmd.Process.Release()
	return nil
}

func cmdSwarmKeygen(args []string) (int, error) {
	fs := flag.NewFlagSet("swarm keygen", flag.ContinueOnError)
	outDir := fs.String("out", "", "directory to write swarm.key and swarm.pub")
	force := fs.Bool("force", false, "overwrite existing key files")
	if err := fs.Parse(args); err != nil {
		return exitUsage, err
	}
	if *outDir == "" {
		return exitUsage, fmt.Errorf("swarm keygen needs --out DIR")
	}
	priv, pub, err := grant.GenerateKey()
	if err != nil {
		return exitError, err
	}
	privText, err := grant.EncodePrivateKey(priv)
	if err != nil {
		return exitError, err
	}
	pubText, err := grant.EncodePublicKey(pub)
	if err != nil {
		return exitError, err
	}
	privPath := filepath.Join(*outDir, "swarm.key")
	pubPath := filepath.Join(*outDir, "swarm.pub")
	if !*force {
		for _, p := range []string{privPath, pubPath} {
			if _, err := os.Stat(p); err == nil {
				return exitError, fmt.Errorf("swarm keygen: %s exists (use --force to overwrite)", p)
			}
		}
	}
	if err := os.MkdirAll(*outDir, 0o700); err != nil {
		return exitError, fmt.Errorf("swarm keygen: %w", err)
	}
	if err := os.WriteFile(privPath, []byte(privText), 0o600); err != nil {
		return exitError, fmt.Errorf("swarm keygen: %w", err)
	}
	if err := os.WriteFile(pubPath, []byte(pubText), 0o644); err != nil {
		return exitError, fmt.Errorf("swarm keygen: %w", err)
	}
	return printJSON(map[string]string{
		"private_key": privPath, "public_key": pubPath, "signer": grant.KeyID(pub),
	})
}

func cmdSwarmSign(args []string) (int, error) {
	fs := flag.NewFlagSet("swarm sign", flag.ContinueOnError)
	grantPath := fs.String("grant", "", "grant JSON file to sign")
	keyPath := fs.String("key", "", "Ed25519 private key file")
	outPath := fs.String("out", "", "output signed grant file (default stdout)")
	if err := fs.Parse(args); err != nil {
		return exitUsage, err
	}
	if *grantPath == "" || *keyPath == "" {
		return exitUsage, fmt.Errorf("swarm sign needs --grant FILE --key FILE")
	}
	grantBytes, err := os.ReadFile(*grantPath)
	if err != nil {
		return exitError, fmt.Errorf("swarm sign: %w", err)
	}
	g, err := grant.DecodeForSign(grantBytes)
	if err != nil {
		return exitError, err
	}
	keyBytes, err := os.ReadFile(*keyPath)
	if err != nil {
		return exitError, fmt.Errorf("swarm sign: %w", err)
	}
	priv, err := grant.ParsePrivateKey(keyBytes)
	if err != nil {
		return exitError, err
	}
	signed, err := grant.SignGrant(g, priv)
	if err != nil {
		return exitError, err
	}
	out, err := json.MarshalIndent(signed, "", "  ")
	if err != nil {
		return exitError, err
	}
	out = append(out, '\n')
	if *outPath == "" {
		_, _ = os.Stdout.Write(out)
		return exitOK, nil
	}
	if err := os.WriteFile(*outPath, out, 0o600); err != nil {
		return exitError, fmt.Errorf("swarm sign: %w", err)
	}
	return printJSON(map[string]string{
		"grant": grantPathOrDefault(*outPath), "authorization_id": signed.ID,
		"plan_digest": signed.PlanDigest, "signer": signed.Signer,
	})
}

func grantPathOrDefault(path string) string { return path }

func cmdSwarmCheckpoint(args []string) (int, error) {
	if len(args) == 0 {
		return exitUsage, fmt.Errorf("usage: medjed swarm checkpoint create|verify ...")
	}
	switch args[0] {
	case "create":
		fs := flag.NewFlagSet("swarm checkpoint create", flag.ContinueOnError)
		state := fs.String("state", swarmStateDefault(), "swarm state directory")
		runID := fs.String("run", "", "run id")
		keyPath := fs.String("key", "", "Ed25519 private key file")
		outPath := fs.String("out", "", "checkpoint output file (outside the swarm state root)")
		if err := fs.Parse(args[1:]); err != nil {
			return exitUsage, err
		}
		if *runID == "" || *keyPath == "" || *outPath == "" {
			return exitUsage, fmt.Errorf("swarm checkpoint create needs --run ID --key FILE --out FILE")
		}
		stateAbs, err := filepath.Abs(*state)
		if err != nil {
			return exitError, err
		}
		keyBytes, err := os.ReadFile(*keyPath)
		if err != nil {
			return exitError, fmt.Errorf("swarm checkpoint create: %w", err)
		}
		priv, err := grant.ParsePrivateKey(keyBytes)
		if err != nil {
			return exitError, err
		}
		cp, err := swarm.CreateCheckpoint(stateAbs, *runID, priv, time.Now().UTC())
		if err != nil {
			return exitError, err
		}
		out, err := json.MarshalIndent(cp, "", "  ")
		if err != nil {
			return exitError, err
		}
		if err := os.MkdirAll(filepath.Dir(*outPath), 0o700); err != nil {
			return exitError, err
		}
		if err := os.WriteFile(*outPath, append(out, '\n'), 0o600); err != nil {
			return exitError, fmt.Errorf("swarm checkpoint create: %w", err)
		}
		return printJSON(map[string]any{"checkpoint": cp, "out": *outPath})
	case "verify":
		fs := flag.NewFlagSet("swarm checkpoint verify", flag.ContinueOnError)
		state := fs.String("state", swarmStateDefault(), "swarm state directory")
		runID := fs.String("run", "", "run id (optional; defaults to checkpoint run_id)")
		checkpointPath := fs.String("checkpoint", "", "signed checkpoint file")
		trustedKey := fs.String("trusted-key", os.Getenv("MEDJED_SWARM_TRUSTED_KEY"), "Ed25519 public key file")
		if err := fs.Parse(args[1:]); err != nil {
			return exitUsage, err
		}
		if *checkpointPath == "" || *trustedKey == "" {
			return exitUsage, fmt.Errorf("swarm checkpoint verify needs --checkpoint FILE --trusted-key FILE")
		}
		stateAbs, err := filepath.Abs(*state)
		if err != nil {
			return exitError, err
		}
		cpBytes, err := swarm.ReadCheckpoint(*checkpointPath)
		if err != nil {
			return exitError, err
		}
		keyBytes, err := os.ReadFile(*trustedKey)
		if err != nil {
			return exitError, fmt.Errorf("swarm checkpoint verify: %w", err)
		}
		pub, err := grant.ParsePublicKey(keyBytes)
		if err != nil {
			return exitError, err
		}
		res, err := swarm.VerifyCheckpoint(stateAbs, *runID, cpBytes, pub, time.Now().UTC())
		if err != nil {
			return exitError, err
		}
		if code, err := printJSON(res); err != nil {
			return code, err
		}
		if !res.OK {
			return exitError, nil
		}
		return exitOK, nil
	default:
		return exitUsage, fmt.Errorf("unknown swarm checkpoint command %q", args[0])
	}
}
