// Package engine orchestrates controlled A/B prompt experiments (F-09),
// isolated slot pooling and (i+r)%2 interleaving (02-design.md §5.4/§6),
// pre-run cost estimation & append-only cost-cap pause/resume (N-05, LE-01..LE-03),
// process-group cancellation & global emergency stop (INF-04),
// isolated playground exploratory runs & multi-turn scenarios (F-38, F-39, D-13),
// and isolated tutorial step checks (D-15).
//
// Strict import boundary (F-18): internal/engine imports ONLY stdlib and
// internal/{osx,store,egress,capture,runners,trace,grade,plugins,diff}.
// It NEVER imports internal/review or internal/api and NEVER executes SQL UPDATE statements (N-04, D-18).
package engine

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/0xmhha/zoorompt/internal/osx"
)

const defaultConcurrency = 2

// Slot identifies one reusable isolated execution directory under <DataDir>/runs/slot-k (02-design.md §5.4).
// Both Arm A and Arm B of the same (case_i, repeat_r) pair execute sequentially on the same Slot
// so cwd and HOME paths are byte-for-byte identical across arms.
type Slot struct {
	Index int
	Dir   string
}

// SlotPool manages a bounded pool of N reusable slots (slot-0 .. slot-(N-1)).
type SlotPool struct {
	dataDir string
	size    int
	ch      chan Slot

	mu    sync.Mutex
	inUse []bool
}

// NewSlotPool creates a bounded slot pool with concurrency slots (defaults to 2 when <= 0).
func NewSlotPool(dataDir string, concurrency int) *SlotPool {
	if concurrency <= 0 {
		concurrency = defaultConcurrency
	}
	ch := make(chan Slot, concurrency)
	for k := 0; k < concurrency; k++ {
		dir := ""
		if strings.TrimSpace(dataDir) != "" {
			dir = filepath.Join(dataDir, "runs", fmt.Sprintf("slot-%d", k))
		}
		ch <- Slot{Index: k, Dir: dir}
	}
	return &SlotPool{
		dataDir: dataDir,
		size:    concurrency,
		ch:      ch,
		inUse:   make([]bool, concurrency),
	}
}

// Size returns the configured slot capacity.
func (p *SlotPool) Size() int {
	if p == nil {
		return 0
	}
	return p.size
}

// Acquire blocks until a slot is available or ctx is cancelled.
func (p *SlotPool) Acquire(ctx context.Context) (Slot, error) {
	if p == nil {
		return Slot{}, errors.New("slot pool is nil")
	}
	select {
	case <-ctx.Done():
		return Slot{}, ctx.Err()
	case s := <-p.ch:
		p.mu.Lock()
		if s.Index >= 0 && s.Index < len(p.inUse) {
			p.inUse[s.Index] = true
		}
		p.mu.Unlock()
		return s, nil
	}
}

// Release sanitizes and returns slot to the pool. Double-release is safely ignored.
func (p *SlotPool) Release(s Slot) {
	if p == nil {
		return
	}
	p.mu.Lock()
	if s.Index < 0 || s.Index >= len(p.inUse) || !p.inUse[s.Index] {
		p.mu.Unlock()
		return
	}
	p.inUse[s.Index] = false
	p.mu.Unlock()

	// Defense-in-depth (F-10): delete any private/ folder unread before returning slot to pool.
	if s.Dir != "" {
		removePrivateUnread(filepath.Join(s.Dir, "work"))
		_ = os.RemoveAll(s.Dir)
	}

	p.ch <- s
}

// archiveAndResetSlot moves/copies sanitized non-private workdir artifacts to <DataDir>/runs/<runID>/work
// and wipes the slot directory cleanly so no state bleeds between Arm A and Arm B (02-design.md §5.4, F-10, N-12).
func archiveAndResetSlot(dataDir string, slot Slot, runID string) {
	if slot.Dir == "" {
		return
	}
	workDir := filepath.Join(slot.Dir, "work")
	// Always delete any private/ folder unread first (F-10).
	removePrivateUnread(workDir)

	if strings.TrimSpace(dataDir) != "" && strings.TrimSpace(runID) != "" {
		if _, err := os.Stat(workDir); err == nil {
			archiveWorkDir := filepath.Join(dataDir, "runs", runID, "work")
			if mkErr := os.MkdirAll(archiveWorkDir, 0o700); mkErr == nil {
				_ = copyWorkdirContained(workDir, archiveWorkDir)
			}
		}
	}

	// Clean slot directory completely before next arm or release.
	_ = os.RemoveAll(slot.Dir)
}

func removePrivateUnread(root string) {
	if root == "" {
		return
	}
	if _, err := os.Stat(root); err != nil {
		return
	}
	var toRemove []string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == root {
			return nil
		}
		if strings.EqualFold(d.Name(), "private") {
			toRemove = append(toRemove, p)
			if d.IsDir() {
				return fs.SkipDir
			}
		}
		return nil
	})
	for _, p := range toRemove {
		_ = os.RemoveAll(p)
	}
}

func copyWorkdirContained(srcWorkDir, dstWorkDir string) error {
	return filepath.WalkDir(srcWorkDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || p == srcWorkDir {
			return nil
		}
		rel, err := filepath.Rel(srcWorkDir, p)
		if err != nil {
			return nil
		}
		base := d.Name()
		if base == ".git" || base == ".DS_Store" || strings.EqualFold(base, "private") {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		// Enforce canonical symlink/private containment before reading (N-12).
		srcCanon, err := osx.ContainPath(srcWorkDir, rel)
		if err != nil {
			return nil
		}
		dstCanon, err := osx.ContainPath(dstWorkDir, rel)
		if err != nil {
			return nil
		}
		info, err := os.Stat(srcCanon)
		if err != nil || !info.Mode().IsRegular() {
			return nil
		}
		data, err := os.ReadFile(srcCanon)
		if err != nil {
			return nil
		}
		if err := os.MkdirAll(filepath.Dir(dstCanon), 0o700); err != nil {
			return nil
		}
		return os.WriteFile(dstCanon, data, 0o600)
	})
}
