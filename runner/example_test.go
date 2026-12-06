package runner_test

import (
	"context"
	"log"

	"github.com/shouni/go-video-kit/cut"
	"github.com/shouni/go-video-kit/omni"
	"github.com/shouni/go-video-kit/runner"
)

// Generate two cuts on Vertex AI, the second continuing the first, saving the plan after each cut.
func Example() {
	ctx := context.Background()
	client, err := omni.New(ctx, omni.Config{ProjectID: "my-project", Location: "global"})
	if err != nil {
		log.Fatal(err)
	}
	r, err := runner.New(client, runner.Settings{
		Model:       "gemini-omni-1.2-flash",
		AspectRatio: omni.Landscape,
		Resolution:  omni.Resolution720p,
		OutputURI:   func(c cut.Cut) string { return "gs://my-bucket/jobs/job-1/" + c.ID + "/" },
	})
	if err != nil {
		log.Fatal(err)
	}

	plan := []cut.Cut{
		{ID: "c1", Prompt: "A quiet street at dawn, slow dolly forward", DurationSeconds: 5},
		{ID: "c2", Prompt: "The camera rises above the rooftops", DurationSeconds: 5, Chain: cut.ChainExtend},
	}
	plan, err = r.Run(ctx, plan, func(_ context.Context, cuts []cut.Cut, _ int) error {
		return nil // save cuts here: a cut with a VideoURI is skipped on the next run
	})
	if err != nil {
		log.Fatal(err)
	}
	log.Println(plan[1].VideoURI)
}
