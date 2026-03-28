.PHONY: up down validate build-cli test test-unit build-test clean-test devproxy fmt docker-build docker-push

# --- 開発・起動 ---
up:
	@# EXTERNAL_NETWORK_NAME があればそれを使う、なければ shared_network
	@NETWORK_NAME=$${EXTERNAL_NETWORK_NAME:-shared_network}; \
	docker network inspect $$NETWORK_NAME >/dev/null 2>&1 || (echo "Creating network '$$NETWORK_NAME'..." && docker network create $$NETWORK_NAME)
	@mkdir -p conf
	@# conf/targets.json がディレクトリなら削除（マウントミス対策）
	@if [ -d conf/targets.json ]; then \
		echo "Removing directory 'conf/targets.json' to replace with file..."; \
		rm -rf conf/targets.json; \
	fi
	@# conf/targets.json がなければ空の JSON を作成
	@if [ ! -f conf/targets.json ]; then \
		echo "Creating empty conf/targets.json..."; \
		echo '{"apps": {}}' > conf/targets.json; \
	fi
	@if [ ! -f envoy/envoy.yaml ]; then \
		touch envoy/envoy.yaml; \
	fi
	EXTERNAL_NETWORK_NAME=$${EXTERNAL_NETWORK_NAME:-shared_network} docker compose up -d --build

down:
	docker compose down

# --- 統合 CLI ---
# 使い方: make devproxy status, make devproxy switch web_server nginx など
devproxy:
	@go run ./cmd/devproxy $(filter-out $@,$(MAKECMDGOALS))

# make の引数エラー防止用
%:
	@:

build-cli:
	go build -ldflags "-X main.version=$(shell git describe --tags --always)" -o bin/devproxy ./cmd/devproxy

docker-build:
	docker build -t goropikari/devproxy .

docker-push:
	docker push goropikari/devproxy:latest

validate:
	@go run ./cmd/devproxy validate

fmt:
	go fmt ./...
	dprint fmt

# --- テスト ---
test-unit:
	go test ./...

test:
	@docker compose -f tests/docker-compose.test.yml up --build --abort-on-container-exit --exit-code-from test-runner
	@echo ""
	@echo "=========================================="
	@echo " ✅ SUCCESS: All integration tests passed!"
	@echo "=========================================="
	@echo ""

build-test:
	docker compose -f tests/docker-compose.test.yml build

clean-test:
	docker compose -f tests/docker-compose.test.yml down -v --rmi local
