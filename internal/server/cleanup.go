package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
)

// Cleanup only accepts explicit IDs. Never turn an empty selection or a date
// filter into a wildcard: another run may have finished since the preview.
type cleanupRequest struct {
	IDs     []string
	Mode    string
	Confirm bool
}

type cleanupPreview struct {
	Count int
	Files int
	Bytes int64              // Regular files only, as in the original preview.
	ByID  map[string]runSize `json:",omitempty"`
}

type runSize struct {
	Files        int
	FileBytes    int64
	SummaryBytes int64
}

const maxCleanupRuns = 500

func (req cleanupRequest) valid() bool {
	if len(req.IDs) == 0 || len(req.IDs) > maxCleanupRuns || (req.Mode != "files" && req.Mode != "runs") {
		return false
	}
	seen := make(map[string]bool, len(req.IDs))
	for _, id := range req.IDs {
		n, err := strconv.ParseInt(id, 10, 64)
		if err != nil || n <= 0 || strconv.FormatInt(n, 10) != id || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

var errStale = errors.New("selection_changed")

// Caller holds mu. Completed runs are immutable: file cleanup replaces the
// entry with a copy, so a preview can measure the snapshot after unlocking.
func (req cleanupRequest) selection(state State) (map[string]*Run, error) {
	selected := make(map[string]*Run, len(req.IDs))
	for _, id := range req.IDs {
		selected[id] = nil
	}
	for _, r := range state.Runs {
		matched, requested := selected[r.ID]
		if !requested {
			continue
		}
		if matched != nil || (req.Mode == "files" && r.FilesCleared) {
			return nil, errStale
		}
		switch r.Status {
		case "ok", "partial", "canceled", "interrupted":
			selected[r.ID] = r
		default:
			return nil, errStale
		}
	}
	for _, r := range selected {
		if r == nil {
			return nil, errStale
		}
	}
	return selected, nil
}

// Retain the exact pointer for an active run; execute updates it in place.
func (req cleanupRequest) nextState(state State) (State, error) {
	selected, err := req.selection(state)
	if err != nil {
		return State{}, err
	}
	next := state
	next.Runs = make([]*Run, 0, len(state.Runs))
	for _, r := range state.Runs {
		if selected[r.ID] == nil {
			next.Runs = append(next.Runs, r)
		} else if req.Mode == "files" {
			copyRun := *r
			copyRun.FilesCleared = true
			next.Runs = append(next.Runs, &copyRun)
		}
	}
	return next, nil
}

// An absent directory can be an interrupted cleanup. Allow the user to
// finish removing its index entry, but never accept a symlink as a run root.
func runDirectory(id string) (bool, error) {
	info, err := os.Lstat(id)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.IsDir() {
		return false, errStale
	}
	return true, nil
}

func measureRun(ctx context.Context, run *Run) (runSize, error) {
	if err := ctx.Err(); err != nil {
		return runSize{}, err
	}
	// Count just this entry in state.json, excluding shared settings,
	// schedules and array separators. It can outlive the run directory.
	b, err := json.Marshal(run)
	if err != nil {
		return runSize{}, err
	}
	size := runSize{SummaryBytes: int64(len(b))}
	exists, err := runDirectory(run.ID)
	if err != nil || !exists {
		return size, err
	}
	err = filepath.WalkDir(run.ID, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if d.Type().IsRegular() {
			info, err := d.Info()
			if err != nil {
				return err
			}
			size.Files++
			size.FileBytes += info.Size()
		}
		return nil
	})
	return size, err
}

func (s *server) previewCleanup(ctx context.Context, req cleanupRequest) (cleanupPreview, error) {
	s.mu.Lock()
	selected, err := req.selection(s.state)
	s.mu.Unlock()
	if err != nil {
		return cleanupPreview{}, err
	}
	// Walking a large history must not stall progress updates or the scheduler.
	result := cleanupPreview{Count: len(req.IDs), ByID: make(map[string]runSize, len(req.IDs))}
	for _, id := range req.IDs {
		size, err := measureRun(ctx, selected[id])
		if err != nil {
			return cleanupPreview{}, err
		}
		result.Files += size.Files
		result.Bytes += size.FileBytes
		result.ByID[id] = size
	}
	return result, nil
}

func (s *server) applyCleanup(req cleanupRequest) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next, err := req.nextState(s.state)
	if err != nil {
		return err
	}
	var dirs []string
	for _, id := range req.IDs {
		exists, err := runDirectory(id)
		if err != nil {
			return err
		}
		if exists {
			dirs = append(dirs, id)
		}
	}
	// Reserve space for the new index before deleting anything. Do not copy
	// report data. On an I/O error keep the old index so cleanup can be retried.
	if err := prepareState(next); err != nil {
		if info, statErr := os.Lstat(stateTemp); statErr == nil && info.Mode().IsRegular() {
			_ = os.Remove(stateTemp)
		}
		return err
	}
	defer os.Remove(stateTemp)
	for _, id := range dirs {
		if err := os.RemoveAll(id); err != nil {
			return err
		}
	}
	if err := os.Rename(stateTemp, stateFile); err != nil {
		return err
	}
	s.state = next
	return nil
}

func (s *server) handleCleanup(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "POST required", 405)
		return
	}
	var req cleanupRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&req) != nil || decoder.Decode(new(any)) != io.EOF || !req.valid() {
		http.Error(w, "invalid_selection", 400)
		return
	}
	var err error
	result := cleanupPreview{Count: len(req.IDs)}
	if req.Confirm {
		err = s.applyCleanup(req)
	} else {
		result, err = s.previewCleanup(r.Context(), req)
		if errors.Is(err, context.Canceled) {
			return
		}
	}
	if errors.Is(err, errStale) {
		http.Error(w, errStale.Error(), 409)
		return
	}
	if err != nil {
		log.Printf("cleanup: %v", err)
		http.Error(w, "cleanup_io_error", 500)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(result)
}
