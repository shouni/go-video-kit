// Package omni generates one video cut with Gemini Omni through the Interactions API on Vertex AI.
//
// A generation is started in the background and polled until it ends, and the video is written by
// the model straight to the caller's gs:// prefix: no video bytes pass through this process.
// Authentication is Application Default Credentials.
package omni

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"google.golang.org/genai"
	ia "google.golang.org/genai/interactions/models/interactions"
	"google.golang.org/genai/interactions/models/operations"
	"google.golang.org/genai/interactions/retry"
)

// Default values used when the matching Config field is zero.
const (
	DefaultPollInterval = 10 * time.Second
	DefaultMaxRetries   = 3
	DefaultInitialDelay = time.Second
	DefaultMaxDelay     = 30 * time.Second
)

var (
	// ErrInvalidConfig is returned by New for a Config it cannot use.
	ErrInvalidConfig = errors.New("omni: invalid config")
	// ErrInvalidRequest is returned by Generate before anything is sent (nothing is billed).
	ErrInvalidRequest = errors.New("omni: invalid request")
	// ErrNotCompleted is returned when the generation ended in a state other than completed.
	// The message carries the status and the model's error details.
	ErrNotCompleted = errors.New("omni: generation did not complete")
	// ErrNoVideo is returned when a completed generation returned no video URI.
	ErrNoVideo = errors.New("omni: no video in the response")
)

// Config configures a Client.
type Config struct {
	// ProjectID is the Google Cloud project. Required.
	ProjectID string
	// Location is the Vertex AI location. Required; Omni is served from "global".
	Location string
	// PollInterval is the wait between status checks. Zero means DefaultPollInterval.
	PollInterval time.Duration
	// MaxRetries is the number of resends of one HTTP call on a retryable failure.
	// Zero means DefaultMaxRetries. A retry never starts a second generation: Create is not retried
	// after the server accepted it, because a retry happens only on a failed call.
	MaxRetries uint
	// DisableRetry turns retries off.
	DisableRetry bool
	// InitialDelay and MaxDelay bound the backoff between retries. Zero means the defaults.
	InitialDelay time.Duration
	MaxDelay     time.Duration
}

func (c Config) validate() error {
	switch {
	case c.ProjectID == "":
		return fmt.Errorf("%w: ProjectID is empty", ErrInvalidConfig)
	case c.Location == "":
		return fmt.Errorf("%w: Location is empty", ErrInvalidConfig)
	case c.PollInterval < 0:
		return fmt.Errorf("%w: PollInterval is negative", ErrInvalidConfig)
	}
	return nil
}

func (c Config) retryConfig() *retry.Config {
	if c.DisableRetry {
		return &retry.Config{Strategy: "none"}
	}
	maxRetries := c.MaxRetries
	if maxRetries == 0 {
		maxRetries = DefaultMaxRetries
	}
	return &retry.Config{
		Strategy: "attempt-count-backoff",
		Backoff: &retry.BackoffStrategy{
			InitialInterval: int(orDefault(c.InitialDelay, DefaultInitialDelay).Milliseconds()),
			MaxInterval:     int(orDefault(c.MaxDelay, DefaultMaxDelay).Milliseconds()),
			Exponent:        2,
		},
		RetryConnectionErrors: true,
		MaxRetries:            new(int(maxRetries)),
	}
}

func orDefault(v, def time.Duration) time.Duration {
	if v > 0 {
		return v
	}
	return def
}

// interactionsAPI is the part of genai's *interactions.Interactions the client uses.
type interactionsAPI interface {
	Create(ctx context.Context, request operations.CreateInteractionRequest, opts ...operations.Option) (*operations.CreateInteractionResponse, error)
	Get(ctx context.Context, request operations.GetInteractionByIDRequest, opts ...operations.Option) (*operations.GetInteractionByIDResponse, error)
}

// Client generates cuts. It is safe for concurrent use.
type Client struct {
	api          interactionsAPI
	retries      *retry.Config
	pollInterval time.Duration
	sleep        func(context.Context, time.Duration) error
}

// New creates a Client on Vertex AI.
func New(ctx context.Context, cfg Config) (*Client, error) {
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	client, err := genai.NewClient(ctx, &genai.ClientConfig{
		Backend:  genai.BackendVertexAI,
		Project:  cfg.ProjectID,
		Location: cfg.Location,
	})
	if err != nil {
		return nil, fmt.Errorf("omni: failed to create client: %w", err)
	}
	return newClient(client.Interactions, cfg), nil
}

func newClient(api interactionsAPI, cfg Config) *Client {
	return &Client{
		api:          api,
		retries:      cfg.retryConfig(),
		pollInterval: orDefault(cfg.PollInterval, DefaultPollInterval),
		sleep:        sleepContext,
	}
}

func sleepContext(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// Result is a finished cut.
type Result struct {
	// VideoURI is the gs:// URI the model wrote the video to.
	VideoURI string
	// MIMEType is the video's MIME type as the model reported it (may be empty).
	MIMEType string
	// InteractionID identifies the generation on the model side.
	InteractionID string
}

// Generate generates one cut and waits for it to finish. The wait ends when ctx does; the
// generation may still finish on the model side and be billed, which is why a caller should bound
// ctx generously rather than retry on a timeout.
func (c *Client) Generate(ctx context.Context, req Request) (*Result, error) {
	body, err := req.build()
	if err != nil {
		return nil, err
	}

	resp, err := c.api.Create(ctx, operations.CreateInteractionRequest{
		Body: operations.NewCreateInteractionRequestBody(body),
	}, c.callOptions()...)
	if err != nil {
		return nil, fmt.Errorf("omni: model %s: start failed: %w", req.Model, err)
	}
	if resp == nil || resp.Interaction == nil {
		return nil, fmt.Errorf("%w: start returned no interaction", ErrNotCompleted)
	}

	it := resp.Interaction
	for inProgress(it.Status) {
		id := derefString(it.ID)
		if id == "" {
			return nil, fmt.Errorf("%w: interaction in %s has no ID to poll", ErrNotCompleted, it.Status)
		}
		if err := c.sleep(ctx, c.pollInterval); err != nil {
			return nil, fmt.Errorf("omni: waiting for interaction %s: %w", id, err)
		}
		got, err := c.api.Get(ctx, operations.GetInteractionByIDRequest{ID: id}, c.callOptions()...)
		if err != nil {
			return nil, fmt.Errorf("omni: polling interaction %s: %w", id, err)
		}
		if got == nil || got.Interaction == nil {
			return nil, fmt.Errorf("%w: polling interaction %s returned nothing", ErrNotCompleted, id)
		}
		it = got.Interaction
	}
	return resultFrom(it)
}

func (c *Client) callOptions() []operations.Option {
	if c.retries == nil {
		return nil
	}
	return []operations.Option{operations.WithRetries(*c.retries)}
}

// inProgress reports whether the interaction has not ended yet.
func inProgress(s ia.InteractionStatus) bool {
	return s == ia.InteractionStatusQueued || s == ia.InteractionStatusInProgress
}

// resultFrom takes the video out of a finished interaction.
func resultFrom(it *ia.Interaction) (*Result, error) {
	id := derefString(it.ID)
	if it.Status != ia.InteractionStatusCompleted {
		return nil, statusError(it)
	}

	video := it.OutputVideo
	if video == nil {
		for _, step := range it.Steps {
			if step.ModelOutputStep == nil {
				continue
			}
			for _, content := range step.ModelOutputStep.Content {
				if content.VideoContent != nil {
					video = content.VideoContent
				}
			}
		}
	}
	if video == nil || derefString(video.URI) == "" {
		return nil, fmt.Errorf("%w (interaction %s)", ErrNoVideo, id)
	}
	result := &Result{VideoURI: *video.URI, InteractionID: id}
	if video.MimeType != nil {
		result.MIMEType = string(*video.MimeType)
	}
	return result, nil
}

func statusError(it *ia.Interaction) error {
	var details []string
	for _, e := range it.Errors {
		if msg := derefString(e.Message); msg != "" {
			details = append(details, msg)
		}
	}
	msg := fmt.Sprintf("status %s (interaction %s)", it.Status, derefString(it.ID))
	if len(details) > 0 {
		msg += ": " + strings.Join(details, "; ")
	}
	return fmt.Errorf("%w: %s", ErrNotCompleted, msg)
}

func derefString(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
