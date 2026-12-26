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
	"net/http"
	"strings"
	"time"

	"google.golang.org/genai"
	"google.golang.org/genai/interactions/models/apierrors"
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
	// MaxRetries is the number of resends of one HTTP call. Zero means DefaultMaxRetries.
	// A status check is resent on any transient failure. The call that starts a generation is
	// resent only when it was refused for rate (429): after any other failure, a timeout or a 5xx
	// included, the generation may have started, and a resend could bill a second one.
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

// withDefaults returns c with the zero retry and polling fields filled in.
func (c Config) withDefaults() Config {
	switch {
	case c.DisableRetry:
		c.MaxRetries = 0
	case c.MaxRetries == 0:
		c.MaxRetries = DefaultMaxRetries
	}
	c.PollInterval = orDefault(c.PollInterval, DefaultPollInterval)
	c.InitialDelay = orDefault(c.InitialDelay, DefaultInitialDelay)
	c.MaxDelay = orDefault(c.MaxDelay, DefaultMaxDelay)
	return c
}

// pollRetries is the SDK's retry policy for a status check.
func (c Config) pollRetries() retry.Config {
	if c.MaxRetries == 0 {
		return retry.Config{Strategy: "none"}
	}
	return retry.Config{
		Strategy: "attempt-count-backoff",
		Backoff: &retry.BackoffStrategy{
			InitialInterval: int(c.InitialDelay.Milliseconds()),
			MaxInterval:     int(c.MaxDelay.Milliseconds()),
			Exponent:        2,
		},
		RetryConnectionErrors: true,
		MaxRetries:            new(int(c.MaxRetries)),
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
	api interactionsAPI
	cfg Config // with its defaults filled in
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
	return &Client{api: api, cfg: cfg.withDefaults()}
}

func sleep(ctx context.Context, d time.Duration) error {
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

	resp, err := c.start(ctx, body)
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
		if err := sleep(ctx, c.cfg.PollInterval); err != nil {
			return nil, fmt.Errorf("omni: waiting for interaction %s: %w", id, err)
		}
		got, err := c.api.Get(ctx, operations.GetInteractionByIDRequest{ID: id},
			operations.WithRetries(c.cfg.pollRetries()))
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

// start sends the generation, resending it only on a 429 (see Config.MaxRetries). The SDK's own
// retries are turned off because they also resend on timeouts and 5xx.
func (c *Client) start(ctx context.Context, body ia.CreateModelInteraction) (*operations.CreateInteractionResponse, error) {
	req := operations.CreateInteractionRequest{Body: operations.NewCreateInteractionRequestBody(body)}
	delay := min(c.cfg.InitialDelay, c.cfg.MaxDelay)
	for attempt := uint(0); ; attempt++ {
		resp, err := c.api.Create(ctx, req, operations.WithRetries(retry.Config{Strategy: "none"}))
		if err == nil || attempt >= c.cfg.MaxRetries || !rateLimited(err) {
			return resp, err
		}
		if sleepErr := sleep(ctx, delay); sleepErr != nil {
			return nil, fmt.Errorf("%w (last failure: %w)", sleepErr, err)
		}
		delay = min(delay*2, c.cfg.MaxDelay)
	}
}

// rateLimited reports whether the API refused the call with 429. The SDK returns a different error
// type depending on whether the body was the JSON it expected.
func rateLimited(err error) bool {
	if e, ok := errors.AsType[*apierrors.CreateInteractionClientError](err); ok {
		return e.HTTPMeta.Response != nil && e.HTTPMeta.Response.StatusCode == http.StatusTooManyRequests
	}
	if e, ok := errors.AsType[*apierrors.ResponseValidationError](err); ok {
		return e.StatusCode == http.StatusTooManyRequests
	}
	if e, ok := errors.AsType[*apierrors.APIError](err); ok {
		return e.StatusCode == http.StatusTooManyRequests
	}
	return false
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
