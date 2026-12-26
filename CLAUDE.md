# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## What this is

A Go library that generates video with Gemini Omni on Vertex AI, as a plan of short cuts run in order. `README.md` says what it takes on and what it does not; this file says why the boundaries are where they are. Status: in development (v0.x).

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

- **`omni` talks to genai's Interactions API directly** (`interactionsAPI`: `Create` + `Get`), not through genai-kit. genai-kit's Interactions generator returns as soon as `Create` does and maps only text, image and audio; a video is a background interaction that has to be polled, and its output is a `gs://` object rather than bytes. Video was moved out of genai-kit on purpose (genai-kit: text, music, image; this module: video), so the polling and the video response format stay here.
- **The start of a generation is resent only on 429 (`Client.start`).** The SDK's retry policy also resends a `Create` on 408, 409, 5xx and network timeouts, where the generation may already have started, and each resend could bill another video. So the SDK's retries are off for `Create`, on for the status checks. This is a deliberate difference from genai-kit's retry policy. A guard around `Generate` (genai-kit's `callguard`) cannot do this job: the resends happen inside one call.
- **The video never passes through the process.** `Request.build` always asks for `delivery: uri` with `gcs_uri`, and `Result` carries the URI only. A worker generating several cuts would otherwise hold each video in memory, and reference images are already passed as `gs://` the same way.
- **The task is chosen in `Request.ResolvedTask`, not left to the model.** With a start image and references in the same input, the model could read the start image as a style reference.
- **No model ID, location or resolution defaults.** Model IDs age on Google's schedule; a default would keep an old one in use unnoticed (the same rule as genai-kit). Location is required because Omni is served from `global`, unlike the regional models a caller usually configures.
- **`runner` stores nothing and stops at the first failure.** A later cut may chain to the failed one, and nothing more may be billed for a plan the observer could not record. There is no force flag: clearing `VideoURI` is how a caller asks for a regeneration.
- **Whatever can be refused is refused before the first generation.** `Run` checks the whole plan, the frame extractor and every output prefix up front, so a mistake in a later cut does not cost the earlier ones. A new check belongs there, not in the loop.
- **Last-frame chaining is an interface (`runner.FrameExtractor`).** Extracting a frame means reading the video and writing an image, which is storage work; the library stays storage-free.
- **Keyframes are not generated here.** A cut takes a `StartImage` (`gs://`) made elsewhere; still-image generation belongs to the image libraries.
- **No Veo-era constraints.** The fixed durations and chain caps of the earlier Veo orchestrator do not apply to Omni and were not carried over. Duration validation is only "positive", because the live API's limits are not known.

## Observed on the live API (`gemini-omni-1.2-flash`, location `global`, 2026-12-06 to 2026-12-26)

- **`gcs_uri` is a prefix.** The model names the object (`<prefix><number>.mp4`) and reports it in `output_video.uri`, so a caller must take the URI from `Result`, never build it.
- **Output is H.264 at 24 fps, 1280×720 or 1920×1080 as asked, with an AAC stereo track** (48 kHz, ambient sound around -38 dB mean). There is no switch for the audio; a caller that lays its own music under the cuts strips it.
- **Durations of 5, 6, 7 and 8 s are accepted.** A 5 s request ran 5.03 s.
- **Extend refuses an aspect ratio** (`invalid_request: Aspect ratio cannot be set in response format for extend task`), so `Request.build` leaves it out for `TaskExtend`; resolution and duration were accepted.
- **Extend returns the whole video**: a 5 s source extended by 5 s came back as 10.03 s, the first half the source re-encoded (SSIM 0.97 mid-way, 0.90 at the seam against the original). An extend cut therefore replaces the previous cut in an edit; concatenating the two would play the first part twice.
- **Time**: about 1 to 2 minutes a cut (5 s at 720p took 2 min 10 s, its extend 1 min; four cuts of 5 to 7 s at 1080p took 4 min 30 s in a row). `DefaultPollInterval` (10 s) is fine at that scale.
- All four tasks have run. Still untried: 9:16, 360p, 4K, and durations outside 5 to 8 s.

## Conventions

English for code, comments, errors and tests; `README.ja.md` is the Japanese copy of `README.md`, changed in the same commit. This repository is public: no private repository names, project IDs or production know-how (prompt rules, references) — those live with the caller.
