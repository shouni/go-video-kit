package omni

import (
	"fmt"
	"path"
	"strings"

	"github.com/shouni/go-video-kit/cut"
	ia "google.golang.org/genai/interactions/models/interactions"
)

// AspectRatio is the frame shape of the output.
type AspectRatio string

// The aspect ratios Omni accepts.
const (
	Landscape AspectRatio = "16:9"
	Portrait  AspectRatio = "9:16"
)

// Resolution is the output resolution. Higher resolutions cost more per second.
type Resolution string

// The output resolutions Omni accepts.
const (
	Resolution360p  Resolution = "360p"
	Resolution720p  Resolution = "720p"
	Resolution1080p Resolution = "1080p"
	Resolution4K    Resolution = "4k"
)

// Task is the kind of generation. The zero value lets Request pick it from the inputs
// (see Request.Task).
type Task string

// The generation kinds a cut can be sent as.
const (
	TaskAuto             Task = ""
	TaskTextToVideo      Task = "text_to_video"
	TaskImageToVideo     Task = "image_to_video"
	TaskReferenceToVideo Task = "reference_to_video"
	TaskExtend           Task = "extend"
)

// Request is one cut to generate.
type Request struct {
	// Model is the model ID, such as "gemini-omni-1.2-flash". Required; there is no default.
	Model string
	// Prompt is what the cut shows. Required.
	Prompt string
	// DurationSeconds is the length to ask for. Required.
	DurationSeconds int
	// AspectRatio is required, except for TaskExtend: the continuation keeps the source video's
	// shape, and the API refuses an aspect ratio on extend.
	AspectRatio AspectRatio
	// Resolution is optional; the model's default (720p) applies when empty.
	Resolution Resolution
	// StartImage is a gs:// image the cut starts from.
	StartImage string
	// References are gs:// images of characters or style.
	References []string
	// SourceVideo is a gs:// video to continue (TaskExtend).
	SourceVideo string
	// Task forces the generation kind. When empty it is picked from the inputs: SourceVideo →
	// extend, StartImage → image_to_video, References → reference_to_video, otherwise text_to_video.
	// Picking it here rather than leaving it to the model keeps a start image from being read as a
	// style reference.
	Task Task
	// Seed makes a generation repeatable when set.
	Seed *int
	// OutputURI is the gs:// prefix the model writes the video under. Required: on Vertex AI the
	// video is delivered to Cloud Storage, never inline.
	OutputURI string
}

// ResolvedTask is the task the request is sent with.
func (r Request) ResolvedTask() Task {
	switch {
	case r.Task != TaskAuto:
		return r.Task
	case r.SourceVideo != "":
		return TaskExtend
	case r.StartImage != "":
		return TaskImageToVideo
	case len(r.References) > 0:
		return TaskReferenceToVideo
	default:
		return TaskTextToVideo
	}
}

func (r Request) validate() error {
	switch {
	case r.Model == "":
		return fmt.Errorf("%w: Model is empty", ErrInvalidRequest)
	case strings.TrimSpace(r.Prompt) == "":
		return fmt.Errorf("%w: Prompt is empty", ErrInvalidRequest)
	case r.DurationSeconds <= 0:
		return fmt.Errorf("%w: DurationSeconds is %d", ErrInvalidRequest, r.DurationSeconds)
	case !cut.IsGCSURI(r.OutputURI):
		return fmt.Errorf("%w: OutputURI %q is not a gs:// URI", ErrInvalidRequest, r.OutputURI)
	}
	switch r.AspectRatio {
	case Landscape, Portrait:
	case "":
		if r.ResolvedTask() != TaskExtend {
			return fmt.Errorf("%w: AspectRatio is empty", ErrInvalidRequest)
		}
	default:
		return fmt.Errorf("%w: AspectRatio %q is not 16:9 or 9:16", ErrInvalidRequest, r.AspectRatio)
	}
	switch r.Resolution {
	case "", Resolution360p, Resolution720p, Resolution1080p, Resolution4K:
	default:
		return fmt.Errorf("%w: unknown Resolution %q", ErrInvalidRequest, r.Resolution)
	}
	if r.StartImage != "" && !cut.IsGCSURI(r.StartImage) {
		return fmt.Errorf("%w: StartImage %q is not a gs:// URI", ErrInvalidRequest, r.StartImage)
	}
	for i, ref := range r.References {
		if !cut.IsGCSURI(ref) {
			return fmt.Errorf("%w: References[%d] %q is not a gs:// URI", ErrInvalidRequest, i, ref)
		}
	}
	if r.SourceVideo != "" && !cut.IsGCSURI(r.SourceVideo) {
		return fmt.Errorf("%w: SourceVideo %q is not a gs:// URI", ErrInvalidRequest, r.SourceVideo)
	}

	switch task := r.ResolvedTask(); task {
	case TaskTextToVideo, TaskReferenceToVideo:
	case TaskImageToVideo:
		if r.StartImage == "" {
			return fmt.Errorf("%w: image_to_video needs StartImage", ErrInvalidRequest)
		}
	case TaskExtend:
		if r.SourceVideo == "" {
			return fmt.Errorf("%w: extend needs SourceVideo", ErrInvalidRequest)
		}
	default:
		return fmt.Errorf("%w: unknown Task %q", ErrInvalidRequest, task)
	}
	return nil
}

// build maps the request onto an Interactions body that runs in the background and writes the
// video to OutputURI.
func (r Request) build() (ia.CreateModelInteraction, error) {
	if err := r.validate(); err != nil {
		return ia.CreateModelInteraction{}, err
	}

	contents := []ia.Content{ia.NewContent(ia.TextContent{Text: r.Prompt})}
	if r.StartImage != "" {
		contents = append(contents, imageContent(r.StartImage))
	}
	for _, ref := range r.References {
		contents = append(contents, imageContent(ref))
	}
	if r.SourceVideo != "" {
		contents = append(contents, ia.NewContent(ia.VideoContent{
			URI:      new(r.SourceVideo),
			MimeType: new(ia.VideoContentMimeTypeVideoMp4),
		}))
	}
	input := ia.NewInteractionsInput(contents)

	format := ia.VideoResponseFormat{
		Delivery: new(ia.VideoResponseFormatDeliveryURI),
		Duration: new(fmt.Sprintf("%ds", r.DurationSeconds)),
		GcsURI:   new(r.OutputURI),
	}
	// The API refuses an aspect ratio on extend ("Aspect ratio cannot be set in response format
	// for extend task", 2026-12-06): the continuation keeps the source's shape.
	if r.ResolvedTask() != TaskExtend {
		format.AspectRatio = new(ia.VideoResponseFormatAspectRatio(r.AspectRatio))
	}
	if r.Resolution != "" {
		format.Resolution = new(ia.Resolution(r.Resolution))
	}

	genConfig := &ia.GenerationConfig{
		VideoConfig: &ia.VideoConfig{Task: new(ia.Task(r.ResolvedTask()))},
	}
	if r.Seed != nil {
		genConfig.Seed = new(*r.Seed)
	}

	return ia.CreateModelInteraction{
		Model:            ia.Model(r.Model),
		Input:            &input,
		GenerationConfig: genConfig,
		ResponseFormat:   new(ia.NewCreateModelInteractionResponseFormat(ia.NewResponseFormat(format))),
		Background:       new(true),
	}, nil
}

// imageContent refers to a gs:// image, typed by its extension.
func imageContent(uri string) ia.Content {
	return ia.NewContent(ia.ImageContent{
		URI:      new(uri),
		MimeType: new(ia.ImageContentMimeType(imageMIMEType(uri))),
	})
}

func imageMIMEType(uri string) string {
	switch strings.ToLower(path.Ext(uri)) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".webp":
		return "image/webp"
	default:
		return "image/png"
	}
}
