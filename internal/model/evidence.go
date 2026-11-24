package model

import (
	"crypto/sha256"
	"encoding/hex"
)

// EvidenceDigest returns a stable SHA-256 over the finding's evidence-bearing
// fields. It is intentionally independent from mutable status fields so the
// digest can be re-verified after triage.
func EvidenceDigest(f *Finding) string {
	if f == nil {
		return ""
	}
	h := sha256.New()
	for _, part := range []string{f.CheckID, f.Title, f.URL, f.Evidence, f.Request, f.Response} {
		h.Write([]byte(part))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}
