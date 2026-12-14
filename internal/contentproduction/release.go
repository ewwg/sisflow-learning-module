package contentproduction

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
)

// ReleaseArtifact records a reproducible file in a course release.
type ReleaseArtifact struct {
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
	Size   int    `json:"size_bytes"`
}
type ReleaseManifest struct {
	SchemaVersion  string            `json:"schema_version"`
	CourseID       string            `json:"course_id"`
	CourseVersion  string            `json:"course_version"`
	Title          string            `json:"title"`
	Language       string            `json:"language"`
	Status         string            `json:"status"`
	EntryUnit      string            `json:"entry_unit"`
	UnitCount      int               `json:"unit_count"`
	ExerciseCount  int               `json:"exercise_count"`
	PhotoSlotCount int               `json:"photo_slot_count"`
	Artifacts      []ReleaseArtifact `json:"artifacts"`
}
type ReleaseFiles struct {
	Bundle   []byte
	Quality  []byte
	Manifest []byte
}

// BuildRelease validates the source and compiled bundle, then creates deterministic release files.
func BuildRelease(s Spec, b RuntimeBundle) (ReleaseFiles, error) {
	report := CheckQuality(s, &b)
	if report.Status != "passed" {
		return ReleaseFiles{}, fmt.Errorf("release blocked: %v", report.Errors)
	}
	bundleBytes, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return ReleaseFiles{}, err
	}
	bundleBytes = append(bundleBytes, '\n')
	qualityBytes, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return ReleaseFiles{}, err
	}
	qualityBytes = append(qualityBytes, '\n')
	sum := func(v []byte) string { h := sha256.Sum256(v); return hex.EncodeToString(h[:]) }
	m := ReleaseManifest{SchemaVersion: "1.0", CourseID: s.Course.ID, CourseVersion: s.Course.Version, Title: s.Course.Title, Language: s.Course.Language, Status: "ready", EntryUnit: b.Course.Entry, UnitCount: len(b.Course.Units), ExerciseCount: len(b.Exercises), PhotoSlotCount: len(b.PhotoSlots)}
	m.Artifacts = []ReleaseArtifact{{Name: "bundle.json", SHA256: sum(bundleBytes), Size: len(bundleBytes)}, {Name: "quality-report.json", SHA256: sum(qualityBytes), Size: len(qualityBytes)}}
	sort.Slice(m.Artifacts, func(i, j int) bool { return m.Artifacts[i].Name < m.Artifacts[j].Name })
	manifestBytes, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return ReleaseFiles{}, err
	}
	manifestBytes = append(manifestBytes, '\n')
	return ReleaseFiles{Bundle: bundleBytes, Quality: qualityBytes, Manifest: manifestBytes}, nil
}
