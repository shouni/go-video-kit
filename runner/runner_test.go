package runner

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shouni/go-video-kit/cut"
	"github.com/shouni/go-video-kit/omni"
)

type fakeGenerator struct {
	requests []omni.Request
	failOn   string
}

func (f *fakeGenerator) Generate(_ context.Context, req omni.Request) (*omni.Result, error) {
	f.requests = append(f.requests, req)
	if req.Prompt == f.failOn {
		return nil, errors.New("generation failed")
	}
	return &omni.Result{VideoURI: req.OutputURI + "video.mp4", InteractionID: "it-" + req.Prompt}, nil
}

type fakeFrames struct{ calls []string }

func (f *fakeFrames) LastFrame(_ context.Context, videoURI string) (string, error) {
	f.calls = append(f.calls, videoURI)
	return videoURI + ".last.png", nil
}

func settings() Settings {
	return Settings{
		Model:       "gemini-omni-1.2-flash",
		AspectRatio: omni.Landscape,
		OutputURI:   func(c cut.Cut) string { return "gs://bucket/jobs/j1/" + c.ID + "/" },
	}
}

func plan() []cut.Cut {
	return []cut.Cut{
		{ID: "c1", Prompt: "one", DurationSeconds: 5, References: []string{"gs://bucket/character.png"}},
		{ID: "c2", Prompt: "two", DurationSeconds: 5, Chain: cut.ChainLastFrame},
		{ID: "c3", Prompt: "three", DurationSeconds: 4, Chain: cut.ChainExtend},
	}
}

func TestRunChainsEachCutToTheOneBefore(t *testing.T) {
	gen, frames := &fakeGenerator{}, &fakeFrames{}
	r, err := New(gen, settings(), WithFrameExtractor(frames))
	require.NoError(t, err)

	var observed []int
	got, err := r.Run(context.Background(), plan(), func(_ context.Context, cuts []cut.Cut, i int) error {
		observed = append(observed, i)
		assert.True(t, cuts[i].Generated(), "the observer sees the finished cut")
		return nil
	})
	require.NoError(t, err)
	assert.Equal(t, []int{0, 1, 2}, observed)
	require.Len(t, gen.requests, 3)

	assert.Equal(t, omni.TaskAuto, gen.requests[0].Task)
	assert.Equal(t, []string{"gs://bucket/character.png"}, gen.requests[0].References)

	assert.Equal(t, []string{"gs://bucket/jobs/j1/c1/video.mp4"}, frames.calls)
	assert.Equal(t, "gs://bucket/jobs/j1/c1/video.mp4.last.png", gen.requests[1].StartImage)
	assert.Equal(t, omni.TaskImageToVideo, gen.requests[1].Task)

	assert.Equal(t, "gs://bucket/jobs/j1/c2/video.mp4", gen.requests[2].SourceVideo)
	assert.Equal(t, omni.TaskExtend, gen.requests[2].Task)

	assert.Equal(t, "gs://bucket/jobs/j1/c3/video.mp4", got[2].VideoURI)
	assert.Equal(t, "it-three", got[2].InteractionID)
}

func TestRunResumesAfterTheGeneratedCuts(t *testing.T) {
	gen := &fakeGenerator{}
	r, err := New(gen, settings(), WithFrameExtractor(&fakeFrames{}))
	require.NoError(t, err)

	p := plan()
	p[0].VideoURI = "gs://bucket/jobs/j1/c1/video.mp4"
	_, err = r.Run(context.Background(), p, nil)
	require.NoError(t, err)
	require.Len(t, gen.requests, 2, "the generated cut is not billed again")
	assert.Equal(t, "two", gen.requests[0].Prompt)
}

func TestRunStopsAtTheFirstFailureAndKeepsWhatWasPaidFor(t *testing.T) {
	gen := &fakeGenerator{failOn: "two"}
	r, err := New(gen, settings(), WithFrameExtractor(&fakeFrames{}))
	require.NoError(t, err)

	got, err := r.Run(context.Background(), plan(), nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "cut c2")
	assert.True(t, got[0].Generated())
	assert.False(t, got[1].Generated())
	assert.Len(t, gen.requests, 2, "the cut chained to the failure is not attempted")
}

func TestRunStopsWhenTheObserverFails(t *testing.T) {
	gen := &fakeGenerator{}
	r, err := New(gen, settings(), WithFrameExtractor(&fakeFrames{}))
	require.NoError(t, err)

	_, err = r.Run(context.Background(), plan(), func(context.Context, []cut.Cut, int) error {
		return errors.New("save failed")
	})
	require.ErrorContains(t, err, "save failed")
	assert.Len(t, gen.requests, 1, "nothing more is billed once the plan cannot be recorded")
}

func TestRunRefusesLastFrameChainsWithoutAnExtractorBeforeBilling(t *testing.T) {
	gen := &fakeGenerator{}
	r, err := New(gen, settings())
	require.NoError(t, err)

	_, err = r.Run(context.Background(), plan(), nil)
	require.ErrorIs(t, err, ErrNoFrameExtractor)
	assert.Empty(t, gen.requests)
}

func TestRunRefusesABadOutputBeforeBilling(t *testing.T) {
	gen := &fakeGenerator{}
	s := settings()
	s.OutputURI = func(c cut.Cut) string {
		if c.ID == "c3" {
			return "https://example.com/"
		}
		return "gs://bucket/" + c.ID + "/"
	}
	r, err := New(gen, s, WithFrameExtractor(&fakeFrames{}))
	require.NoError(t, err)

	_, err = r.Run(context.Background(), plan(), nil)
	require.ErrorIs(t, err, ErrInvalidOutput)
	assert.Contains(t, err.Error(), "cut c3")
	assert.Empty(t, gen.requests, "the cuts before the bad one are not billed")
}

func TestRunDoesNotModifyTheInput(t *testing.T) {
	r, err := New(&fakeGenerator{}, settings(), WithFrameExtractor(&fakeFrames{}))
	require.NoError(t, err)

	p := plan()
	_, err = r.Run(context.Background(), p, nil)
	require.NoError(t, err)
	assert.False(t, p[0].Generated())
}

func TestRunRejectsAnInvalidPlan(t *testing.T) {
	r, err := New(&fakeGenerator{}, settings())
	require.NoError(t, err)
	_, err = r.Run(context.Background(), nil, nil)
	require.ErrorIs(t, err, cut.ErrInvalid)
}

func TestNewRequiresItsSettings(t *testing.T) {
	tests := map[string]func(*Settings){
		"no model":        func(s *Settings) { s.Model = "" },
		"no aspect ratio": func(s *Settings) { s.AspectRatio = "" },
		"no output":       func(s *Settings) { s.OutputURI = nil },
	}
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			s := settings()
			mutate(&s)
			_, err := New(&fakeGenerator{}, s)
			require.Error(t, err)
		})
	}
	_, err := New(nil, settings())
	require.Error(t, err)
}
