package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sync"

	"github.com/goropikari/devproxy/internal/config"
)

const (
	defaultPort       = "9000"
	targetsFile       = "targets.json"
	envoyTemplateFile = "envoy/envoy.yaml.tmpl"
	envoyConfigFile   = "envoy/envoy.yaml"
)

type Server struct {
	mu     sync.Mutex
	config *config.Config
}

func main() {
	srv := &Server{}
	var err error

	// 設定を読み込み、存在しない場合は空で初期化
	srv.config, err = config.Load(targetsFile)
	if err != nil {
		log.Printf("Warning: %s の読み込みに失敗しました: %v。初期設定で作成します。", targetsFile, err)
		srv.config = &config.Config{
			Apps: make(map[string]config.AppConfig),
		}
	}

	// 初期 Envoy 設定を生成
	if err := srv.regenerateEnvoyConfig(); err != nil {
		log.Fatalf("初期 Envoy 設定の生成に失敗しました: %v", err)
	}

	// ルーティング設定（静的ファイルと API）
	http.Handle("/", http.FileServer(http.Dir("static")))
	http.HandleFunc("/api/state", srv.handleState)
	http.HandleFunc("/api/switch", srv.handleSwitch)
	http.HandleFunc("/api/targets", srv.handleTargets)

	port := os.Getenv("PORT")
	if port == "" {
		port = defaultPort
	}

	log.Printf("コントロールサーバーをポート %s で起動します...", port)
	if err := http.ListenAndServe(":"+port, nil); err != nil {
		log.Fatalf("サーバー起動エラー: %v", err)
	}
}

// Envoy 設定をテンプレートから生成しファイルへ書き出し
func (s *Server) regenerateEnvoyConfig() error {
	if err := os.MkdirAll(filepath.Dir(envoyConfigFile), 0o755); err != nil {
		return err
	}
	return s.config.GenerateEnvoyConfig(envoyTemplateFile, envoyConfigFile)
}

// Envoy サービスを停止させ、docker compose によって再起動をトリガー
func (s *Server) reloadEnvoy() error {
	// ホスト名を環境変数から取得（デフォルト: envoy）
	host := os.Getenv("ENVOY_HOST")
	if host == "" {
		host = "envoy"
	}
	url := fmt.Sprintf("http://%s:9901/quitquitquit", host)

	// Envoy の Admin API を叩いてプロセスを終了させる
	// コンテナは restart: always 設定により自動的に再起動される
	resp, err := http.Post(url, "text/plain", nil)
	if err != nil {
		return fmt.Errorf("envoy 再起動信号の送信に失敗: %v", err)
	}
	defer resp.Body.Close()
	log.Printf("Envoy 停止要求を %s へ送信しました (status %d)", url, resp.StatusCode)
	return nil
}

// API ハンドラー: 現在の状態取得
func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	json.NewEncoder(w).Encode(s.config)
}

// API ハンドラー: 対象ターゲットの切り替え
func (s *Server) handleSwitch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "許可されていないメソッド", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		AppName string `json:"app_name"`
		Target  string `json:"target"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	app, ok := s.config.Apps[req.AppName]
	if !ok {
		http.Error(w, "アプリが見つかりません", http.StatusNotFound)
		return
	}

	// ターゲットが存在するか検証
	found := false
	for _, t := range app.Targets {
		if t.Name == req.Target {
			found = true
			break
		}
	}
	if !found {
		http.Error(w, "ターゲットが見つかりません", http.StatusNotFound)
		return
	}

	// 設定を更新して保存
	app.ActiveTarget = req.Target
	s.config.Apps[req.AppName] = app

	if err := s.config.Save(targetsFile); err != nil {
		log.Printf("設定の保存に失敗: %v", err)
		http.Error(w, "状態の保存に失敗しました", http.StatusInternalServerError)
		return
	}

	// Envoy 設定生成とリロード
	if err := s.regenerateEnvoyConfig(); err != nil {
		log.Printf("Envoy 設定生成エラー: %v", err)
		http.Error(w, "設定生成に失敗しました", http.StatusInternalServerError)
		return
	}

	if err := s.reloadEnvoy(); err != nil {
		log.Printf("Envoy リロードエラー: %v", err)
	}

	json.NewEncoder(w).Encode(s.config)
}

// API ハンドラー: 新規ターゲットの追加
func (s *Server) handleTargets(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "許可されていないメソッド", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		AppName   string        `json:"app_name"`
		NewTarget config.Target `json:"target"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	app, ok := s.config.Apps[req.AppName]
	if !ok {
		http.Error(w, "アプリが見つかりません", http.StatusNotFound)
		return
	}

	// 重複チェック
	for _, t := range app.Targets {
		if t.Name == req.NewTarget.Name {
			http.Error(w, "ターゲットは既に存在します", http.StatusConflict)
			return
		}
	}

	app.Targets = append(app.Targets, req.NewTarget)
	s.config.Apps[req.AppName] = app

	if err := s.config.Save(targetsFile); err != nil {
		http.Error(w, "設定の保存に失敗しました", http.StatusInternalServerError)
		return
	}

	if err := s.regenerateEnvoyConfig(); err != nil {
		http.Error(w, "プロキシ設定の更新に失敗しました", http.StatusInternalServerError)
		return
	}

	if err := s.reloadEnvoy(); err != nil {
		log.Printf("Envoy リロードエラー: %v", err)
	}

	json.NewEncoder(w).Encode(s.config)
}
