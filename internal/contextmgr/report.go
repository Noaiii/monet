package contextmgr

// WaterlineStage describes how close the in-memory chat history is to the
// configured history window. It is intentionally coarse so the UI can explain
// context pressure without pretending to know exact provider token limits.
type WaterlineStage string

const (
	WaterlineNormal     WaterlineStage = "normal"
	WaterlineWarning    WaterlineStage = "warning"
	WaterlineCompacting WaterlineStage = "compacting"
	WaterlineSaturated  WaterlineStage = "saturated"
)

// Report captures the most recent context cleanup/compaction result so /status
// can explain why history changed.
type Report struct {
	Stage                  WaterlineStage `json:"stage,omitempty"`
	OriginalMessages       int            `json:"original_messages,omitempty"`
	FinalMessages          int            `json:"final_messages,omitempty"`
	OriginalEstimatedRunes int            `json:"original_estimated_runes,omitempty"`
	FinalEstimatedRunes    int            `json:"final_estimated_runes,omitempty"`
	SummaryLines           int            `json:"summary_lines,omitempty"`
	TrimmedToolOutputs     int            `json:"trimmed_tool_outputs,omitempty"`
	FoldedToolRounds       int            `json:"folded_tool_rounds,omitempty"`
	DeduplicatedFailures   int            `json:"deduplicated_failures,omitempty"`
}

// Changed reports whether the latest pass actually rewrote or compacted any
// part of the message history.
func (r Report) Changed() bool {
	return r.OriginalMessages != r.FinalMessages ||
		r.OriginalEstimatedRunes != r.FinalEstimatedRunes ||
		r.SummaryLines > 0 ||
		r.TrimmedToolOutputs > 0 ||
		r.FoldedToolRounds > 0 ||
		r.DeduplicatedFailures > 0
}

func cloneReport(report *Report) *Report {
	if report == nil {
		return nil
	}
	copy := *report
	return &copy
}
