# AGENTS.md

`harness-paddock`（バイナリ: `pdk` / `pdkctl`）の開発・運用ルールです。

## 構成

- `cmd/pdk/`, `cmd/pdkctl/` — CLI エントリーポイント（中身は共通の `internal/cli`）
- `internal/paddock/` — コアロジック
  - `snapshot.go` — `herdr api snapshot` の取得・パース・フィルタ
  - `roles.go` — `.paddock/roles/*.toml` → `~/.config/paddock/roles/*.toml` の階層読み込み
  - `state.go` — `~/.local/state/paddock/state.json` のアトミック読み書き
  - `agents.go` — 対応エージェント（`claude`, `agy`, `devin`, `droid`, `pi`, `pig`, `octet`）のプロファイルと引数変換
  - `spawn.go` — `wt` / `herdr` を組み合わせた起動パイプライン
- `.paddock/roles/` — このリポジトリ固有の Role 定義

## 開発方針

- Go 標準ライブラリのみで構成し、不要な外部依存を増やさない。
- `herdr` 制御系コマンドは `HERDR_ENV=1` 環境下でのみ実行する。
- テスト実行・ビルド:
  ```bash
  go test -v ./...
  go build -o bin/pdk ./cmd/pdk
  go build -o bin/pdkctl ./cmd/pdkctl
  ```
- Role を追加するときは `.paddock/roles/<name>.toml`（または `~/.config/paddock/roles/<name>.toml`）に `name`, `description`, `default_kind`, `instructions`（任意で `model`, `effort`）を記述する。
