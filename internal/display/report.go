package display

import (
	"encoding/json/jsontext"
	"errors"
	"fmt"

	"github.com/alx-chuong/mcpstet/internal/catalog"
	"github.com/alx-chuong/mcpstet/internal/diff"
)

// reportFormat is the version of the JSON report.
const reportFormat = 2

// Comparison is a finished comparison and the two lists it is about.
type Comparison struct {
	Server          string
	BaselineDigest  string
	CandidateDigest string
	Result          diff.Result
	// Candidate is the list being compared with the baseline.
	Candidate *catalog.Catalog
}

// Status is "match" or "changed".
func (c Comparison) Status() string {
	if c.Result.Match() {
		return "match"
	}
	return "changed"
}

type report struct {
	FormatVersion   int            `json:"formatVersion"`
	Server          string         `json:"server"`
	Status          string         `json:"status"`
	BaselineDigest  string         `json:"baselineDigest"`
	CandidateDigest string         `json:"candidateDigest"`
	Counts          diff.Counts    `json:"counts"`
	Instructions    *reportText    `json:"instructions,omitzero"`
	Changes         []reportChange `json:"changes"`
}

type reportText struct {
	Kind diff.Kind `json:"kind"`
	// NotInExport means the instructions only look removed: the export has
	// no initialize or server/discover result, so it cannot hold any.
	NotInExport bool           `json:"notInExport,omitzero"`
	Before      jsontext.Value `json:"before,omitzero"`
	After       jsontext.Value `json:"after,omitzero"`
}

type reportChange struct {
	Tool      string         `json:"tool"`
	Kind      diff.Kind      `json:"kind"`
	Path      string         `json:"path"`
	Category  string         `json:"category"`
	ModelText bool           `json:"modelText"`
	Before    jsontext.Value `json:"before,omitzero"`
	After     jsontext.Value `json:"after,omitzero"`
}

// JSON returns the report as one JSON object. Values are left out for verify,
// so descriptions do not end up in routine logs.
func (c Comparison) JSON(withValues bool) ([]byte, error) {
	r := report{
		FormatVersion:   reportFormat,
		Server:          c.Server,
		Status:          c.Status(),
		BaselineDigest:  c.BaselineDigest,
		CandidateDigest: c.CandidateDigest,
		Counts:          c.Result.Counts,
		Changes:         make([]reportChange, 0, len(c.Result.Changes)),
	}
	if change := c.Result.Instructions; change != nil {
		r.Instructions = &reportText{Kind: change.Kind, NotInExport: c.instructionsNotInExport()}
		if withValues {
			r.Instructions.Before, r.Instructions.After = change.Before, change.After
		}
	}
	for _, change := range c.Result.Changes {
		out := reportChange{
			Tool:      change.Tool,
			Kind:      change.Kind,
			Path:      string(change.Path),
			Category:  change.Category,
			ModelText: change.ModelText,
		}
		if withValues {
			out.Before, out.After = change.Before, change.After
		}
		r.Changes = append(r.Changes, out)
	}
	data, err := marshalIndent(r, maxReviewBytes, true)
	if errors.Is(err, ErrTooLarge) {
		return nil, fmt.Errorf("the report would be larger than %d MiB", maxReviewBytes>>20)
	}
	return data, err
}
