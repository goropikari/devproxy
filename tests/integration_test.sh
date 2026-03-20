#!/bin/bash
set -e

# エラー発生時にメッセージを表示するトラップを設定
trap 'echo ""; echo "❌ FAILURE: Integration test failed at line $LINENO"; echo ""' ERR

# Docker デーモンの起動を待機
echo "Waiting for Docker to start..."
dockerd-entrypoint.sh &
until docker info >/dev/null 2>&1; do
  sleep 1
done
echo "Docker started."

# ネットワークの作成
echo "Creating shared network..."
docker network inspect shared_network >/dev/null 2>&1 || docker network create shared_network

# devproxy のビルドと起動
echo "Starting devproxy..."
# 空の conf/targets.json を作成してマウントエラーを防ぐ
mkdir -p conf
echo '{"apps": {}, "app_order": []}' > conf/targets.json
EXTERNAL_NETWORK_NAME=shared_network docker compose up -d --build

# サービスが立ち上がるのを待機
echo "Waiting for services to be ready..."
until curl -s http://localhost:9000/api/state >/dev/null; do
  sleep 1
done
echo "Services are ready."

# テスト用アプリケーション設定を作成
echo "Creating test app via API..."
curl -fsS -X POST http://localhost:9000/api/apps \
  -H "Content-Type: application/json" \
  -d '{"app_name": "web_server", "config": {"listen_port": 30000, "active_target": "", "targets": []}}'

# アプリケーション（バックエンド）の起動
echo "Starting backend applications..."
docker run -d --rm --net shared_network --name my-nginx nginx:alpine
docker run -d --rm --net shared_network --name my-apache httpd:alpine

# ターゲットの追加
echo "Adding targets via API..."
# nginx ターゲットの追加
curl -fsS -X POST http://localhost:9000/api/targets \
  -H "Content-Type: application/json" \
  -d '{"app_name": "web_server", "target": {"name": "nginx", "host": "my-nginx", "port": 80}}'

# apache ターゲットの追加
curl -fsS -X POST http://localhost:9000/api/targets \
  -H "Content-Type: application/json" \
  -d '{"app_name": "web_server", "target": {"name": "apache", "host": "my-apache", "port": 80}}'

# --- テスト: Nginx ---
echo "Testing Nginx connection..."
curl -fsS -X POST http://localhost:9000/api/switch \
  -H "Content-Type: application/json" \
  -d '{"app_name": "web_server", "target": "nginx"}'

# Envoy のリロード待機と接続確認
echo "Waiting for Nginx response..."
MAX_RETRIES=20
COUNT=0
until curl -s http://localhost:30000 | grep -q "Welcome to nginx!"; do
  sleep 1
  COUNT=$((COUNT+1))
  if [ $COUNT -ge $MAX_RETRIES ]; then
    echo "FAILURE: Nginx response not found after $MAX_RETRIES retries."
    echo "Actual response:"
    curl -v http://localhost:30000 || true
    # Envoy の状態を確認
    echo "Devproxy Control state:"
    curl -s http://localhost:9000/api/state || true
    exit 1
  fi
done
echo "SUCCESS: Nginx response confirmed."

# --- テスト: Apache ---
echo "Testing Apache connection..."
curl -fsS -X POST http://localhost:9000/api/switch \
  -H "Content-Type: application/json" \
  -d '{"app_name": "web_server", "target": "apache"}'

# Envoy のリロード待機と接続確認
echo "Waiting for Apache response..."
COUNT=0
until curl -s http://localhost:30000 | grep -q "It works!"; do
  sleep 1
  COUNT=$((COUNT+1))
  if [ $COUNT -ge $MAX_RETRIES ]; then
    echo "FAILURE: Apache response not found after $MAX_RETRIES retries."
    echo "Actual response:"
    curl -v http://localhost:30000 || true
    echo "Devproxy Control state:"
    curl -s http://localhost:9000/api/state || true
    exit 1
  fi
done
echo "SUCCESS: Apache response confirmed."

echo "All integration tests passed!"

# クリーンアップ
echo "Cleaning up..."
docker compose down
docker stop my-nginx my-apache
docker network rm shared_network
