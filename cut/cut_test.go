package cut

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func validCut(id string) Cut {
	return Cut{ID: id, Prompt: "a city at night", DurationSeconds: 5}
}

func TestValidateRejectsBrokenCuts(t *testing.T) {
	tests := map[string]func(*Cut){
		"empty id":            func(c *Cut) { c.ID = " " },
		"empty prompt":        func(c *Cut) { c.Prompt = "" },
		"zero duration":       func(c *Cut) { c.DurationSeconds = 0 },
		"unknown chain":       func(c *Cut) { c.Chain = "morph" },
		"https start image":   func(c *Cut) { c.StartImage = "https://example.com/a.png" },
		"reference no object": func(c *Cut) { c.References = []string{"gs://bucket"} },
	}
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			c := validCut("c1")
			mutate(&c)
			require.ErrorIs(t, c.Validate(), ErrInvalid)
		})
	}
}

func TestValidatePlanChecksOrderRules(t *testing.T) {
	first := validCut("c1")
	first.Chain = ChainLastFrame
	require.ErrorIs(t, ValidatePlan([]Cut{first}), ErrInvalid, "the first cut cannot chain")

	require.ErrorIs(t, ValidatePlan([]Cut{validCut("c1"), validCut("c1")}), ErrInvalid, "duplicate id")
	require.ErrorIs(t, ValidatePlan(nil), ErrInvalid, "empty plan")

	second := validCut("c2")
	second.Chain = ChainExtend
	require.NoError(t, ValidatePlan([]Cut{validCut("c1"), second}))
}

func TestPendingSecondsCountsOnlyCutsWithoutVideo(t *testing.T) {
	done := validCut("c1")
	done.VideoURI = "gs://bucket/c1.mp4"
	plan := []Cut{done, validCut("c2"), validCut("c3")}
	assert.Equal(t, 15, TotalSeconds(plan))
	assert.Equal(t, 10, PendingSeconds(plan))
}

func TestIsGCSURI(t *testing.T) {
	assert.True(t, IsGCSURI("gs://bucket/object.png"))
	assert.False(t, IsGCSURI("gs://bucket/"))
	assert.False(t, IsGCSURI("gs:///object"))
	assert.False(t, IsGCSURI("s3://bucket/object"))
}
