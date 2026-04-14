# devproxy

[![Ask DeepWiki](https://deepwiki.com/badge.svg)](https://deepwiki.com/goropikari/devproxy)

Envoy Proxy を利用した、ローカル開発環境向けの Web アプリケーション切替ツールです。
複数のアプリケーションインスタンス（A1, A2...）を並行稼働させながら、単一の固定 URI でアクセスする先を瞬時に切り替えることができます。

Envoy の複雑な設定ファイル（YAML）を意識することなく、シンプルな JSON 設定と Web UI で管理できます。

## 特徴

- **固定エンドポイント**: どのインスタンスに繋がっていても、クライアントは常に同じ URL にアクセスします。
- **複数アプリ対応**: ポートを分けることで、複数のアプリケーション（App A: 30000, App B: 30001）を1つの管理画面で制御できます。
- **Envoy 隠蔽**: 設定ファイルは自動生成されるため、Envoy の知識は不要です。
- **Web UI**: ブラウザから 1 クリックで接続先を切り替えられます。
- **WebSocket 対応**: WebSocket 通信も透過的にプロキシします。

## 必要要件

- Docker
- Docker Compose

## クイックスタート

1. **リポジトリのクローン**

```bash
git clone https://github.com/goropikari/devproxy.git
cd devproxy
```

1. **起動**

```bash
# 自動的に設定ファイル (targets.json) が作成され、起動します
# デフォルトでは 'shared_network' という名前の Docker ネットワークが作成・使用されます
make up

# 独自のネットワーク名を使用する場合:
# EXTERNAL_NETWORK_NAME=my-custom-net make up
```

これだけで、Envoy プロキシと管理サーバーが立ち上がります。

1. **利用開始**

- **プロキシへのアクセス**: `http://localhost:30000` (初期設定のポート)
- **管理画面へのアクセス**: `http://localhost:9000`

---

## コンテナへの接続例 (Nginx / Apache)

手動で `docker run` したコンテナに接続する例です。

1. **devproxy の起動**

```bash
# デフォルトのネットワーク名 (shared_network) で起動
# ネットワークが存在しない場合は自動的に作成されます
make up

# 別のネットワーク名を指定する場合:
# EXTERNAL_NETWORK_NAME=my-app-network make up
```

1. **アプリケーションの起動**
   devproxy が使用しているネットワークに参加させて、Nginx と Apache を起動します。

```bash
# Nginx を起動 (コンテナ名: my-nginx)
docker run -d --rm --net shared_network --name my-nginx nginx:alpine

# Apache を起動 (コンテナ名: my-apache)
docker run -d --rm --net shared_network --name my-apache httpd:alpine
```

1. **設定ファイルの準備**

初回起動時に `conf/targets.json` が自動作成されています。これを編集、あるいは CLI や API 経由で設定します。

1. **conf/targets.json の設定 (例)**
   起動したコンテナ名 (`host`) を指定して編集します。

```json:conf/targets.json
{
  "apps": {
    "web_server": {
      "listen_port": 30000,
      "active_target": "nginx",
      "targets": [
        { "name": "nginx", "host": "my-nginx", "port": 80 },
        { "name": "apache", "host": "my-apache", "port": 80 }
      ]
    }
  }
}
```

設定を書き換えたら、`make up` を再度実行するか、管理画面・CLI で操作することで反映されます。

1. **確認**

- `http://localhost:30000` にアクセスすると Nginx の画面が表示されます。
- 管理画面 (`http://localhost:9000`) で "apache" に切り替えると、Apache の画面 ("It works!") に変わります。
- `conf/targets.json` を手動で編集しても、数秒以内に反映されます。

1. **クリーンアップ**
   動作確認が終わったら、以下のコマンドで作成したリソースを全て削除できます。

```bash
# 1. devproxy の停止と削除
make down

# 2. アプリケーションコンテナの停止と削除
docker stop my-nginx my-apache
```

# 3. ネットワークの削除

```bash
docker network rm shared_network
```

## API リファレンス

管理画面を使わず、API 経由で操作することも可能です。

### 状態取得

```bash
curl http://localhost:9000/api/state
```

### ターゲット切替

```bash
curl -X POST http://localhost:9000/api/switch \
  -d '{"app_name": "web_server", "target": "apache"}'
```

### ターゲット追加

```bash
curl -X POST http://localhost:9000/api/targets \
  -d '{"app_name": "web_server", "target": {"name": "new_app", "host": "host.docker.internal", "port": 8000}}'
```

### アプリケーションの並び順変更

TUI での表示順序や Envoy 設定の生成順序を変更します。

```bash
curl -X POST http://localhost:9000/api/apps/order \
  -d '{"app_order": ["app_b", "app_a"]}'
```

### 状態更新イベント (SSE)

```bash
curl -N http://localhost:9000/api/events
```

設定更新時に `data: update` イベントが送信されます。

---

## CLI リファレンス

付属の CLI ツールを使用して、コマンドラインから操作することも可能です。

### ビルド

```bash
make build-cli
```

これで `./devproxy` バイナリが作成されます。

### コマンド一覧

| コマンド   | 説明                 | 例                                                            |
| :--------- | :------------------- | :------------------------------------------------------------ |
| `status`   | 現在の状態を表示     | `./devproxy status`                                           |
| `switch`   | ターゲットを切り替え | `./devproxy switch web_server apache`                         |
| `add`      | ターゲットを追加     | `./devproxy add web_server new_app host.docker.internal 8000` |
| `validate` | 設定ファイルを検証   | `./devproxy validate`                                         |
| `tui`      | 対話的な TUI を起動  | `./devproxy tui`                                              |

※ `make devproxy status` のように、`make` 経由で実行することも可能です。

### TUI 操作

`./devproxy tui` で起動する TUI では、以下のキー操作が可能です。

- `up` / `down` (または `k` / `j`): アプリケーションの選択
- `left` / `right` (または `h` / `l`): ターゲットの選択
- `enter` / `space`: 選択したターゲットへの切り替え
- `K` / `J` (Shift+K/J): **アプリケーションの並び順を変更 (上に移動 / 下に移動)**
- `/`: アプリケーションの検索
- `a`: 新規アプリケーションの追加
- `t`: 選択中のアプリケーションにターゲットを追加
- `E`: アプリケーション名の変更
- `e`: ターゲット名の変更
- `x`: ターゲットの削除
- `X`: アプリケーションの削除
- `?`: ヘルプの表示
- `q` / `esc`: 終了
