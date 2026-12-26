// Package cut is the data model of a video built as a sequence of short cuts.
//
// It depends on nothing else in the module, so the caller can store a []Cut as JSON and hand it
// back to runner later: a cut whose VideoURI is set is generated and is skipped on the next run.
package cut

import (
	"errors"
	"fmt"
	"strings"
)

// ErrInvalid is wrapped by every error Validate returns.
var ErrInvalid = errors.New("cut: invalid")

// Chain says how a cut continues from the cut before it.
type Chain string

const (
	// ChainNone generates the cut on its own (the zero value).
	ChainNone Chain = ""
	// ChainLastFrame starts the cut from the last frame of the previous cut. The run needs a
	// runner.FrameExtractor.
	ChainLastFrame Chain = "last_frame"
	// ChainExtend asks the model to continue the previous cut's video. The result is the whole
	// video, the previous cut's footage (re-encoded) followed by the continuation, so it replaces
	// the previous cut in an edit rather than following it.
	ChainExtend Chain = "extend"
)

// Cut is one shot of the video.
type Cut struct {
	// ID names the cut for the caller (for example "s02-c01"). It must be unique within a plan.
	ID string `json:"id"`
	// Prompt is what the cut shows. The library adds nothing to it.
	Prompt string `json:"prompt"`
	// DurationSeconds is the length to ask for.
	DurationSeconds int `json:"duration_seconds"`
	// Chain is ChainNone for the first cut.
	Chain Chain `json:"chain,omitempty"`
	// StartImage is a gs:// image the cut starts from (a keyframe). It is ignored under
	// ChainLastFrame, where the previous cut's last frame takes its place.
	StartImage string `json:"start_image,omitempty"`
	// References are gs:// images of characters or style the cut must keep to.
	References []string `json:"references,omitempty"`

	// VideoURI is the gs:// URI of the generated video. Clear it to have the cut generated again.
	VideoURI string `json:"video_uri,omitempty"`
	// InteractionID identifies the generation on the model side, for tracing.
	InteractionID string `json:"interaction_id,omitempty"`
}

// Generated reports whether the cut already has its video.
func (c Cut) Generated() bool { return c.VideoURI != "" }

// Validate checks one cut on its own. Position-dependent rules are checked by ValidatePlan.
func (c Cut) Validate() error {
	switch {
	case strings.TrimSpace(c.ID) == "":
		return fmt.Errorf("%w: id is empty", ErrInvalid)
	case strings.TrimSpace(c.Prompt) == "":
		return fmt.Errorf("%w: cut %s has no prompt", ErrInvalid, c.ID)
	case c.DurationSeconds <= 0:
		return fmt.Errorf("%w: cut %s has duration %d", ErrInvalid, c.ID, c.DurationSeconds)
	}
	switch c.Chain {
	case ChainNone, ChainLastFrame, ChainExtend:
	default:
		return fmt.Errorf("%w: cut %s has unknown chain %q", ErrInvalid, c.ID, c.Chain)
	}
	if c.StartImage != "" && !IsGCSURI(c.StartImage) {
		return fmt.Errorf("%w: cut %s start_image %q is not a gs:// URI", ErrInvalid, c.ID, c.StartImage)
	}
	for i, ref := range c.References {
		if !IsGCSURI(ref) {
			return fmt.Errorf("%w: cut %s references[%d] %q is not a gs:// URI", ErrInvalid, c.ID, i, ref)
		}
	}
	return nil
}

// ValidatePlan checks every cut and the rules that depend on order: IDs are unique and the first
// cut does not chain.
func ValidatePlan(cuts []Cut) error {
	if len(cuts) == 0 {
		return fmt.Errorf("%w: no cuts", ErrInvalid)
	}
	seen := make(map[string]bool, len(cuts))
	for i, c := range cuts {
		if err := c.Validate(); err != nil {
			return err
		}
		if seen[c.ID] {
			return fmt.Errorf("%w: id %s appears twice", ErrInvalid, c.ID)
		}
		seen[c.ID] = true
		if i == 0 && c.Chain != ChainNone {
			return fmt.Errorf("%w: the first cut %s cannot chain", ErrInvalid, c.ID)
		}
	}
	return nil
}

// TotalSeconds is the sum of the requested durations, for a cost cap on the caller's side.
func TotalSeconds(cuts []Cut) int {
	total := 0
	for _, c := range cuts {
		total += c.DurationSeconds
	}
	return total
}

// PendingSeconds is the requested duration of the cuts not generated yet: what a run would bill.
func PendingSeconds(cuts []Cut) int {
	total := 0
	for _, c := range cuts {
		if !c.Generated() {
			total += c.DurationSeconds
		}
	}
	return total
}

// IsGCSURI reports whether s is a gs:// URI with a bucket and an object.
func IsGCSURI(s string) bool {
	rest, ok := strings.CutPrefix(s, "gs://")
	if !ok {
		return false
	}
	bucket, object, ok := strings.Cut(rest, "/")
	return ok && bucket != "" && object != ""
}
