# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## What this is

A Go library that generates video with Gemini Omni on Vertex AI, as a plan of short cuts run in order. `README.md` says what it takes on and what it does not; this file says why the boundaries are where they are. Status: in development (v0.x). The request shape was checked against the live API on 2026-12-06 (one text_to_video and one extend, 720p, 5 s each); what that run showed is under "Observed on the live API".

## Commands

```bash
go build ./...
go test -race ./...
go vet ./...
gofmt -l .
golangci-lint run
govulncheck ./...
```

CI is `.github/workflows/ci.yml`, which calls the shared Go workflow.

## Architecture

Three packages, one-way: `cut` ← `omni` ← `runner`. `cut` depends on nothing in-repo so a caller can store a plan as JSON without importing the client.

- **`omni` talks to genai's Interactions API directly** (`interactionsAPI`: `Create` + `Get`), not through genai-kit. genai-kit's Interactions generator returns as soon as `Create` does and maps only text, image and audio; a video is a background interaction that has to be polled, and its output is a `gs://` object rather than bytes. Video was moved out of genai-kit on purpose (genai-kit: text, music, image; this module: video), so the polling and the video response format stay here. The retry policy (`Config.retryConfig`) mirrors genai-kit's `interactionRetryConfig` so both libraries back off the same way; if it changes there, change it here.
- **The video never passes through the process.** `Request.build` always asks for `delivery: uri` with `gcs_uri`, and `Result` carries the URI only. A worker generating several cuts would otherwise hold each video in memory, and reference images are already passed as `gs://` the same way.
- **The task is chosen in `Request.ResolvedTask`, not left to the model.** With a start image and references in the same input, the model could read the start image as a style reference. An explicit `Task` wins; otherwise extend > image_to_video > reference_to_video > text_to_video.
- **No model ID, location or resolution defaults.** Model IDs age on Google's schedule; a default would keep an old one in use unnoticed (the same rule as genai-kit). Location is required because Omni is served from `global`, unlike the regional models a caller usually configures.
- **`runner` stores nothing and stops at the first failure.** A later cut may chain to the failed one, and the observer is where the caller saves; an observer error stops the run so nothing more is billed for a plan that could not be recorded. Resume is "skip cuts with a `VideoURI`" — there is no force flag; clearing `VideoURI` is how a caller asks for a regeneration.
- **Last-frame chaining is an interface (`runner.FrameExtractor`).** Extracting a frame means reading the video and writing an image, which is storage work; the library stays storage-free. `Run` checks for an extractor before the first generation so a plan cannot fail halfway for a missing dependency.
- **Keyframes are not generated here.** A cut takes a `StartImage` (`gs://`) made elsewhere; still-image generation belongs to the image libraries.
- **No Veo-era constraints.** The fixed durations and chain caps of the earlier Veo orchestrator do not apply to Omni and were not carried over. Duration validation is "positive" until the live API's limits are known.

## Observed on the live API (2026-12-06, `gemini-omni-1.2-flash`, location `global`)

- **`gcs_uri` is a prefix.** The model names the object (`<prefix><number>.mp4`) and reports it in `output_video.uri`, so a caller must take the URI from `Result`, never build it.
- **Output is H.264 1280×720 at 24 fps with an AAC stereo track** (48 kHz, ambient sound around -38 dB mean). There is no switch for the audio; a caller that lays its own music under the cuts strips it.
- **`duration: "5s"` is accepted** and the video ran 5.03 s. Other values are untried.
- **Extend refuses an aspect ratio** (`invalid_request: Aspect ratio cannot be set in response format for extend task`), so `Request.build` leaves it out for `TaskExtend`; resolution and duration were accepted.
- **Extend returns the whole video**: a 5 s source extended by 5 s came back as 10.03 s, the first half the source re-encoded (SSIM 0.97 mid-way, 0.90 at the seam against the original). An extend cut therefore replaces the previous cut in an edit; concatenating the two would play the first part twice.
- **Time**: text_to_video 5 s took 2 min 10 s, extend 5 s took 1 min. `DefaultPollInterval` (10 s) is fine at that scale.
- Still untried: `image_to_video`, `reference_to_video`, durations other than 5 s, 9:16, resolutions other than 720p.

## Conventions

English for code, comments, errors and tests; `README.ja.md` is the Japanese copy of `README.md`, changed in the same commit. This repository is public: no private repository names, project IDs or production know-how (prompt rules, references) — those live with the caller.
