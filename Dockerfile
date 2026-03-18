FROM golang:1.26-alpine AS builder

WORKDIR /app

# 必要なソースコードのみをコピー
COPY go.mod ./
COPY cmd/ ./cmd/
COPY internal/ ./internal/

# ビルド
RUN go build -o server ./cmd/server

# 実行用イメージの作成
FROM alpine:latest
WORKDIR /app

# バイナリと静的ファイル、テンプレートのみをコピー
COPY --from=builder /app/server .
COPY static/ ./static/
COPY envoy/envoy.yaml.tmpl ./envoy/envoy.yaml.tmpl

EXPOSE 9000

CMD ["./server"]
