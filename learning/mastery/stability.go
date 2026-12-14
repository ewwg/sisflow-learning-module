package mastery

// IsEvidenceStable reports whether the latest independent-Variant observation
// window demonstrates the requested level. It exposes the canonical mastery
// stability rule to adaptive selection without duplicating its implementation.
func IsEvidenceStable(observations []EvidenceObservation, level, windowSize int) (bool, error) {
	return isEvidenceStable(observations, level, windowSize)
}
