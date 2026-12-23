package swarm

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	// DefaultPreviewGrace is how long an expired preview is kept before prune
	// reclaims it.
	DefaultPreviewGrace = 5 * time.Minute
	// DefaultRunRetention is how long a terminal run directory is retained.
	DefaultRunRetention = 30 * 24 * time.Hour
	staleTempMaxAge     = 24 * time.Hour
)

// PruneOptions controls reclamation of expired previews, old terminal runs
// and stale temporary entries under one swarm state root.
type PruneOptions struct {
	Now          time.Time
	PreviewGrace time.Duration
	RunRetention time.Duration
	DryRun       bool
}

// DefaultPruneOptions returns the conservative default lifecycle policy.
func DefaultPruneOptions(now time.Time) PruneOptions {
	if now.IsZero() {
		now = time.Now().UTC()
	}
	return PruneOptions{
		Now:          now.UTC(),
		PreviewGrace: DefaultPreviewGrace,
		RunRetention: DefaultRunRetention,
	}
}

// PruneReport is the JSON summary returned by PruneState and
// `medjed swarm prune`. In DryRun mode the removal counters and paths describe
// what would be reclaimed without deleting anything.
type PruneReport struct {
	StateDir          string    `json:"state_dir"`
	DryRun            bool      `json:"dry_run"`
	Now               time.Time `json:"now"`
	PreviewsRemoved   int       `json:"previews_removed"`
	RunsRemoved       int       `json:"runs_removed"`
	TempFilesRemoved  int       `json:"temp_files_removed"`
	TempDirsRemoved   int       `json:"temp_dirs_removed"`
	BytesReclaimed    int64     `json:"bytes_reclaimed"`
	RemovedPaths      []string  `json:"removed_paths"`
	SkippedActive     int       `json:"skipped_active"`
	SkippedPinned     int       `json:"skipped_pinned"`
	SkippedUnexpired  int       `json:"skipped_unexpired"`
	SkippedReferenced int       `json:"skipped_referenced"`
	SkippedMalformed  int       `json:"skipped_malformed"`
	Errors            []string  `json:"errors,omitempty"`
}

type previewPruneCandidate struct {
	id       string
	manifest string
	copyDir  string
}

func (c previewPruneCandidate) paths() []string {
	// Remove the copy directory first so a crash leaves at worst the manifest,
	// which a later prune can still recognise and retry.
	if c.copyDir == "" {
		return []string{c.manifest}
	}
	return []string{c.copyDir, c.manifest}
}

type runPruneCandidate struct {
	id  string
	dir string
}

// PruneState reclaims expired previews, old terminal runs and stale temp
// entries under stateDir. Shared audit stores (evidence, ledger, inventory and
// auth-consumed) are never touched. Active, pinned and malformed run/preview
// entries are preserved.
func PruneState(stateDir string, opt PruneOptions) (PruneReport, error) {
	return pruneState(stateDir, opt, "", "")
}

// autoPruneState runs a best-effort prune with the default policy. Errors are
// ignored so normal preview/start operations never fail because of
// housekeeping. The preview currently being created or started is protected.
func autoPruneState(stateDir string, now time.Time, protectPreviewID string) {
	_, _ = pruneState(stateDir, DefaultPruneOptions(now), protectPreviewID, "")
}

func normalizePruneOptions(opt PruneOptions) PruneOptions {
	if opt.Now.IsZero() {
		opt.Now = time.Now().UTC()
	} else {
		opt.Now = opt.Now.UTC()
	}
	if opt.PreviewGrace == 0 && opt.RunRetention == 0 {
		// A zero-value policy should not turn into "prune everything".
		def := DefaultPruneOptions(opt.Now)
		opt.PreviewGrace = def.PreviewGrace
		opt.RunRetention = def.RunRetention
	}
	if opt.PreviewGrace < 0 {
		opt.PreviewGrace = 0
	}
	if opt.RunRetention < 0 {
		opt.RunRetention = 0
	}
	return opt
}

func pruneState(stateDir string, opt PruneOptions, protectPreviewID, protectRunID string) (PruneReport, error) {
	if strings.TrimSpace(stateDir) == "" {
		return PruneReport{}, fmt.Errorf("swarm prune: state directory is required")
	}
	stateAbs, err := filepath.Abs(stateDir)
	if err != nil {
		return PruneReport{}, fmt.Errorf("swarm prune: %w", err)
	}
	opt = normalizePruneOptions(opt)
	sp := StatePaths{Root: stateAbs}
	report := PruneReport{
		StateDir:     stateAbs,
		DryRun:       opt.DryRun,
		Now:          opt.Now,
		RemovedPaths: []string{},
	}
	skipDirs := map[string]bool{}
	referencedPreviews := map[string]bool{}

	runCandidates, err := discoverRunCandidates(sp, opt, &report, protectRunID, referencedPreviews, skipDirs)
	if err != nil {
		return report, err
	}
	previewCandidates, err := discoverPreviewCandidates(sp, opt, &report, protectPreviewID, referencedPreviews, skipDirs)
	if err != nil {
		return report, err
	}

	for _, c := range previewCandidates {
		removedManifest := false
		for _, p := range c.paths() {
			size := pathBytes(p)
			if !opt.DryRun {
				if err := os.RemoveAll(p); err != nil {
					report.Errors = append(report.Errors, fmt.Sprintf("preview %s: %v", c.id, err))
					continue
				}
			}
			report.BytesReclaimed += size
			report.RemovedPaths = append(report.RemovedPaths, p)
			if p == c.manifest {
				removedManifest = true
			}
		}
		if removedManifest {
			report.PreviewsRemoved++
		}
	}

	for _, c := range runCandidates {
		if opt.DryRun {
			report.RunsRemoved++
			report.BytesReclaimed += pathBytes(c.dir)
			report.RemovedPaths = append(report.RemovedPaths, c.dir)
			continue
		}
		run, err := LoadRun(stateAbs, c.id)
		if err != nil {
			report.Errors = append(report.Errors, fmt.Sprintf("run %s: %v", c.id, err))
			continue
		}
		if name := c.id; name == protectRunID {
			report.SkippedActive++
			continue
		}
		if !isTerminalRunStatus(run.Status) {
			if isActiveRunStatus(run.Status) {
				report.SkippedActive++
			} else {
				report.SkippedMalformed++
			}
			continue
		}
		base := runBaseTime(run)
		if base.IsZero() || !base.Add(opt.RunRetention).Before(opt.Now) {
			continue
		}
		if hasKeepMarker(c.dir) {
			report.SkippedPinned++
			continue
		}
		release, ok := tryAcquireRunLocks(sp, c.id)
		if !ok {
			report.SkippedActive++
			continue
		}
		size := pathBytes(c.dir)
		removeErr := os.RemoveAll(c.dir)
		release()
		if removeErr != nil {
			report.Errors = append(report.Errors, fmt.Sprintf("run %s: %v", c.id, removeErr))
			continue
		}
		report.RunsRemoved++
		report.BytesReclaimed += size
		report.RemovedPaths = append(report.RemovedPaths, c.dir)
	}

	pruneStateRootTemps(stateAbs, opt, &report)
	pruneStaleTempsInTree(sp.PreviewsDir(), opt, &report, skipDirs)
	pruneStaleTempsInTree(sp.RunsDir(), opt, &report, skipDirs)
	return report, nil
}

func discoverRunCandidates(sp StatePaths, opt PruneOptions, report *PruneReport, protectRunID string, referencedPreviews, skipDirs map[string]bool) ([]runPruneCandidate, error) {
	entries, err := os.ReadDir(sp.RunsDir())
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("swarm prune: runs: %w", err)
	}
	var out []runPruneCandidate
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".tmp-") {
			continue
		}
		path := sp.RunDir(name)
		if !entry.IsDir() {
			report.SkippedMalformed++
			continue
		}
		if !strings.HasPrefix(name, "run-") || !safeIDPattern.MatchString(name) {
			report.SkippedMalformed++
			skipDirs[path] = true
			continue
		}
		run, err := LoadRun(sp.Root, name)
		if err != nil {
			report.SkippedMalformed++
			skipDirs[path] = true
			continue
		}
		if run.PreviewID != "" {
			referencedPreviews[run.PreviewID] = true
		}
		if name == protectRunID {
			report.SkippedActive++
			skipDirs[path] = true
			continue
		}
		if !isTerminalRunStatus(run.Status) {
			if isActiveRunStatus(run.Status) {
				report.SkippedActive++
			} else {
				report.SkippedMalformed++
			}
			skipDirs[path] = true
			continue
		}
		base := runBaseTime(run)
		if base.IsZero() {
			report.SkippedMalformed++
			skipDirs[path] = true
			continue
		}
		if hasKeepMarker(path) {
			report.SkippedPinned++
			skipDirs[path] = true
			continue
		}
		if !base.Add(opt.RunRetention).Before(opt.Now) {
			continue
		}
		if release, ok := tryAcquireRunLocks(sp, name); !ok {
			report.SkippedActive++
			skipDirs[path] = true
			continue
		} else {
			release()
		}
		out = append(out, runPruneCandidate{id: name, dir: path})
	}
	return out, nil
}

func discoverPreviewCandidates(sp StatePaths, opt PruneOptions, report *PruneReport, protectPreviewID string, referencedPreviews, skipDirs map[string]bool) ([]previewPruneCandidate, error) {
	entries, err := os.ReadDir(sp.PreviewsDir())
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("swarm prune: previews: %w", err)
	}
	type manifestEntry struct {
		id   string
		path string
		pv   Preview
	}
	var manifests []manifestEntry
	dirs := map[string]string{}
	namedManifests := map[string]bool{}
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".tmp-") {
			continue
		}
		path := filepath.Join(sp.PreviewsDir(), name)
		if entry.IsDir() {
			if !strings.HasPrefix(name, "pv-") || !safeIDPattern.MatchString(name) {
				report.SkippedMalformed++
				skipDirs[path] = true
				continue
			}
			dirs[name] = path
			continue
		}
		if entry.Type()&os.ModeSymlink != 0 || !entry.Type().IsRegular() || !strings.HasSuffix(name, ".json") {
			report.SkippedMalformed++
			continue
		}
		id := strings.TrimSuffix(name, ".json")
		if !strings.HasPrefix(id, "pv-") || !safeIDPattern.MatchString(id) {
			report.SkippedMalformed++
			continue
		}
		namedManifests[id] = true
		pv, err := LoadPreview(sp.Root, id)
		if err != nil {
			report.SkippedMalformed++
			continue
		}
		manifests = append(manifests, manifestEntry{id: id, path: path, pv: pv})
	}
	seen := map[string]bool{}
	var out []previewPruneCandidate
	for _, m := range manifests {
		seen[m.id] = true
		copyPath, hasCopy := dirs[m.id]
		if m.id == protectPreviewID {
			if hasCopy {
				skipDirs[copyPath] = true
			}
			continue
		}
		if referencedPreviews[m.id] {
			report.SkippedReferenced++
			if hasCopy {
				skipDirs[copyPath] = true
			}
			continue
		}
		if m.pv.ExpiresAt.IsZero() {
			report.SkippedMalformed++
			if hasCopy {
				skipDirs[copyPath] = true
			}
			continue
		}
		if !opt.Now.After(m.pv.ExpiresAt.Add(opt.PreviewGrace)) {
			report.SkippedUnexpired++
			continue
		}
		cand := previewPruneCandidate{id: m.id, manifest: m.path}
		if hasCopy {
			info, lerr := os.Lstat(copyPath)
			if lerr != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
				report.SkippedMalformed++
				skipDirs[copyPath] = true
				continue
			}
			cand.copyDir = copyPath
			skipDirs[copyPath] = true
		}
		out = append(out, cand)
	}
	for id, path := range dirs {
		if seen[id] {
			continue
		}
		if namedManifests[id] {
			skipDirs[path] = true
			continue
		}
		// Orphan preview copy directories are malformed and never removed.
		report.SkippedMalformed++
		skipDirs[path] = true
	}
	return out, nil
}

func pruneStateRootTemps(stateDir string, opt PruneOptions, report *PruneReport) {
	entries, err := os.ReadDir(stateDir)
	if err != nil {
		if !os.IsNotExist(err) {
			report.Errors = append(report.Errors, fmt.Sprintf("state root: %v", err))
		}
		return
	}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), ".tmp-") {
			continue
		}
		pruneTempEntry(filepath.Join(stateDir, entry.Name()), opt, report)
	}
}

func pruneStaleTempsInTree(root string, opt PruneOptions, report *PruneReport, skipDirs map[string]bool) {
	if _, err := os.Lstat(root); err != nil {
		return
	}
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if path == root {
			return nil
		}
		if d.IsDir() {
			if skipDirs[path] {
				return filepath.SkipDir
			}
			if strings.HasPrefix(d.Name(), ".tmp-") {
				pruneTempEntry(path, opt, report)
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(d.Name(), ".tmp-") {
			pruneTempEntry(path, opt, report)
		}
		return nil
	})
}

func pruneTempEntry(path string, opt PruneOptions, report *PruneReport) bool {
	info, err := os.Lstat(path)
	if err != nil {
		return false
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return false
	}
	if !opt.Now.After(info.ModTime().Add(staleTempMaxAge)) {
		return false
	}
	if info.IsDir() {
		if tempDirContainsLock(path) {
			return false
		}
		size := pathBytes(path)
		if !opt.DryRun {
			if err := os.RemoveAll(path); err != nil {
				report.Errors = append(report.Errors, fmt.Sprintf("temp dir %s: %v", path, err))
				return false
			}
		}
		report.TempDirsRemoved++
		report.BytesReclaimed += size
		report.RemovedPaths = append(report.RemovedPaths, path)
		return true
	}
	if !info.Mode().IsRegular() {
		return false
	}
	size := info.Size()
	if !opt.DryRun {
		if err := os.Remove(path); err != nil {
			report.Errors = append(report.Errors, fmt.Sprintf("temp file %s: %v", path, err))
			return false
		}
	}
	report.TempFilesRemoved++
	report.BytesReclaimed += size
	report.RemovedPaths = append(report.RemovedPaths, path)
	return true
}

func tempDirContainsLock(dir string) bool {
	found := false
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() && strings.HasSuffix(d.Name(), ".lock") {
			found = true
			return fs.SkipAll
		}
		return nil
	})
	return found
}

func pathBytes(path string) int64 {
	info, err := os.Lstat(path)
	if err != nil {
		return 0
	}
	if !info.IsDir() {
		if info.Mode().IsRegular() {
			return info.Size()
		}
		return 0
	}
	var total int64
	_ = filepath.WalkDir(path, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		info, ierr := d.Info()
		if ierr != nil {
			return nil
		}
		if info.Mode().IsRegular() {
			total += info.Size()
		}
		return nil
	})
	return total
}

func hasKeepMarker(dir string) bool {
	for _, name := range []string{"KEEP", "keep"} {
		if info, err := os.Lstat(filepath.Join(dir, name)); err == nil && !info.IsDir() {
			return true
		}
	}
	return false
}

func isTerminalRunStatus(status string) bool {
	switch status {
	case StatusFinished, StatusCancelled, StatusDenied:
		return true
	}
	return false
}

func isActiveRunStatus(status string) bool {
	switch status {
	case StatusQueued, StatusRunning, StatusPausing, StatusPaused, StatusResuming, StatusCancelling, StatusReconciling:
		return true
	}
	return false
}

func runBaseTime(run Run) time.Time {
	if !run.FinishedAt.IsZero() {
		return run.FinishedAt
	}
	return run.CreatedAt
}

func tryAcquireRunLocks(sp StatePaths, runID string) (func(), bool) {
	var releases []func()
	releaseAll := func() {
		for i := len(releases) - 1; i >= 0; i-- {
			releases[i]()
		}
	}
	for _, path := range []string{sp.RunStateLock(runID), sp.RunEventsLock(runID), sp.RunWriteLock(runID)} {
		if !fileExists(path) {
			continue
		}
		unlock, ok, err := tryLockFile(path)
		if err != nil || !ok {
			releaseAll()
			return nil, false
		}
		releases = append(releases, unlock)
	}
	return releaseAll, true
}
