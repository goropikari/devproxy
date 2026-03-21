package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/goropikari/devproxy/internal/config"
	"github.com/goropikari/devproxy/internal/domain"
)

var (
	defaultPort       = "9000"
	targetsFile       = "targets.json" // デフォルト値
	envoyTemplateFile = "envoy/envoy.yaml.tmpl"
	envoyConfigFile   = "envoy/envoy.yaml"
)

func init() {
	// 環境変数から設定ファイルのパスを取得できるようにする
	if envPath := os.Getenv("TARGETS_FILE"); envPath != "" {
		targetsFile = envPath
	}
}

type Server struct {
	mu     sync.Mutex
	config *config.Config
	err    error

	subMu       sync.Mutex
	subscribers map[chan struct{}]struct{}
}

type TargetHealth struct {
	Alive     bool   `json:"alive"`
	LatencyMS int64  `json:"latency_ms"`
	Error     string `json:"error,omitempty"`
}

func main() {
	srv := &Server{
		subscribers: make(map[chan struct{}]struct{}),
	}

	// 設定を読み込む
	srv.config, srv.err = config.Load(targetsFile)
	if srv.err != nil {
		log.Printf("Warning: %s の読み込みに失敗しました: %v", targetsFile, srv.err)

		// エラーがあっても、API 操作のために空の設定をメモリ上に保持する
		srv.config = &config.Config{
			Apps:     make(map[string]config.AppConfig),
			AppOrder: []string{},
		}

		// ファイルが存在しないだけならエラーとはみなさない（正常な初期状態）
		if os.IsNotExist(srv.err) {
			srv.err = nil
		}
	}

	// 設定が正常な場合のみ、初期 Envoy 設定を生成
	if srv.err == nil {
		if err := srv.regenerateEnvoyConfig(); err != nil {
			log.Fatalf("初期 Envoy 設定の生成に失敗しました: %v", err)
		}
	} else {
		log.Printf("設定エラーがあるため、Envoy の初期設定生成をスキップします。")
	}

	// ルーティング設定（静的ファイルと API）
	http.Handle("/", http.FileServer(http.Dir("static")))
	http.HandleFunc("/api/state", srv.handleState)
	http.HandleFunc("/api/events", srv.handleEvents)
	http.HandleFunc("/api/switch", srv.handleSwitch)
	http.HandleFunc("/api/targets", srv.handleTargets)
	http.HandleFunc("/api/apps", srv.handleApps)
	http.HandleFunc("/api/apps/rename", srv.handleAppsRename)
	http.HandleFunc("/api/apps/order", srv.handleAppOrder)
	http.HandleFunc("/api/targets/rename", srv.handleTargetsRename)
	http.HandleFunc("/api/health", srv.handleHealth)

	port := os.Getenv("PORT")
	if port == "" {
		port = defaultPort
	}

	log.Printf("コントロールサーバーをポート %s で起動します...", port)
	if err := http.ListenAndServe(":"+port, nil); err != nil {
		log.Fatalf("サーバー起動エラー: %v", err)
	}
}

func (s *Server) subscribe() chan struct{} {
	ch := make(chan struct{}, 1)
	s.subMu.Lock()
	s.subscribers[ch] = struct{}{}
	s.subMu.Unlock()
	return ch
}

func (s *Server) unsubscribe(ch chan struct{}) {
	s.subMu.Lock()
	delete(s.subscribers, ch)
	s.subMu.Unlock()
	close(ch)
}

func (s *Server) broadcastUpdate() {
	s.subMu.Lock()
	defer s.subMu.Unlock()

	for ch := range s.subscribers {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}

// Envoy 設定をテンプレートから生成しファイルへ書き出し
func (s *Server) regenerateEnvoyConfig() error {
	if err := os.MkdirAll(filepath.Dir(envoyConfigFile), 0o755); err != nil {
		return err
	}
	return s.config.GenerateEnvoyConfig(envoyTemplateFile, envoyConfigFile)
}

// Envoy 設定を生成し、Envoy を再起動
func (s *Server) applyConfig() error {
	if err := s.regenerateEnvoyConfig(); err != nil {
		return fmt.Errorf("Envoy 設定生成エラー: %w", err)
	}

	if err := s.reloadEnvoy(); err != nil {
		log.Printf("Warning: Envoy リロードに失敗しました (Envoy が起動していない可能性があります): %v", err)
	}
	return nil
}

// Envoy サービスを停止させ、docker compose によって再起動をトリガー
func (s *Server) reloadEnvoy() error {
	host := os.Getenv("ENVOY_HOST")
	if host == "" {
		host = "devproxy" // compose.yaml のサービス名に合わせる
	}
	url := fmt.Sprintf("http://%s:9901/quitquitquit", host)

	resp, err := http.Post(url, "text/plain", nil)
	if err != nil {
		return fmt.Errorf("envoy (%s) への接続失敗: %v", url, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("envoy がエラーを返しました (status %d): %s", resp.StatusCode, string(body))
	}

	log.Printf("Envoy 停止要求を送信しました。再起動を待機します...")
	return nil
}

// 正常完了時の共通処理: エラークリア → JSON レスポンス送信 → SSE ブロードキャスト
func (s *Server) sendSuccessResponse(w http.ResponseWriter) {
	s.err = nil
	s.sendJSONResponse(w)
	s.broadcastUpdate()
}

// 共通の JSON レスポンス送信処理
func (s *Server) sendJSONResponse(w http.ResponseWriter) {
	var errMsg string
	conf := s.config
	if s.err != nil {
		errMsg = s.err.Error()
	}
	// エラーがあっても frontend が壊れないよう最低限の構造を返す
	if conf == nil {
		conf = &config.Config{Apps: make(map[string]config.AppConfig)}
	}
	if conf.Apps == nil {
		conf.Apps = make(map[string]config.AppConfig)
	}
	if conf.AppOrder == nil {
		conf.AppOrder = []string{}
	}
	for name, app := range conf.Apps {
		if app.Targets == nil {
			app.Targets = []config.Target{}
			conf.Apps[name] = app
		}
	}

	response := struct {
		Config *config.Config `json:"config"`
		Error  string         `json:"error,omitempty"`
	}{
		Config: conf,
		Error:  errMsg,
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate, proxy-revalidate")
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("Expires", "0")
	json.NewEncoder(w).Encode(response)
}

// API ハンドラー: 現在の状態取得
func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	updated := false

	// ディスクから最新の設定を読み直す
	cfg, err := config.Load(targetsFile)
	if err != nil {
		if !os.IsNotExist(err) {
			if s.err == nil || s.err.Error() != err.Error() {
				log.Printf("Warning: %s の読み取りに失敗: %v", targetsFile, err)
			}
			s.err = err
		}
	} else {
		// 以前の設定と比較して変更があれば、Envoy 設定を更新
		// メモリ上の構造体を JSON 化して比較する
		oldJSON, _ := json.Marshal(s.config)
		newJSON, _ := json.Marshal(cfg)

		if string(oldJSON) != string(newJSON) {
			log.Printf("ディスク上の設定変更を検知しました (JSON 内容の差分あり)。Envoy を更新します...")
			s.config = cfg
			if err := s.applyConfig(); err != nil {
				log.Printf("自動更新適用エラー: %v", err)
				s.err = err
			} else {
				log.Printf("自動更新が正常に適用されました")
				s.err = nil
				updated = true
			}
		} else {
			// 内容が同じでも、直前にエラーがあった場合はクリア
			if s.err != nil {
				log.Printf("設定エラーが解消されました")
				s.err = nil
			}
			s.config = cfg // 必要に応じてポインタを更新
		}
	}

	s.sendJSONResponse(w)
	if updated {
		s.broadcastUpdate()
	}
}

func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "許可されていないメソッド", http.StatusMethodNotAllowed)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Connection", "keep-alive")

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	ch := s.subscribe()
	defer s.unsubscribe(ch)

	fmt.Fprint(w, ": connected\n\n")
	flusher.Flush()

	for {
		select {
		case <-r.Context().Done():
			return
		case <-ch:
			fmt.Fprint(w, "data: update\n\n")
			flusher.Flush()
		}
	}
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

	if s.config == nil {
		s.config = &config.Config{Apps: make(map[string]config.AppConfig)}
	}
	if s.config.Apps == nil {
		s.config.Apps = make(map[string]config.AppConfig)
	}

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
	if err := s.applyConfig(); err != nil {
		log.Printf("ApplyConfig エラー: %v", err)
		http.Error(w, "プロキシ設定の更新に失敗しました", http.StatusInternalServerError)
		return
	}

	s.sendSuccessResponse(w)
}

// API ハンドラー: 新規ターゲットの追加
func (s *Server) handleTargets(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		var req struct {
			AppName   string        `json:"app_name"`
			NewTarget config.Target `json:"target"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		if _, err := domain.NewTargetName(req.NewTarget.Name); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		s.mu.Lock()
		defer s.mu.Unlock()

		if s.config == nil {
			s.config = &config.Config{Apps: make(map[string]config.AppConfig)}
		}
		if s.config.Apps == nil {
			s.config.Apps = make(map[string]config.AppConfig)
		}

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

		if err := s.applyConfig(); err != nil {
			log.Printf("ApplyConfig エラー: %v", err)
			http.Error(w, "プロキシ設定の更新に失敗しました", http.StatusInternalServerError)
			return
		}

		s.sendSuccessResponse(w)
		return
	}

	if r.Method == http.MethodDelete {
		var req struct {
			AppName    string `json:"app_name"`
			TargetName string `json:"target_name"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		s.mu.Lock()
		defer s.mu.Unlock()

		if s.config == nil || s.config.Apps == nil {
			http.Error(w, "アプリが見つかりません", http.StatusNotFound)
			return
		}

		app, ok := s.config.Apps[req.AppName]
		if !ok {
			http.Error(w, "アプリが見つかりません", http.StatusNotFound)
			return
		}

		index := -1
		for i, t := range app.Targets {
			if t.Name == req.TargetName {
				index = i
				break
			}
		}
		if index == -1 {
			http.Error(w, "ターゲットが見つかりません", http.StatusNotFound)
			return
		}

		app.Targets = append(app.Targets[:index], app.Targets[index+1:]...)
		if app.ActiveTarget == req.TargetName {
			if len(app.Targets) > 0 {
				app.ActiveTarget = app.Targets[0].Name
			} else {
				app.ActiveTarget = ""
			}
		}
		s.config.Apps[req.AppName] = app

		if err := s.config.Save(targetsFile); err != nil {
			http.Error(w, "設定の保存に失敗しました", http.StatusInternalServerError)
			return
		}

		if err := s.applyConfig(); err != nil {
			log.Printf("ApplyConfig エラー: %v", err)
			http.Error(w, "プロキシ設定の更新に失敗しました", http.StatusInternalServerError)
			return
		}

		s.sendSuccessResponse(w)
		return
	}

	http.Error(w, "許可されていないメソッド", http.StatusMethodNotAllowed)
}

// API ハンドラー: アプリケーションの作成・更新・削除
func (s *Server) handleApps(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodPost {
		var req struct {
			AppName string           `json:"app_name"`
			Config  config.AppConfig `json:"config"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		if _, err := domain.NewAppName(req.AppName); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		if req.Config.Targets == nil {
			req.Config.Targets = []config.Target{}
		}

		s.mu.Lock()
		defer s.mu.Unlock()

		if s.config.Apps == nil {
			s.config.Apps = make(map[string]config.AppConfig)
		}

		// 新規作成の場合のみ、listen_port の重複を検証する
		existingApp, exists := s.config.Apps[req.AppName]
		if !exists || existingApp.ListenPort != req.Config.ListenPort {
			for name, app := range s.config.Apps {
				if name != req.AppName && app.ListenPort == req.Config.ListenPort {
					http.Error(w, fmt.Sprintf("listen port %d は %s で既に使用されています", req.Config.ListenPort, name), http.StatusConflict)
					return
				}
			}
		}

		// 新規作成または更新
		s.config.Apps[req.AppName] = req.Config

		// 新規作成時に AppOrder に追加
		if !exists {
			s.config.AppOrder = append(s.config.AppOrder, req.AppName)
		}

		if err := s.config.Save(targetsFile); err != nil {
			http.Error(w, "設定の保存に失敗しました", http.StatusInternalServerError)
			return
		}

		if err := s.applyConfig(); err != nil {
			log.Printf("ApplyConfig エラー: %v", err)
		}

		s.sendSuccessResponse(w)
		return
	}

	if r.Method == http.MethodDelete {
		var req struct {
			AppName string `json:"app_name"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		s.mu.Lock()
		defer s.mu.Unlock()

		if _, ok := s.config.Apps[req.AppName]; !ok {
			http.Error(w, "アプリが見つかりません", http.StatusNotFound)
			return
		}

		delete(s.config.Apps, req.AppName)

		// AppOrder から削除
		for i, name := range s.config.AppOrder {
			if name == req.AppName {
				s.config.AppOrder = append(s.config.AppOrder[:i], s.config.AppOrder[i+1:]...)
				break
			}
		}

		if err := s.config.Save(targetsFile); err != nil {
			http.Error(w, "設定の保存に失敗しました", http.StatusInternalServerError)
			return
		}

		if err := s.applyConfig(); err != nil {
			log.Printf("ApplyConfig エラー: %v", err)
		}

		s.sendSuccessResponse(w)
		return
	}

	http.Error(w, "許可されていないメソッド", http.StatusMethodNotAllowed)
}

func (s *Server) handleAppsRename(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "許可されていないメソッド", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		OldName string `json:"old_name"`
		NewName string `json:"new_name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	if _, err := domain.NewAppName(req.NewName); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.config.Apps[req.NewName]; exists {
		http.Error(w, "新しいアプリ名は既に使用されています", http.StatusConflict)
		return
	}

	app, exists := s.config.Apps[req.OldName]
	if !exists {
		http.Error(w, "アプリが見つかりません", http.StatusNotFound)
		return
	}

	delete(s.config.Apps, req.OldName)
	s.config.Apps[req.NewName] = app

	// AppOrder の更新
	for i, name := range s.config.AppOrder {
		if name == req.OldName {
			s.config.AppOrder[i] = req.NewName
			break
		}
	}

	if err := s.config.Save(targetsFile); err != nil {
		http.Error(w, "設定の保存に失敗しました", http.StatusInternalServerError)
		return
	}

	if err := s.applyConfig(); err != nil {
		log.Printf("ApplyConfig エラー: %v", err)
	}

	s.sendSuccessResponse(w)
}

func (s *Server) handleTargetsRename(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "許可されていないメソッド", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		AppName string `json:"app_name"`
		OldName string `json:"old_name"`
		NewName string `json:"new_name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	if _, err := domain.NewTargetName(req.NewName); err != nil {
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

	// 新しい名前の重複チェック
	for _, t := range app.Targets {
		if t.Name == req.NewName {
			http.Error(w, "ターゲット名は既に存在します", http.StatusConflict)
			return
		}
	}

	// ターゲットの検索と更新
	found := false
	for i, t := range app.Targets {
		if t.Name == req.OldName {
			app.Targets[i].Name = req.NewName
			found = true
			break
		}
	}

	if !found {
		http.Error(w, "ターゲットが見つかりません", http.StatusNotFound)
		return
	}

	// アクティブターゲット名の更新
	if app.ActiveTarget == req.OldName {
		app.ActiveTarget = req.NewName
	}

	s.config.Apps[req.AppName] = app

	if err := s.config.Save(targetsFile); err != nil {
		http.Error(w, "設定の保存に失敗しました", http.StatusInternalServerError)
		return
	}

	if err := s.applyConfig(); err != nil {
		log.Printf("ApplyConfig エラー: %v", err)
	}

	s.sendSuccessResponse(w)
}

func (s *Server) handleAppOrder(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "許可されていないメソッド", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		AppOrder []string `json:"app_order"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	// 検証: AppOrder に含まれる全アプリが存在するか
	for _, appName := range req.AppOrder {
		if _, exists := s.config.Apps[appName]; !exists {
			http.Error(w, fmt.Sprintf("アプリ '%s' が見つかりません", appName), http.StatusBadRequest)
			return
		}
	}

	s.config.AppOrder = req.AppOrder

	if err := s.config.Save(targetsFile); err != nil {
		http.Error(w, "設定の保存に失敗しました", http.StatusInternalServerError)
		return
	}

	s.sendSuccessResponse(w)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "許可されていないメソッド", http.StatusMethodNotAllowed)
		return
	}

	s.mu.Lock()
	conf := cloneConfig(s.config)
	s.mu.Unlock()

	health := make(map[string]map[string]TargetHealth)
	if conf != nil {
		for appName, app := range conf.Apps {
			if app.Targets == nil {
				continue
			}
			targets := make(map[string]TargetHealth)
			for _, t := range app.Targets {
				targets[t.Name] = checkTargetHealth(t.Host, t.Port, 700*time.Millisecond)
			}
			health[appName] = targets
		}
	}

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate, proxy-revalidate")
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("Expires", "0")
	_ = json.NewEncoder(w).Encode(struct {
		Targets map[string]map[string]TargetHealth `json:"targets"`
	}{
		Targets: health,
	})
}

func checkTargetHealth(host string, port int, timeout time.Duration) TargetHealth {
	address := fmt.Sprintf("%s:%d", host, port)
	start := time.Now()
	conn, err := net.DialTimeout("tcp", address, timeout)
	latency := time.Since(start).Milliseconds()
	if err != nil {
		return TargetHealth{Alive: false, LatencyMS: latency, Error: err.Error()}
	}
	_ = conn.Close()
	return TargetHealth{Alive: true, LatencyMS: latency}
}

func cloneConfig(src *config.Config) *config.Config {
	if src == nil {
		return &config.Config{Apps: make(map[string]config.AppConfig)}
	}
	dst := &config.Config{
		Apps:     make(map[string]config.AppConfig, len(src.Apps)),
		AppOrder: append([]string(nil), src.AppOrder...),
	}
	for name, app := range src.Apps {
		cloned := config.AppConfig{
			ListenPort:   app.ListenPort,
			ActiveTarget: app.ActiveTarget,
		}
		if app.Targets != nil {
			cloned.Targets = append([]config.Target(nil), app.Targets...)
		} else {
			cloned.Targets = []config.Target{}
		}
		dst.Apps[name] = cloned
	}
	return dst
}
