# harness-paddock

Herdr + worktrunk 向けの軽量なエージェントオーケストレーション CLI（`pdk` / `pdkctl`）。

## ビルド

```bash
go build -o bin/pdk ./cmd/pdk
go build -o bin/pdkctl ./cmd/pdkctl
```

## 使い方

```bash
# Herdr の workspace / tab / pane / agent / role を一覧表示
pdk list
pdk list --agents-only
pdk list --workspace w1Q --json

# Role 定義の参照（プロジェクト .paddock/roles -> グローバル ~/.config/paddock/roles の優先順）
pdk role list
pdk role list --json
pdk role get researcher
pdk role get researcher --instructions-only
```
