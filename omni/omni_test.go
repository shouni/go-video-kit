package omni

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	ia "google.golang.org/genai/interactions/models/interactions"
	"google.golang.org/genai/interactions/models/operations"
)

type fakeAPI struct {
	created []ia.CreateModelInteraction
	start   *ia.Interaction
	polls   []*ia.Interaction
	gets    int
	err     error
}

func (f *fakeAPI) Create(_ context.Context, req operations.CreateInteractionRequest, _ ...operations.Option) (*operations.CreateInteractionResponse, error) {
	if f.err != nil {
		return nil, f.err
	}
	if req.Body.CreateModelInteraction != nil {
		f.created = append(f.created, *req.Body.CreateModelInteraction)
	}
	return &operations.CreateInteractionResponse{Interaction: f.start}, nil
}

func (f *fakeAPI) Get(_ context.Context, _ operations.GetInteractionByIDRequest, _ ...operations.Option) (*operations.GetInteractionByIDResponse, error) {
	it := f.polls[f.gets]
	f.gets++
	return &operations.GetInteractionByIDResponse{Interaction: it}, nil
}

func newTestClient(api interactionsAPI) *Client {
	c := newClient(api, Config{ProjectID: "p", Location: "global"})
	c.sleep = func(ctx context.Context, _ time.Duration) error { return ctx.Err() }
	return c
}

func baseRequest() Request {
	return Request{
		Model:           "gemini-omni-1.2-flash",
		Prompt:          "a city at night",
		DurationSeconds: 5,
		AspectRatio:     Landscape,
		OutputURI:       "gs://bucket/jobs/j1/c1/",
	}
}

func completed(id, uri string) *ia.Interaction {
	return &ia.Interaction{
		ID:          new(id),
		Status:      ia.InteractionStatusCompleted,
		OutputVideo: &ia.VideoContent{URI: new(uri), MimeType: new(ia.VideoContentMimeTypeVideoMp4)},
	}
}

func TestGeneratePollsUntilTheVideoIsWritten(t *testing.T) {
	api := &fakeAPI{
		start: &ia.Interaction{ID: new("it-1"), Status: ia.InteractionStatusQueued},
		polls: []*ia.Interaction{
			{ID: new("it-1"), Status: ia.InteractionStatusInProgress},
			completed("it-1", "gs://bucket/jobs/j1/c1/video.mp4"),
		},
	}
	res, err := newTestClient(api).Generate(context.Background(), baseRequest())
	require.NoError(t, err)
	assert.Equal(t, "gs://bucket/jobs/j1/c1/video.mp4", res.VideoURI)
	assert.Equal(t, "video/mp4", res.MIMEType)
	assert.Equal(t, "it-1", res.InteractionID)
	assert.Equal(t, 2, api.gets)
}

func TestGenerateReadsTheVideoFromTheSteps(t *testing.T) {
	it := &ia.Interaction{
		ID:     new("it-2"),
		Status: ia.InteractionStatusCompleted,
		Steps: []ia.Step{{ModelOutputStep: &ia.ModelOutputStep{Content: []ia.Content{
			ia.NewContent(ia.VideoContent{URI: new("gs://bucket/out.mp4")}),
		}}}},
	}
	res, err := newTestClient(&fakeAPI{start: it}).Generate(context.Background(), baseRequest())
	require.NoError(t, err)
	assert.Equal(t, "gs://bucket/out.mp4", res.VideoURI)
}

func TestGenerateReportsAFailedGeneration(t *testing.T) {
	failed := &ia.Interaction{
		ID:     new("it-3"),
		Status: ia.InteractionStatusFailed,
		Errors: []ia.Error{{Message: new("blocked by safety filter")}},
	}
	_, err := newTestClient(&fakeAPI{start: failed}).Generate(context.Background(), baseRequest())
	require.ErrorIs(t, err, ErrNotCompleted)
	assert.Contains(t, err.Error(), "blocked by safety filter")
}

func TestGenerateRejectsACompletedGenerationWithoutVideo(t *testing.T) {
	it := &ia.Interaction{ID: new("it-4"), Status: ia.InteractionStatusCompleted}
	_, err := newTestClient(&fakeAPI{start: it}).Generate(context.Background(), baseRequest())
	require.ErrorIs(t, err, ErrNoVideo)
}

func TestGenerateStopsWaitingWhenTheContextEnds(t *testing.T) {
	api := &fakeAPI{start: &ia.Interaction{ID: new("it-5"), Status: ia.InteractionStatusInProgress}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := newTestClient(api).Generate(ctx, baseRequest())
	require.ErrorIs(t, err, context.Canceled)
	assert.Zero(t, api.gets)
}

func TestGenerateSendsNothingForAnInvalidRequest(t *testing.T) {
	api := &fakeAPI{err: errors.New("must not be called")}
	req := baseRequest()
	req.OutputURI = ""
	_, err := newTestClient(api).Generate(context.Background(), req)
	require.ErrorIs(t, err, ErrInvalidRequest)
	assert.Empty(t, api.created)
}

func TestRequestBodyRunsInTheBackgroundAndWritesToCloudStorage(t *testing.T) {
	req := baseRequest()
	req.Resolution = Resolution720p
	req.StartImage = "gs://bucket/keyframe.jpg"
	req.References = []string{"gs://bucket/character.png"}
	req.Seed = new(42)

	body, err := req.build()
	require.NoError(t, err)
	raw, err := json.Marshal(body)
	require.NoError(t, err)

	var got map[string]any
	require.NoError(t, json.Unmarshal(raw, &got))
	assert.Equal(t, "gemini-omni-1.2-flash", got["model"])
	assert.Equal(t, true, got["background"])

	format := got["response_format"].(map[string]any)
	assert.Equal(t, "video", format["type"])
	assert.Equal(t, "5s", format["duration"])
	assert.Equal(t, "16:9", format["aspect_ratio"])
	assert.Equal(t, "720p", format["resolution"])
	assert.Equal(t, "uri", format["delivery"])
	assert.Equal(t, "gs://bucket/jobs/j1/c1/", format["gcs_uri"])

	genConfig := got["generation_config"].(map[string]any)
	assert.Equal(t, "image_to_video", genConfig["video_config"].(map[string]any)["task"])
	assert.EqualValues(t, 42, genConfig["seed"])

	input := got["input"].([]any)
	require.Len(t, input, 3, "prompt, start image, reference")
	assert.Equal(t, "image/jpeg", input[1].(map[string]any)["mime_type"])
	assert.Equal(t, "image/png", input[2].(map[string]any)["mime_type"])
}

func TestExtendLeavesTheAspectRatioToTheSource(t *testing.T) {
	req := baseRequest()
	req.SourceVideo = "gs://bucket/prev.mp4"
	body, err := req.build()
	require.NoError(t, err)
	raw, err := json.Marshal(body)
	require.NoError(t, err)

	var got map[string]any
	require.NoError(t, json.Unmarshal(raw, &got))
	format := got["response_format"].(map[string]any)
	assert.NotContains(t, format, "aspect_ratio", "the API refuses an aspect ratio on extend")
	assert.Equal(t, "extend", got["generation_config"].(map[string]any)["video_config"].(map[string]any)["task"])

	req.AspectRatio = ""
	_, err = req.build()
	require.NoError(t, err, "an extend request needs no aspect ratio")
}

func TestResolvedTaskFollowsTheInputs(t *testing.T) {
	req := baseRequest()
	assert.Equal(t, TaskTextToVideo, req.ResolvedTask())
	req.References = []string{"gs://bucket/ref.png"}
	assert.Equal(t, TaskReferenceToVideo, req.ResolvedTask())
	req.StartImage = "gs://bucket/start.png"
	assert.Equal(t, TaskImageToVideo, req.ResolvedTask())
	req.SourceVideo = "gs://bucket/prev.mp4"
	assert.Equal(t, TaskExtend, req.ResolvedTask())
	req.Task = TaskReferenceToVideo
	assert.Equal(t, TaskReferenceToVideo, req.ResolvedTask(), "an explicit task wins")
}

func TestRequestValidation(t *testing.T) {
	tests := map[string]func(*Request){
		"no model":          func(r *Request) { r.Model = "" },
		"no prompt":         func(r *Request) { r.Prompt = " " },
		"no duration":       func(r *Request) { r.DurationSeconds = 0 },
		"square":            func(r *Request) { r.AspectRatio = "1:1" },
		"no aspect ratio":   func(r *Request) { r.AspectRatio = "" },
		"bad resolution":    func(r *Request) { r.Resolution = "480p" },
		"https output":      func(r *Request) { r.OutputURI = "https://example.com/" },
		"extend no source":  func(r *Request) { r.Task = TaskExtend },
		"image no start":    func(r *Request) { r.Task = TaskImageToVideo },
		"unknown task":      func(r *Request) { r.Task = "upscale" },
		"https source":      func(r *Request) { r.SourceVideo = "https://example.com/a.mp4" },
		"https reference":   func(r *Request) { r.References = []string{"https://example.com/a.png"} },
		"https start image": func(r *Request) { r.StartImage = "https://example.com/a.png" },
	}
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			req := baseRequest()
			mutate(&req)
			_, err := req.build()
			require.ErrorIs(t, err, ErrInvalidRequest)
		})
	}
}

func TestConfigValidation(t *testing.T) {
	_, err := New(context.Background(), Config{Location: "global"})
	require.ErrorIs(t, err, ErrInvalidConfig)
	_, err = New(context.Background(), Config{ProjectID: "p"})
	require.ErrorIs(t, err, ErrInvalidConfig)
}

func TestRetryConfigCanBeTurnedOff(t *testing.T) {
	assert.Equal(t, "none", Config{DisableRetry: true}.retryConfig().Strategy)
	assert.Equal(t, DefaultMaxRetries, *Config{}.retryConfig().MaxRetries)
}
