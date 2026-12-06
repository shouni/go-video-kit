# 🎬 Go Video Kit

[![Status](https://img.shields.io/badge/Status-In%20Development-orange)](#)
[![Language](https://img.shields.io/badge/Language-Go-blue)](https://go.dev/)
[![Go Version](https://img.shields.io/github/go-mod/go-version/shouni/go-video-kit)](https://go.dev/)
[![License: MIT](https://img.shields.io/badge/License-MIT-yellow.svg)](https://opensource.org/licenses/MIT)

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

## 🚦 使い方 (Usage)

まだリリースしていません。Omni クライアントができた時点で、最初の呼び出し例をここに書きます。

---

## 🤝 依存関係 (Dependencies)

- [genai-kit](https://github.com/shouni/genai-kit) - Omni の呼び出しが通る Vertex AI クライアント

---

## 📜 ライセンス (License)

このプロジェクトは [MIT License](https://opensource.org/licenses/MIT) で公開しています。
