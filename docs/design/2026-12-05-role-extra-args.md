# Role 定義への `extra_args` 導入設計

# 背景

`harness-paddock`（`pdk` / `pdkctl`）では、親エージェントから `worktrunk`（`wt`）と Herdr を使って Role（役割）付きの子エージェントを新規 worktree 上に自動起動する運用を進めている。

現状、各エージェント CLI（`claude`、`agy`、`devin` 等）は新しい worktree ディレクトリを開くたびにワークスペース信頼（untrust）確認や権限モード承認で停止することが多く、人間の都度介入が発生している。各 CLI ごとに信頼スキップや権限モードのフラグ名・値体系が異なる（例：`agy` の `--mode`、`claude` の `--permission-mode`、`devin` の `--respect-workspace-trust` / `--permission-mode`）ため、`pdk` 本体で暗黙的に自動 trust するよりも、Role 定義（TOML）に起動時追加引数（`extra_args`）を明示的に書ける仕組みが求められている。

一方で、現行の Role TOML パーサ（`internal/paddock/roles.go`）はフラットな文字列値のみを扱う軽量実装であり、`extra_args` の導入にあたってはスキーマ・トークナイザ・`default_kind` との整合・`--kind` 上書き境界・CLI 末尾引数および予約フラグとの衝突検査を含めて安全に設計する必要がある。

# 目的 = このプロジェクトのゴール

Role 定義（TOML）から各エージェント CLI 固有の起動引数（`extra_args`）を安全かつ予測可能に渡せるようにし、将来の Role スキーマ拡張にも耐えられるパーサ・引数検証・解決の境界を整えること。

# ゴールインパクト

- 新規 worktree で子エージェントを起動する際の権限・trust 確認による手動停止を減らし、親エージェントからの自律起動・並列実行を安定させられる。
- スペースや引用符を含む CLI 引数（ツール許可パターンやパス等）も破損なく安全に渡せる。
- Role に定義した CLI 種別と `extra_args` の不整合、予約フラグ（`--model` 等）との衝突、および Role 引数と CLI 末尾引数の境界またぎ重複による意図しない挙動や起動エラーを構造的に防げる。

# やること

- Role TOML スキーマに文字列配列フィールド `extra_args`（`[]string`）を追加する。
- Go 標準ライブラリのみで、型付き値（`string` / `[]string`）を返すパーサへ拡張し、文字列配列（単一行・複数行・配列内 `#` コメント・`"..."` エスケープ・末尾カンマ・空配列・構文エラー時の行番号報告を含む）を安全に解釈できるようにする。
- `extra_args` が非空であるにもかかわらず `default_kind` が空の Role は、読み込み時点でエラーとする。
- Role に `default_kind` が定義されている場合、実行時の `--kind` による別 CLI への上書きを禁止し、実行時上書き可能項目を `model` / `effort` に明示的に限定する（破壊的変更として README および次回リリースノートに明記する）。
- 引数検証・連結境界を設け、以下をエラーとして拒否したうえで `model/effort -> Role extra_args -> CLI 末尾` の順で連結する:
  - Role 側の `extra_args` と CLI 末尾引数（`-- <args...>`）の境界をまたぐ同一フラグ名（`-` 始まりトークンの `=` より前）の重複（片側内での繰り返し指定は許可）。
  - `AgentProfile` が予約するフラグ（`ModelFlag` / `EffortFlag`: `--model`, `--effort`, `--thinking`, `--reasoning`）の Role `extra_args` または CLI 末尾引数への混入。
- `pdk role get`（テキストに `model` / `effort` / `extra_args` を追加、および `--json`）と `pdk spawn --dry-run`（既存の `planned_commands`）から、解決された `extra_args` と起動コマンドを事前に検証できるようにする。

# やらないこと

- `pdk` 本体による暗黙の自動 trust（未知のリポジトリを無条件に信頼扱いにする仕組み）の実装。
- `.paddock/roles/`（プロジェクトローカル）に対する `extra_args` のスコープ制限。未信頼リポジトリの隔離は Role スコープ制御ではなく、将来導入するプロセスレベルの sandbox（`nono` 等）で担保する前提とする。
- フル仕様の外部 TOML ライブラリ導入や、現時点で不要なネストテーブル・数値・真偽値・リテラル文字列（`'...'`）など全 TOML 型の網羅対応。
- CLI ごとのフラグ意味論（どのフラグが引数を取るか、繰り返し可能か等）の完全なマッピングテーブル構築、および重複フラグの自動除去。
- `SpawnResult` JSON スキーマへの新規フィールド追加（既存の `planned_commands` で十分確認可能なため）。

# 概要

Role 読み込み境界（TOML Tokenizer & Loader）で `extra_args` を文字列配列として厳密にトークナイズ・型検証し、`extra_args` 非空かつ `default_kind` 空の Role を読み込み時点で拒否する。起動設定解決境界（Spawn Resolver）では「`default_kind` 固定ガード」と「予約フラグおよび境界またぎ重複フラグの衝突検査」を経たうえで、`model/effort -> Role extra_args -> CLI 末尾` の順に連結し、`Agent Argument Builder` が Herdr 起動コマンド（`herdr agent start` / `herdr pane run`）へ渡す構造にする。

## 変更の地図

### 境界と差分(静的) [必須]

#### 変更前（Before）

```mermaid
flowchart TD
    RoleTOML["Role TOML (string keys only)"] --> Parser["Flat String Parser"]
    Parser --> RoleSpec["RoleSpec (name, default_kind, model, effort, instructions)"]
    CLI["pdk spawn (--kind, --model, --effort, -- args)"] --> Resolver["Spawn Resolver (--kind overwrites default_kind)"]
    RoleSpec --> Resolver
    Resolver --> ArgBuilder["Agent Argument Builder (model, effort, CLI args)"]
    ArgBuilder --> Launcher["Herdr Launcher (agent start / pane run)"]
```

#### 変更後（After）

```mermaid
flowchart TD
    RoleTOML["Role TOML (string + string array extra_args)"] --> Tokenizer["TOML Typed Value Parser (stdlib: string / string[])"]
    Tokenizer --> SchemaCheck["Role Schema Validator (type check + require default_kind when extra_args set)"]
    SchemaCheck --> RoleSpec["RoleSpec (+ extra_args []string)"]
    CLI["pdk spawn (--kind, --model, --effort, -- args)"] --> KindGuard["Kind Override Guard (reject --kind mismatch when default_kind is set)"]
    RoleSpec --> KindGuard
    KindGuard --> ArgValidator["Arg Conflict Validator (reject reserved flags & cross-boundary duplicate flags)"]
    CLI --> ArgValidator
    ArgValidator --> ArgBuilder["Agent Argument Builder (model/effort -> Role extra_args -> CLI args)"]
    ArgBuilder --> Launcher["Herdr Launcher (agent start / pane run)"]
```

### データの流れ(動的) [必要に応じて]

```mermaid
sequenceDiagram
    participant Caller as Caller (User / Parent Agent)
    participant Loader as Role Loader & Parser
    participant Resolver as Spawn Resolver
    participant Validator as Arg Conflict Validator
    participant Herdr as Herdr Launcher

    Caller->>Loader: Load Role TOML (project hides global by file)
    Loader->>Loader: Parse typed values (string / string[]) & validate schema
    alt Malformed TOML, wrong type, or extra_args without default_kind
        Loader-->>Caller: Error (with file path & line number where applicable)
    else Valid RoleSpec
        Loader-->>Resolver: RoleSpec (default_kind, model, effort, extra_args)
    end

    Resolver->>Resolver: Check --kind vs default_kind
    alt default_kind is set AND --kind differs
        Resolver-->>Caller: Error (kind override disallowed)
    else Allowed
        Resolver->>Validator: Validate profile reserved flags & cross-boundary duplicates (Role extra_args vs CLI -- args)
        alt Reserved flag or cross-boundary duplicate flag found
            Validator-->>Caller: Error (reserved flag / duplicate flag conflict)
        else Valid
            Validator-->>Herdr: Ordered args (model/effort -> Role extra_args -> CLI args)
            Herdr-->>Caller: SpawnResult (or dry-run planned_commands)
        end
    end
```

# 詳細設計

## 重要な設計判断とトレードオフ

| 検討した論点 | 決定事項 | 考慮したシナリオ(なぜ避けたか / 許容したか) | 見直しの条件 |
| :--- | :--- | :--- | :--- |
| Role TOML での `extra_args` 記法とパーサ境界 | 正規の TOML 文字列配列（`extra_args = ["...", "..."]`）を採用し、標準ライブラリで型付き値（`string` / `[]string`）パーサを実装する。文字列は `"..."` のみ対応（`'`・非文字列要素・配列閉じ括弧後の余計な文字は行番号付きエラー）。既存文字列キーの後方互換は維持し、`roles.go` の `deliberate` コメントも本方針に合わせて更新する | 単一文字列の空白分割ではスペースや引用符を含む引数（例：`--allowed-tools "Bash(git *)"`）が壊れやすく、後から配列へ移行すると既存全ユーザーの TOML を壊す破壊的変更になるため、今のうちに配列対応する。リテラル文字列 `'...'` は現行パーサと一貫させるため非対応とする | ネストテーブルや複合型が多数必要になり、自作標準ライブラリパーサの保守コストが外部依存ゼロの方針を上回ったとき |
| `extra_args` 非空時の `default_kind` 必須制約 | `len(extra_args) > 0` なのに `default_kind` が空の Role は読み込み時点でエラーにする | `default_kind` が空だと `--kind` ガードが機能せず、特定 CLI 向けの `extra_args` が任意の別 CLI に渡る抜け穴になる。読み込み時点で fail-fast に落とすことで設定ミスを早期検出できる | CLI 非依存の共通 `extra_args` を扱う明確な要件が出たとき |
| 実行時 `--kind` 上書きの可否 | Role に `default_kind` が定義されている場合、実行時の異なる `--kind` 指定をエラーとし、実行時上書き可能対象を `model` / `effort` に限定する（同一値・省略・`default_kind` 空時は許可）。破壊的変更として README および次回リリースノートに明記する | 一時的な `--kind` 上書きを許すと、元 CLI 専用の `extra_args`（例：`devin` の `--respect-workspace-trust`）が別 CLI へ渡って起動失敗する、あるいはサイレントに無効化されて意図しない権限で動くため、`kind` の変更は人間が Role 定義で行う契約にする | 1 つの Role を複数 CLI で動的に切り替えながら運用する強い要件が出たとき（その場合は CLI ごとのプロファイル分離を検討） |
| プロジェクトローカル（`.paddock/roles/`）での `extra_args` の扱い | project / global の両方で `extra_args` を許可する。同名 Role は従来どおり project 側ファイルが global 側を丸ごと隠す（フィールド単位マージはしない） | 外部の未信頼リポジトリに危険な `extra_args` が混入するシナリオはあるが、Role スコープ単位で制限を掛けるよりも、未信頼リポジトリの隔離はプロセスレベルの sandbox（`nono` 等）で構造的に閉じ込める方が安全と判断した | プロセスレベルの sandbox なしで、未信頼の外部リポジトリに対して `pdk` を常用する運用になったとき |
| Role `extra_args` と CLI 末尾 `-- <args...>` の結合・重複フラグの扱い | 両方を `model/effort -> Role extra_args -> CLI 末尾` の順で連結しつつ、**Role 側と CLI 側の境界をまたぐ同一フラグ名（`-` 始まりトークンの `=` より前）の重複はエラー**にする（片側内での繰り返し指定は許可し、後続値の推測はしない） | CLI ごとのフラグ意味論テーブルなしで自動除去を行うと、スペース区切り値付きフラグ（例：`--mode plan`）で値が孤立して誤動作する、または `--add-dir` 等の繰り返し可能フラグを誤除去する問題が避けられない。さらに後勝ちの CLI では単純連結が「CLI 優先」になり意図と食い違うため、境界またぎの重複は明示エラーで止める方が安全と判断した（Role 側・CLI 側双方に `--add-dir` を書くケースはエラーとなる制約をドキュメントに明記する） | CLI 側から Role の `extra_args` 内フラグを明示的に上書き・併用したいケースが頻発したとき（明示的な上書きモードまたはフラグ意味論定義の導入を検討） |
| `BuildAgentArgs` 生成フラグ（予約フラグ）との衝突 | `AgentProfile` が持つ `ModelFlag` / `EffortFlag`（`--model`, `--effort`, `--thinking`, `--reasoning`）を予約フラグとし、Role `extra_args`・CLI 末尾のどちらに含まれていてもエラーにする（`--model` / `--effort` オプションの使用を案内） | `BuildAgentArgs` が生成するモデル・思考量フラグと `extra_args` 内の同フラグが重複すると、CLI 側で意図しない上書きや起動エラーが発生する。論点 5 と同じ検査関数で統一的に検出する | `AgentProfile` のモデル・思考量フラグを `extra_args` 経由で直接制御する必要が出たとき |
| 確認系表示（`pdk role get` / `--dry-run`） | `pdk role get` のテキスト出力に `model` / `effort` / `extra_args`（`ShellJoin` で 1 行、空時は `-`）を追加し、`--instructions-only` の挙動は維持する。`SpawnResult` JSON は変更せず、既存の `planned_commands` で確認する（`<wt_path>` / `<pane_id>` がプレースホルダである旨をドキュメントに明記） | `dry-run` の `planned_commands` には組み立て済みの `agentArgs` がすでに出力されるため、`SpawnResult` のスキーマ変更は不要。`role get` テキスト出力は `model` / `effort` と揃えて `extra_args` を出すことで、起動前の設定確認性を高める | 機械可読な形で `SpawnResult` に `extra_args` を個別フィールドとして参照する外部連携要件が出たとき |

## 変更の段階

各 Phase は独立してテスト・検証できる成果の単位（GitHub Issue 単位）とする。

- **Phase 1: Role TOML 配列トークナイザとスキーマ契約の確立**
  - `RoleSpec` に `ExtraArgs []string`（`json:"extra_args,omitempty"`）を追加し、`parseFlatTOML` を型付き値（`string` / `[]string`）返却へ置き換えてキーごとに型を検証する。
  - 標準ライブラリのみで文字列配列（単一行・複数行・配列内 `#` コメント・`"..."` エスケープ・末尾カンマ・空配列）を解釈でき、`'`・非文字列要素・配列閉じ括弧後の余計な文字を行番号付きエラーにする（既存文字列キーは後方互換維持、`deliberate` コメント更新）。
  - `len(extra_args) > 0 && default_kind == ""` の Role を読み込み時点でエラーにし、project 同名 Role が global 側をファイル単位で隠す挙動を含めて単体テストで検証できる状態にする。
- **Phase 2: `default_kind` 上書きガードと引数衝突検査・連結の実装**
  - `default_kind` が設定された Role に対する異なる `--kind` 指定エラー（同一値・省略・`default_kind` 空時は許可、`model`/`effort` 上書きは維持）を実装する。
  - 同一の検査関数で ① Role `extra_args` と CLI 末尾 `-- <args...>` の境界またぎ同一フラグ名重複（片側内繰り返しは許可）、② `profile.ModelFlag` / `profile.EffortFlag` の予約フラグ混入をエラーにする。
  - 最終順序 `model/effort -> Role extra_args -> CLI 末尾` で Herdr-native / `pane run`（`ShellJoin`）両経路に安全に渡ることを単体テストおよび `DryRun: true` で検証できる状態にする。
- **Phase 3: 表示・ドキュメント整備（破壊的変更告知含む）と実機検証**
  - `pdk role get` テキスト出力に `model` / `effort` / `extra_args`（`ShellJoin` 1 行、空時は `-`）を追加し、`--instructions-only` 維持・`--json`・`pdk spawn --dry-run`（実装追加なし・テストのみ）を CLI テストで検証する。
  - `cli/spawn.go` の `--kind` ヘルプ文言、`README.md`、`AGENTS.md`、`skills/paddock/SKILL.md` を新仕様へ同期し、`--kind` 上書き禁止の破壊的変更を README および次回リリースノートに明記する。
  - 実際の `~/.config/paddock/roles/*.toml`（`agy` / `claude` / `devin`）に `extra_args` を設定し、`HERDR_ENV=1` 環境下で新規 worktree 起動が trust・権限待ちなく通ることを実機確認して結果を記録する。
