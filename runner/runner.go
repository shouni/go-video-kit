// Package runner generates a plan of cuts in order, chaining each cut to the one before it when the
// plan asks for it.
//
// The runner stores nothing. It reports every finished cut to the caller's Observer, which is where
// the caller saves the plan; a cut whose VideoURI is set is skipped on the next run, so a run that
// stopped midway resumes where it stopped.
package runner

import (
	"context"
	"errors"
	"fmt"

	"github.com/shouni/go-video-kit/cut"
	"github.com/shouni/go-video-kit/omni"
)

var (
	// ErrNoFrameExtractor is returned when a cut chains by last frame and no FrameExtractor is set.
	ErrNoFrameExtractor = errors.New("runner: a cut chains by last frame but no FrameExtractor is set")
	// ErrChainBroken is returned when a cut chains to a previous cut that has no video.
	ErrChainBroken = errors.New("runner: the previous cut has no video to chain from")
)

// Generator generates one cut. *omni.Client satisfies it.
type Generator interface {
	Generate(ctx context.Context, req omni.Request) (*omni.Result, error)
}

// FrameExtractor returns a gs:// image of the last frame of a gs:// video. Reading the video and
// writing the image are storage concerns, so the implementation is the caller's.
type FrameExtractor interface {
	LastFrame(ctx context.Context, videoURI string) (imageURI string, err error)
}

// Observer is called after each cut is generated, with the whole plan as it now stands and the
// index of the cut that finished. Returning an error stops the run (for example when saving
// failed, so the next cut is not billed for a plan that could not be recorded).
type Observer func(ctx context.Context, cuts []cut.Cut, index int) error

// Settings are the request fields shared by every cut of a run.
type Settings struct {
	// Model is the model ID. Required.
	Model string
	// AspectRatio is required.
	AspectRatio omni.AspectRatio
	// Resolution is optional.
	Resolution omni.Resolution
	// OutputURI returns the gs:// prefix for one cut's video. Required.
	OutputURI func(c cut.Cut) string
	// Seed is passed to every cut when set.
	Seed *int
}

// Runner runs plans. Configure it once and reuse it; it holds no per-run state.
type Runner struct {
	generator Generator
	frames    FrameExtractor
	settings  Settings
}

// Option configures a Runner.
type Option func(*Runner)

// WithFrameExtractor enables cut.ChainLastFrame.
func WithFrameExtractor(f FrameExtractor) Option {
	return func(r *Runner) { r.frames = f }
}

// New creates a Runner.
func New(generator Generator, settings Settings, opts ...Option) (*Runner, error) {
	switch {
	case generator == nil:
		return nil, errors.New("runner: generator is nil")
	case settings.Model == "":
		return nil, errors.New("runner: Settings.Model is empty")
	case settings.OutputURI == nil:
		return nil, errors.New("runner: Settings.OutputURI is nil")
	}
	r := &Runner{generator: generator, settings: settings}
	for _, opt := range opts {
		opt(r)
	}
	return r, nil
}

// Run generates every cut not generated yet, in order, and returns the plan with the results
// filled in. It stops at the first failure: a later cut may chain to the failed one, and the cuts
// already paid for are kept in the returned plan (and were already reported to observe).
// The input slice is not modified.
func (r *Runner) Run(ctx context.Context, plan []cut.Cut, observe Observer) ([]cut.Cut, error) {
	if err := cut.ValidatePlan(plan); err != nil {
		return nil, err
	}
	cuts := make([]cut.Cut, len(plan))
	copy(cuts, plan)
	for i := range cuts {
		cuts[i].References = append([]string(nil), plan[i].References...)
	}
	if r.frames == nil {
		for i, c := range cuts {
			if !c.Generated() && c.Chain == cut.ChainLastFrame {
				return cuts, fmt.Errorf("cut %s (#%d): %w", c.ID, i, ErrNoFrameExtractor)
			}
		}
	}

	for i := range cuts {
		if cuts[i].Generated() {
			continue
		}
		req, err := r.request(ctx, cuts, i)
		if err != nil {
			return cuts, fmt.Errorf("cut %s (#%d): %w", cuts[i].ID, i, err)
		}
		res, err := r.generator.Generate(ctx, req)
		if err != nil {
			return cuts, fmt.Errorf("cut %s (#%d): %w", cuts[i].ID, i, err)
		}
		cuts[i].VideoURI = res.VideoURI
		cuts[i].InteractionID = res.InteractionID
		if observe != nil {
			if err := observe(ctx, cuts, i); err != nil {
				return cuts, fmt.Errorf("cut %s (#%d): observer: %w", cuts[i].ID, i, err)
			}
		}
	}
	return cuts, nil
}

// request builds the generation request for cuts[i], resolving its chain.
func (r *Runner) request(ctx context.Context, cuts []cut.Cut, i int) (omni.Request, error) {
	c := cuts[i]
	req := omni.Request{
		Model:           r.settings.Model,
		Prompt:          c.Prompt,
		DurationSeconds: c.DurationSeconds,
		AspectRatio:     r.settings.AspectRatio,
		Resolution:      r.settings.Resolution,
		StartImage:      c.StartImage,
		References:      c.References,
		Seed:            r.settings.Seed,
		OutputURI:       r.settings.OutputURI(c),
	}
	if c.Chain == cut.ChainNone {
		return req, nil
	}

	prev := cuts[i-1] // ValidatePlan guarantees the first cut does not chain.
	if !prev.Generated() {
		return omni.Request{}, ErrChainBroken
	}
	switch c.Chain {
	case cut.ChainLastFrame:
		frame, err := r.frames.LastFrame(ctx, prev.VideoURI)
		if err != nil {
			return omni.Request{}, fmt.Errorf("last frame of %s: %w", prev.ID, err)
		}
		req.StartImage = frame
		req.Task = omni.TaskImageToVideo
	case cut.ChainExtend:
		req.SourceVideo = prev.VideoURI
		req.Task = omni.TaskExtend
	}
	return req, nil
}
