# 🎬 Go Video Kit

[![CI](https://github.com/shouni/go-video-kit/actions/workflows/ci.yml/badge.svg)](https://github.com/shouni/go-video-kit/actions/workflows/ci.yml)
[![Status](https://img.shields.io/badge/Status-In%20Development-orange)](#)
[![Language](https://img.shields.io/badge/Language-Go-blue)](https://go.dev/)
[![Go Version](https://img.shields.io/github/go-mod/go-version/shouni/go-video-kit)](https://go.dev/)
[![GitHub tag (latest by date)](https://img.shields.io/github/v/tag/shouni/go-video-kit)](https://github.com/shouni/go-video-kit/tags)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](https://opensource.org/licenses/MIT)
[![Go Reference](https://pkg.go.dev/badge/github.com/shouni/go-video-kit.svg)](https://pkg.go.dev/github.com/shouni/go-video-kit)

[English](README.md) | 日本語

## 🚀 概要 (About) - Vertex AI で短いカットをつないで動画を作ります。プロンプトは書かず、保存もしません

**Go Video Kit** は、Google の Gemini Omni モデルを **Vertex AI** で使い、動画を生成する Go
ライブラリです。動画は短いカットの並びとして作ります。各カットはプロンプトと参照画像（任意）から
生成し、次のカットは前のカットの最後のコマから始めることができます。

引き受けるもの:

* **Omni クライアント** - プロンプト、参照画像、長さから 1 カットを Vertex AI で生成します
  （認証は Application Default Credentials）。
* **カットランナー** - カットの一覧を順に実行し、終わったものから結果を返します。失敗したカットだけを
  作り直せます。
* **最後のコマでのつなぎ** - 前のカットの最後のコマを、次のカットの開始画像として渡します。
* **参照画像** - キャラクターや画風の参照を `gs://` の URI で渡します。

引き受けないもの:

* **何を頼むか。** プロンプト、カット割り、制作のルールは呼び出し側のものです。ライブラリは
  プロンプトの文面を持ちません。
* **結果の置き場所。** 保存先、名前の付け方、ジョブの状態は呼び出し側が決めます。
* **音と編集。** 音楽、ミックス、字幕、最終的な編集は範囲外です。
* **モデルの選択。** モデル ID は呼び出し側が渡します。組み込みの既定値はありません。

---

## 📦 パッケージ構成 (Package Structure)

* `cut` - 計画です。カットの一覧、前のカットとのつなぎ方、検証を持ちます。
* `omni` - Vertex AI での 1 カットの生成です。バックグラウンドで開始し、終わるまで状態を確かめ、
  モデルが呼び出し側の `gs://` に直接書き込みます（動画のバイトはプロセスを通りません）。
* `runner` - 計画を順に実行し、つなぎを解決して、カットが終わるたびに知らせます。

---

## 🚦 使い方 (Usage)

```go
client, err := omni.New(ctx, omni.Config{ProjectID: "my-project", Location: "global"})
r, err := runner.New(client, runner.Settings{
    Model:       "gemini-omni-1.2-flash",
    AspectRatio: omni.Landscape,
    OutputURI:   func(c cut.Cut) string { return "gs://my-bucket/jobs/job-1/" + c.ID + "/" },
})
plan, err = r.Run(ctx, plan, func(ctx context.Context, cuts []cut.Cut, i int) error {
    return save(ctx, cuts) // VideoURI のあるカットは、次の実行で飛ばされます
})
```

* **タイムアウトしても生成は取り消されません。** `ctx` が終わると `Generate` は待つのをやめますが、
  モデル側では生成が終わり、課金されることがあります。タイムアウトで再試行せず、`ctx` を長めに取ってください。
* **`cut.ChainLastFrame` には `runner.FrameExtractor` が必要です。** 動画の読み込みとコマの書き出しは
  保存の仕事なので、実装は呼び出し側のものです。設定がなければ、`Run` は何も課金する前にその計画を拒否します。

---

## 🤝 依存関係 (Dependencies)

- [google.golang.org/genai](https://pkg.go.dev/google.golang.org/genai) - Google の公式 SDK（Vertex AI の Interactions API）

---

## 📜 ライセンス (License)

このプロジェクトは [MIT License](https://opensource.org/licenses/MIT) で公開しています。
