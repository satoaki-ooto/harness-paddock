# harness-paddock (`pdk` / `pdkctl`)

Herdr + worktrunk (`wt`) 上で、複数の AI コーディングエージェントに **Role（役割）** を与えて管理・起動するための軽量 CLI です。

## 用語集

| 用語 | 意味 | 例 |
|---|---|---|
| **Workspace** | Herdr の1作業空間（1リポジトリ または 1 git worktree に対応） | `w1Q` |
| **Tab** | Workspace 内のタブ | `w1Q:t1` |
| **Pane** | Tab 内を分割した1つの端末枠（シェルや Agent が動く場所） | `w1Q:p1` |
| **Agent (`kind`)** | Pane 内で動かすコーディングエージェント本体 | `claude`, `agy`, `devin`, `droid`, `pi`, `pig`, `octet` |
| **Role** | エージェントに与える役割・振る舞いの設計図（TOML ファイル） | `researcher`, `implementer`, `reviewer`, `inspector` |
| **State (`state.json`)** | 起動中のどの Pane / Agent にどの Role を割り当てているかの実行時メモ | `~/.local/state/paddock/state.json` |
| **Skill (`SKILL.md`)** | 親エージェントに `pdk` の使い方を教える手順書 | `~/.agents/skills/.../SKILL.md` |

## ファイルの置き場所

- **Role 定義（プロジェクト固有 → 基本の順でマージ、同名はプロジェクト優先）**
  1. `.paddock/roles/*.toml`（カレントディレクトリから `.git` まで上位探索）
  2. `~/.config/paddock/roles/*.toml`（`$XDG_CONFIG_HOME` 優先）
- **実行時 State**
  - `~/.local/state/paddock/state.json`（`$PADDOCK_STATE_FILE` / `--state-file` で上書き可）

## ビルド

```bash
go build -o bin/pdk ./cmd/pdk
go build -o bin/pdkctl ./cmd/pdkctl
```

## 主なコマンド

```bash
# 1. Herdr のライブ状態＋Role 一覧
pdk list
pdk list --agents-only
pdk list --role reviewer --json

# 2. Role 定義の参照・割り当て
pdk role list
pdk role get inspector
pdk role get inspector --instructions-only
pdk role set w1Q:p1 researcher --purpose "仕様調査"
pdk role unset w1Q:p1

# 3. Role 付きエージェントの起動（--dry-run で事前確認可）
pdk spawn --role inspector --kind claude --task "このフォルダの情報を3行で報告して"
pdk spawn --branch feat/auth --create --role implementer --model opus --effort high --task "..."
```
