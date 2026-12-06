# 🎬 Go Video Kit

[![CI](https://github.com/shouni/go-video-kit/actions/workflows/ci.yml/badge.svg)](https://github.com/shouni/go-video-kit/actions/workflows/ci.yml)
[![Status](https://img.shields.io/badge/Status-In%20Development-orange)](#)
[![Language](https://img.shields.io/badge/Language-Go-blue)](https://go.dev/)
[![Go Version](https://img.shields.io/github/go-mod/go-version/shouni/go-video-kit)](https://go.dev/)
[![GitHub tag (latest by date)](https://img.shields.io/github/v/tag/shouni/go-video-kit)](https://github.com/shouni/go-video-kit/tags)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](https://opensource.org/licenses/MIT)
[![Go Reference](https://pkg.go.dev/badge/github.com/shouni/go-video-kit.svg)](https://pkg.go.dev/github.com/shouni/go-video-kit)

English | [日本語](README.ja.md)

## 🚀 About - generates a video as a chain of short cuts on Vertex AI. It writes no prompts and stores nothing

**Go Video Kit** is a Go library that generates video with Google's Gemini Omni models on
**Vertex AI**. A video is built as a sequence of short cuts: each cut is generated from a prompt and
optional reference images, and the next cut can start from the last frame of the previous one.

It takes on:

* **The Omni client** - one cut from a prompt, reference images and a duration, on Vertex AI
  (authentication is Application Default Credentials).
* **The cut runner** - runs a list of cuts in order and reports each result as it finishes, so a
  failed cut can be regenerated without redoing the others.
* **Last-frame chaining** - hands the last frame of one cut to the next as its starting image.
* **Reference images** - characters and style references passed as `gs://` URIs.

It does not take on:

* **What to ask for.** Prompts, shot lists and production rules belong to the caller; the library
  carries no prompt text.
* **Where results go.** Storage, naming and job state are the caller's.
* **Audio and editing.** Music, mixing, subtitles and the final edit are outside its scope.
* **Model choice.** The model ID is passed by the caller; there is no built-in default.

---

## 📦 Package Structure

* `cut` - the plan: a list of cuts, how each one chains to the previous, and validation.
* `omni` - one cut on Vertex AI: started in the background, polled until it ends, written by the
  model straight to the caller's `gs://` prefix (no video bytes pass through the process).
* `runner` - runs a plan in order, resolving chains, and reports each finished cut.

---

## 🚦 Usage

```go
client, err := omni.New(ctx, omni.Config{ProjectID: "my-project", Location: "global"})
r, err := runner.New(client, runner.Settings{
    Model:       "gemini-omni-1.2-flash",
    AspectRatio: omni.Landscape,
    OutputURI:   func(c cut.Cut) string { return "gs://my-bucket/jobs/job-1/" + c.ID + "/" },
})
plan, err = r.Run(ctx, plan, func(ctx context.Context, cuts []cut.Cut, i int) error {
    return save(ctx, cuts) // a cut with a VideoURI is skipped on the next run
})
```

* **A timeout does not cancel the generation.** When `ctx` ends, `Generate` stops waiting, but the
  model may still finish and bill the cut. Bound `ctx` generously instead of retrying on a timeout.
* **`cut.ChainLastFrame` needs a `runner.FrameExtractor`.** Reading the video and writing the frame
  are storage work, so the implementation is the caller's; `Run` refuses such a plan before
  billing anything if none is set.

---

## 🤝 Dependencies

- [google.golang.org/genai](https://pkg.go.dev/google.golang.org/genai) - Google's official SDK (the Interactions API on Vertex AI)

---

## 📜 License

This project is released under the [MIT License](https://opensource.org/licenses/MIT).
