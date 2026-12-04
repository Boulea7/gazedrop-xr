package contextbundle

import (
	"github.com/Boulea7/gazedrop-xr/daemon/internal/capsule"
	"github.com/Boulea7/gazedrop-xr/daemon/internal/model"
)

// redactionAccumulator collects L1/L3 hit counts while packing one Bundle.
type redactionAccumulator struct {
	report model.BundleRedaction
}

func newRedactionAccumulator() *redactionAccumulator {
	return &redactionAccumulator{report: model.BundleRedaction{
		RulesVersion:     "gazedrop-redact-2",
		SecretCategories: map[string]int{},
		PIICategories:    map[string]int{},
	}}
}

func mergeCounts(dst map[string]int, src map[string]int) {
	for k, v := range src {
		dst[k] += v
	}
}

// scrubSession runs L1 secrets + L3 PII on conversation/summary text.
func (a *redactionAccumulator) scrubSession(s string) string {
	clean, secretHits, secretCats, pii := capsule.ScrubSessionText(s)
	a.report.SecretHits += secretHits
	mergeCounts(a.report.SecretCategories, secretCats)
	a.report.PIIHits += pii.Hits
	mergeCounts(a.report.PIICategories, pii.Categories)
	return clean
}

// scrubWorkspace runs L1 only on git state and file excerpts.
func (a *redactionAccumulator) scrubWorkspace(s string) string {
	clean, hits, cats := capsule.ScrubWorkspaceText(s)
	a.report.SecretHits += hits
	mergeCounts(a.report.SecretCategories, cats)
	return clean
}

// noteCredentialStrip counts a stripped URL userinfo block as a secret hit.
func (a *redactionAccumulator) noteCredentialStrip() {
	a.report.SecretHits++
	a.report.SecretCategories["remote_url_credentials"]++
}

func (a *redactionAccumulator) addFilteredFile() {
	a.report.FilteredFiles++
}

func (a *redactionAccumulator) finalize() model.BundleRedaction {
	if len(a.report.SecretCategories) == 0 {
		a.report.SecretCategories = nil
	}
	if len(a.report.PIICategories) == 0 {
		a.report.PIICategories = nil
	}
	return a.report
}
