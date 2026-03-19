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
docker network create shared_network

# devproxy のビルドと起動
echo "Starting devproxy..."
# 空の conf/targets.json を作成してマウントエラーを防ぐ
mkdir -p conf
touch conf/targets.json
EXTERNAL_NETWORK_NAME=shared_network docker compose up -d --build

# サービスが立ち上がるのを待機
echo "Waiting for services to be ready..."
until curl -s http://localhost:9000/api/state >/dev/null; do
  sleep 1
done
echo "Services are ready."

# アプリケーション（バックエンド）の起動
echo "Starting backend applications..."
docker run -d --rm --net shared_network --name my-nginx nginx:alpine
docker run -d --rm --net shared_network --name my-apache httpd:alpine

# ターゲットの追加
echo "Adding targets via API..."
# nginx ターゲットの追加
curl -X POST http://localhost:9000/api/targets \
  -H "Content-Type: application/json" \
  -d '{"app_name": "web_server", "target": {"name": "nginx", "host": "my-nginx", "port": 80}}' \
  || (echo "Initial targets.json might be missing web_server key, trying to initialize..." && \
      echo '{"apps": {"web_server": {"listen_port": 30000, "active_target": "nginx", "targets": [{"name": "nginx", "host": "my-nginx", "port": 80}]}}}' > conf/targets.json && \
      docker compose restart control && sleep 2)

# apache ターゲットの追加
curl -X POST http://localhost:9000/api/targets \
  -H "Content-Type: application/json" \
  -d '{"app_name": "web_server", "target": {"name": "apache", "host": "my-apache", "port": 80}}'

# --- テスト: Nginx ---
echo "Testing Nginx connection..."
curl -X POST http://localhost:9000/api/switch \
  -H "Content-Type: application/json" \
  -d '{"app_name": "web_server", "target": "nginx"}'
sleep 2 # Envoy のリロード待機

RESPONSE=$(curl -s http://localhost:30000)
if [[ $RESPONSE == *"Welcome to nginx!"* ]]; then
  echo "SUCCESS: Nginx response confirmed."
else
  echo "FAILURE: Nginx response not found."
  echo "Response: $RESPONSE"
  exit 1
fi

# --- テスト: Apache ---
echo "Testing Apache connection..."
curl -X POST http://localhost:9000/api/switch \
  -H "Content-Type: application/json" \
  -d '{"app_name": "web_server", "target": "apache"}'
sleep 2 # Envoy のリロード待機

RESPONSE=$(curl -s http://localhost:30000)
if [[ $RESPONSE == *"It works!"* ]]; then
  echo "SUCCESS: Apache response confirmed."
else
  echo "FAILURE: Apache response not found."
  echo "Response: $RESPONSE"
  exit 1
fi

echo "All integration tests passed!"

# クリーンアップ
echo "Cleaning up..."
docker compose down
docker stop my-nginx my-apache
docker network rm shared_network
