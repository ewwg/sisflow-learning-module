package courseauthoring

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	learningcontent "github.com/sisflow/learning-module/internal/content"
	"github.com/sisflow/learning-module/internal/contentproduction"
	learningruntime "github.com/sisflow/learning-module/learning/runtime"
)

type activationRecord struct {
	Previous    *learningruntime.CourseIndexEntry `json:"previous,omitempty"`
	ReleaseID   string                            `json:"release_id"`
	ActivatedAt time.Time                         `json:"activated_at"`
}
type activationHistory struct {
	Records []activationRecord `json:"records"`
}

func (h *Handler) activationStatus(w http.ResponseWriter, courseID string) {
	if !safeID(courseID) {
		writeError(w, 400, "invalid course id")
		return
	}
	indexPath := h.IndexPath
	if indexPath == "" {
		indexPath = filepath.Join("learning", "courses.index.json")
	}
	index, err := learningruntime.LoadCourseIndex(indexPath)
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	entry, active := index.Courses[courseID]
	historyPath := filepath.Join(h.Dir, "activation-history-"+courseID+".json")
	history := activationHistory{Records: []activationRecord{}}
	if b, e := os.ReadFile(historyPath); e == nil {
		if e = json.Unmarshal(b, &history); e != nil {
			writeError(w, 500, e.Error())
			return
		}
	} else if !errors.Is(e, os.ErrNotExist) {
		writeError(w, 500, e.Error())
		return
	}
	lastRelease := ""
	if len(history.Records) > 0 {
		lastRelease = history.Records[len(history.Records)-1].ReleaseID
	}
	writeJSON(w, 200, map[string]any{"active": active && entry.Active, "path": entry.Path, "rollback_available": len(history.Records) > 0, "last_release_id": lastRelease})
}

func (h *Handler) activate(w http.ResponseWriter, courseID, releaseID string) {
	if !safeID(courseID) || len(releaseID) != 16 {
		writeError(w, 400, "invalid course or release id")
		return
	}
	if _, err := hex.DecodeString(releaseID); err != nil {
		writeError(w, 400, "invalid release id")
		return
	}
	indexPath := h.IndexPath
	if indexPath == "" {
		indexPath = filepath.Join("learning", "courses.index.json")
	}
	releaseRoot := h.ReleaseDir
	if releaseRoot == "" {
		releaseRoot = filepath.Join(h.Dir, "releases")
	}
	releaseDir := filepath.Join(releaseRoot, courseID, releaseID)
	configDir := filepath.Join(releaseDir, "config")
	if err := verifyRelease(courseID, releaseDir, configDir); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "release verification failed: "+err.Error())
		return
	}
	contentDir := h.ContentDir
	if contentDir == "" {
		contentDir = filepath.Join("learning", "content")
	}
	if err := learningcontent.ValidateLearningBindings(contentDir, filepath.Join(configDir, "default.json")); err != nil {
		writeError(w, http.StatusUnprocessableEntity, "learning binding validation failed: "+err.Error())
		return
	}
	index, err := learningruntime.LoadCourseIndex(indexPath)
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	previous, hadPrevious := index.Courses[courseID]
	target := learningruntime.CourseIndexEntry{Path: filepath.ToSlash(configDir), Active: true}
	if hadPrevious && previous.Active && filepath.Clean(previous.Path) == filepath.Clean(target.Path) {
		writeJSON(w, 200, map[string]any{"activated": true, "already_active": true, "course_id": courseID, "release_id": releaseID, "restart_required": true})
		return
	}
	historyPath := filepath.Join(h.Dir, "activation-history-"+courseID+".json")
	history := activationHistory{Records: []activationRecord{}}
	if b, e := os.ReadFile(historyPath); e == nil {
		if e = json.Unmarshal(b, &history); e != nil {
			writeError(w, 500, "read activation history: "+e.Error())
			return
		}
	} else if !errors.Is(e, os.ErrNotExist) {
		writeError(w, 500, e.Error())
		return
	}
	rec := activationRecord{ReleaseID: releaseID, ActivatedAt: time.Now().UTC()}
	if hadPrevious {
		p := previous
		rec.Previous = &p
	}
	index.Courses[courseID] = target
	oldIndex, err := os.ReadFile(indexPath)
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	indexBytes, err := json.MarshalIndent(index, "", "  ")
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	indexBytes = append(indexBytes, '\n')
	if err = atomicWrite(indexPath, indexBytes); err != nil {
		writeError(w, 500, "write courses index: "+err.Error())
		return
	}
	history.Records = append(history.Records, rec)
	hb, err := json.MarshalIndent(history, "", "  ")
	if err == nil {
		err = atomicWrite(historyPath, append(hb, '\n'))
	}
	if err != nil {
		restoreErr := atomicWrite(indexPath, oldIndex)
		if restoreErr != nil {
			writeError(w, 500, fmt.Sprintf("activation history write failed (%v) and index rollback failed (%v)", err, restoreErr))
			return
		}
		writeError(w, 500, "activation history write failed; index restored: "+err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"activated": true, "already_active": false, "course_id": courseID, "release_id": releaseID, "restart_required": true, "previous_entry_restored_on_rollback": hadPrevious})
}

func (h *Handler) rollback(w http.ResponseWriter, courseID string) {
	if !safeID(courseID) {
		writeError(w, 400, "invalid course id")
		return
	}
	indexPath := h.IndexPath
	if indexPath == "" {
		indexPath = filepath.Join("learning", "courses.index.json")
	}
	historyPath := filepath.Join(h.Dir, "activation-history-"+courseID+".json")
	b, err := os.ReadFile(historyPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeError(w, 409, "no activation history to roll back")
			return
		}
		writeError(w, 500, err.Error())
		return
	}
	var history activationHistory
	if err = json.Unmarshal(b, &history); err != nil {
		writeError(w, 500, err.Error())
		return
	}
	if len(history.Records) == 0 {
		writeError(w, 409, "no activation history to roll back")
		return
	}
	index, err := learningruntime.LoadCourseIndex(indexPath)
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	oldIndex, err := os.ReadFile(indexPath)
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	last := history.Records[len(history.Records)-1]
	if last.Previous == nil {
		delete(index.Courses, courseID)
	} else {
		index.Courses[courseID] = *last.Previous
	}
	ib, err := json.MarshalIndent(index, "", "  ")
	if err != nil {
		writeError(w, 500, err.Error())
		return
	}
	if err = atomicWrite(indexPath, append(ib, '\n')); err != nil {
		writeError(w, 500, err.Error())
		return
	}
	history.Records = history.Records[:len(history.Records)-1]
	hb, err := json.MarshalIndent(history, "", "  ")
	if err == nil {
		err = atomicWrite(historyPath, append(hb, '\n'))
	}
	if err != nil {
		restoreErr := atomicWrite(indexPath, oldIndex)
		if restoreErr != nil {
			writeError(w, 500, fmt.Sprintf("history update failed (%v) and index restoration failed (%v)", err, restoreErr))
			return
		}
		writeError(w, 500, "history update failed; index restored: "+err.Error())
		return
	}
	writeJSON(w, 200, map[string]any{"rolled_back": true, "course_id": courseID, "restart_required": true, "restored_previous_course": last.Previous != nil})
}

func verifyRelease(courseID, releaseDir, configDir string) error {
	var m contentproduction.ReleaseManifest
	mb, err := os.ReadFile(filepath.Join(releaseDir, "manifest.json"))
	if err != nil {
		return err
	}
	if err = json.Unmarshal(mb, &m); err != nil {
		return err
	}
	if m.CourseID != courseID || m.Status != "ready" || m.CourseVersion == "" {
		return fmt.Errorf("manifest identity/status mismatch")
	}
	if len(m.Artifacts) != 2 {
		return fmt.Errorf("manifest must contain exactly two checksummed artifacts")
	}
	seen := map[string]bool{}
	for _, a := range m.Artifacts {
		if (a.Name != "bundle.json" && a.Name != "quality-report.json") || seen[a.Name] {
			return fmt.Errorf("unexpected or duplicate manifest artifact %q", a.Name)
		}
		seen[a.Name] = true
		data, e := os.ReadFile(filepath.Join(releaseDir, a.Name))
		if e != nil {
			return e
		}
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != strings.ToLower(a.SHA256) || len(data) != a.Size {
			return fmt.Errorf("artifact integrity mismatch: %s", a.Name)
		}
	}
	var q contentproduction.QualityReport
	qb, err := os.ReadFile(filepath.Join(releaseDir, "quality-report.json"))
	if err != nil {
		return err
	}
	if err = json.Unmarshal(qb, &q); err != nil {
		return err
	}
	if q.Status != "passed" || q.CourseID != courseID || q.Version != m.CourseVersion {
		return fmt.Errorf("quality report is not a passed report for this release")
	}
	bundle, err := os.ReadFile(filepath.Join(releaseDir, "bundle.json"))
	if err != nil {
		return err
	}
	runtimeConfig, err := os.ReadFile(filepath.Join(configDir, "default.json"))
	if err != nil {
		return err
	}
	if string(bundle) != string(runtimeConfig) {
		return fmt.Errorf("config/default.json differs from bundle.json")
	}
	loaded, err := learningruntime.LoadCourseBundleFromDir(configDir)
	if err != nil {
		return err
	}
	if loaded.Course.ID != courseID || loaded.Course.Version != m.CourseVersion {
		return fmt.Errorf("runtime bundle identity/version mismatch")
	}
	return nil
}

func atomicWrite(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".activate-*.tmp")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	if _, err = f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err = f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(name, path)
}
