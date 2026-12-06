# 🎬 Go Video Kit

[![Status](https://img.shields.io/badge/Status-In%20Development-orange)](#)
[![Language](https://img.shields.io/badge/Language-Go-blue)](https://go.dev/)
[![Go Version](https://img.shields.io/github/go-mod/go-version/shouni/go-video-kit)](https://go.dev/)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](https://opensource.org/licenses/MIT)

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

## 🚦 Usage

Not released yet. The first call goes here when the Omni client lands.

---

## 🤝 Dependencies

- [genai-kit](https://github.com/shouni/genai-kit) - the Vertex AI client the Omni calls go through

---

## 📜 License

This project is released under the [MIT License](https://opensource.org/licenses/MIT).
