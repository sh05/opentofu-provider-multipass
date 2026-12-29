# OpenTofu Provider for Multipass

[Canonical Multipass](https://multipass.run/)を使用してUbuntu仮想マシンを管理するためのOpenTofuプロバイダーです。

Multipassは、Linux、Windows、macOS向けの軽量VMマネージャーで、Ubuntuインスタンスを迅速に作成・管理できます。

## ⚠️ 重要な注意事項

**このプロジェクトは主にClaude Code AIの支援により生成されました。メンテナー（sh05）は生成されたすべてのコードについて十分なレビューを実施できていません。このプロバイダーをご利用の際は自己責任でお願いします。本番環境で使用する前に、ご自身の環境で十分にテストを実施してください。メンテナーは、このプロバイダーの使用により発生する可能性のある問題や課題について、責任を負うことはできません。**

## 機能

✅ **実装済み**
- 🚀 Multipassインスタンスの作成、読み込み、更新、削除
- 📊 既存インスタンスの照会、全インスタンス一覧、ホストネットワーク一覧（`data.multipass_networks`）
- ⚙️ CPU、メモリ、ディスク、Ubuntuイメージバージョンの設定（CPU/メモリのインプレース変更、ディスクのインプレース拡張）
- 🔧 Cloud-initサポート：ファイル/URL指定（`cloud_init`）およびインラインYAML stdin渡し（`cloud_init_content`）
- 💾 ボリュームマウント（`mounts`）：インプレース追加/変更/削除とアンマウントドリフト検知
- 🌐 ネットワーク設定（`networks` / `bridged`）
- 🔋 電源状態管理（`desired_state`: `Running`, `Stopped`, `Suspended`）
- 📋 既存インスタンスのOpenTofu状態へのインポート
- 🧪 モック単体テストおよび `TF_ACC=1` 分離済み受け入れテスト

🔄 **今後の拡張機能** ([ロードマップ](#ロードマップ)を参照)
- ポートフォワーディング管理
- スナップショット管理
- コマンド実行用の Exec 操作

## インストール

### OpenTofu Registryから（近日公開予定）

OpenTofu Registryに公開されたら、OpenTofu設定で直接プロバイダーを使用できます：

```hcl
terraform {
  required_providers {
    multipass = {
      source  = "registry.opentofu.org/sh05/multipass"
      version = "~> 0.1.0"
    }
  }
}
```

### ローカル開発

1. リポジトリをクローン：
```bash
git clone https://github.com/sh05/terraform-provider-multipass
cd terraform-provider-multipass
```

2. プロバイダーをローカルでビルド・インストール：
```bash
make install-local
```

これにより、ローカル開発用プロバイダーバイナリ（`terraform-provider-multipass`）が `~/.terraform.d/plugins/registry.opentofu.org/sh05/multipass/0.1.0/<os>_<arch>/` にインストールされ、OpenTofu がローカルファイルシステムミラーとして自動認識します。

ビルドのたびに再インストールせず開発したい場合は、`~/.tofurc` で `dev_overrides` を設定することもできます：

```hcl
provider_installation {
  dev_overrides {
    "registry.opentofu.org/sh05/multipass" = "/path/to/repo"
  }
  direct {}
}
```

## 使用方法

### 基本的な例

```hcl
terraform {
  required_providers {
    multipass = {
      source  = "registry.opentofu.org/sh05/multipass"
      version = "~> 0.1.0"
    }
  }
}

provider "multipass" {
  # オプション: multipassバイナリがPATHにない場合はパスを指定
  # binary_path = "/usr/local/bin/multipass"
}

# 基本的なUbuntuインスタンスの作成
resource "multipass_instance" "example" {
  name   = "my-ubuntu-vm"
  image  = "22.04"
  cpu    = "2"
  memory = "2G"
  disk   = "10G"
  
  # オプション: タイムアウトの設定
  timeouts {
    create = "20m"  # インスタンス作成に最大20分を許可
    delete = "5m"   # 削除に最大5分を許可
  }
}

# インスタンスの情報を取得
data "multipass_instance" "example" {
  name = multipass_instance.example.name
}

# すべてのインスタンスを一覧表示
data "multipass_instance" "all" {}

# インスタンス情報の出力
output "instance_ip" {
  value = data.multipass_instance.example.instance.ipv4
}

output "instance_state" {
  value = data.multipass_instance.example.instance.state
}
```

### Cloud-Initを使用した高度な例

```hcl
resource "multipass_instance" "web_server" {
  name       = "web-server"
  image      = "22.04"
  cpu        = "2"
  memory     = "4G"
  disk       = "20G"
  cloud_init = "./cloud-init.yaml"
}
```

`cloud-init.yaml` ファイルを作成：
```yaml
#cloud-config
packages:
  - nginx
  - git

runcmd:
  - systemctl enable nginx
  - systemctl start nginx
```

## リソースとデータソース

### リソース

#### `multipass_instance`

Multipass Ubuntuインスタンスを管理します。

**引数：**
- `name`（必須） - インスタンス名（1〜63文字、英字始まり・英数字終わり、英数字とハイフンのみ）
- `image`（オプション） - Ubuntuイメージ（例："22.04"、"24.04"。未指定時は Multipass 既定の最新 LTS）
- `cpu`（オプション） - CPU数（正の整数、最小: 1。変更時はインプレース更新し必要に応じ停止・復帰）
- `memory`（オプション） - メモリ割り当て（例："1G"、"512M"、"1.5G"。最小: 512M。インプレース更新）
- `disk`（オプション） - ディスク容量（例："5G"、"10G"。最小: 1G。拡張はインプレース、縮小は再作成）
- `cloud_init`（オプション） - Cloud-init設定ファイルのパスまたはURL（`cloud_init_content` と排他）
- `cloud_init_content`（オプション） - インライン Cloud-init YAML（`--cloud-init -` で stdin 渡し。`cloud_init` と排他）
- `bridged`（オプション） - 設定済みブリッジネットワークへ接続（`--bridged`）
- `networks`（オプション） - 追加ネットワークインターフェースのリスト（`name`、任意で `mode`: `auto`/`manual`、`mac`）
- `mounts`（オプション） - ホストディレクトリマウントのセット（`source`, `target`, 任意で `type`: `classic`/`native`, `uid_map`, `gid_map`）。インプレース管理
- `desired_state`（オプション） - 希望する電源状態（`Running`, `Stopped`, `Suspended`）
- `timeouts`（オプション） - タイムアウト設定ブロック
  - `create`（オプション） - インスタンス作成のタイムアウト（デフォルト：15分）
  - `read`（オプション） - インスタンス読み込みのタイムアウト（デフォルト：5分）
  - `update`（オプション） - インスタンス更新のタイムアウト（デフォルト：10分）
  - `delete`（オプション） - インスタンス削除のタイムアウト（デフォルト：10分）

**属性：**
- `id` - インスタンス識別子（名前と同じ）
- `state` - 現在のインスタンス状態
- `release` - インスタンスで動作中の Ubuntu リリース
- `image_hash` - インスタンス起動に使用されたイメージハッシュ
- `ipv4` - インスタンスに割り当てられたIPv4アドレスのリスト

### データソース

#### `multipass_instance`

Multipassインスタンスの情報を照会します。

**引数：**
- `name`（オプション） - 特定のインスタンス名。指定されていない場合は、すべてのインスタンスを一覧表示します。

**属性：**
- `instance` - 単一インスタンス情報（`name`が指定された場合）
- `instances` - すべてのインスタンスのリスト（`name`が指定されていない場合）

#### `multipass_networks`

Multipass インスタンスで利用可能なホストネットワークデバイス一覧を取得します（`multipass networks`）。

**属性：**
- `id` - 固定識別子（`"networks"`）
- `networks` - ホストネットワークデバイスのリスト（`name`, `type`, `description`）

## 開発

### 前提条件

- Go 1.23以上
- OpenTofu 1.6以上（または Terraform 1.0以上）
- MultipassがインストールされてPATHでアクセス可能

### ビルド

```bash
# 依存関係のインストール
make deps

# プロバイダーのビルド
make build

# テストの実行
make test

# 受け入れテストの実行（Multipassが必要）
make testacc

# 開発用にローカルインストール
make install-local
```

### テスト

```bash
# ユニットテスト
go test ./...

# 受け入れテスト（TF_ACC=1とMultipassが必要）
TF_ACC=1 go test ./... -v

# 特定のインスタンスでテスト
cd examples/complete-examples/vm-info-output
tofu init
tofu plan
tofu apply
```

## アーキテクチャ

このプロバイダーは、モダンな[Terraform Plugin Framework](https://developer.hashicorp.com/terraform/plugin/framework)（OpenTofu互換）を使用して構築され、以下のパターンに従います：

- **Provider**: メインプロバイダー設定とクライアント初期化
- **Resources**: MultipassインスタンスのCRUD操作
- **Data Sources**: 既存インスタンスの読み取り専用クエリ
- **Client**: Multipass CLIのGoラッパー
- **Testing**: 包括的なユニットおよび受け入れテスト

## ロードマップ

### バージョン 0.1.0（現在）
- [x] インスタンス CRUD、Import、`timeouts` ブロック
- [x] `multipass_instance` / `multipass_networks` データソース
- [x] Multipass CLI 仕様準拠のスキーマバリデーション
- [x] インライン `cloud_init_content`（`--cloud-init -` stdin 渡し）
- [x] ボリュームマウント（`mounts`）：インプレース更新とドリフト検知
- [x] ネットワーク設定（`networks` / `bridged`）
- [x] 電源状態管理（`desired_state`）および CPU/メモリ/ディスクのインプレースリサイズ
- [x] モック単体テスト、`TF_ACC=1` 分離、GitHub Actions CI / GoReleaser v2 リリースワークフロー

### バージョン 0.2.0
- [ ] ポートフォワーディング管理
- [ ] スナップショット管理（`multipass snapshot`コマンド）
- [ ] コマンド実行用のExec操作
- [ ] 受け入れテストカバレッジの拡充

### バージョン 1.0.0
- [ ] 本番環境対応
- [ ] 完全なMultipass APIカバレッジ
- [ ] 拡張されたドキュメントと例
- [ ] パフォーマンス最適化
- [ ] セキュリティ強化

## 貢献

1. リポジトリをフォーク
2. 機能ブランチを作成（`git checkout -b feature/amazing-feature`）
3. 変更を行い、テストを追加
4. テストスイートを実行（`make test`）
5. [CHANGELOG.md](CHANGELOG.md)に変更内容を更新
6. 変更をコミット（`git commit -m 'Add amazing feature'`）
7. ブランチにプッシュ（`git push origin feature/amazing-feature`）
8. プルリクエストを開く

### リリースプロセス

このプロジェクトは自動リリース用に [GoReleaser](https://goreleaser.com/) v2 と GitHub Actions（`.github/workflows/release.yml`）を使用します：

1. 以下の GitHub Actions Secrets を設定します：
   - `GPG_PRIVATE_KEY` - チェックサム署名用の ASCII armor 形式 GPG 秘密鍵
   - `PASSPHRASE` - GPG 秘密鍵のパスフレーズ
   - `GPG_FINGERPRINT` - 署名鍵フィンガープリント（省略時はインポートした鍵のフィンガープリントを使用）
2. バージョンタグを作成してプッシュします：

```bash
git tag v0.1.0
git push origin v0.1.0
```

GoReleaser が `terraform-provider-multipass_<version>_<os>_<arch>.zip`、`terraform-registry-manifest.json`（Protocol v6.0）、および署名付きチェックサムを含むドラフトリリースを作成します。

> **OpenTofu Registry 公開時の注意:** OpenTofu Registry は `{owner}/terraform-provider-{name}` 形式のパブリック GitHub リポジトリ名を要求します（現在は `sh05/opentofu-provider-multipass`）。`opentofu/registry` へ登録申請する前にリポジトリ名を変更してください。

## ライセンス

このプロジェクトはApache License 2.0の下でライセンスされています - 詳細は[LICENSE](LICENSE)ファイルを参照してください。

## 謝辞

- 優れたVM管理ツールを提供する[Canonical Multipass](https://multipass.run/)
- TerraformとPlugin Frameworkを提供する[HashiCorp](https://www.hashicorp.com/)
- ガイダンスとベストプラクティスを提供するTerraformコミュニティ