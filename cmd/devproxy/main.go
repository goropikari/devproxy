package main

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"text/tabwriter"

	"github.com/goropikari/devproxy/internal/config"
	"github.com/goropikari/devproxy/internal/tui"
	"github.com/spf13/cobra"
)

var (
	baseURL     string
	targetsFile string
	version     = "dev"
)

type APIResponse struct {
	Config *config.Config `json:"config"`
	Error  string         `json:"error,omitempty"`
}

//go:embed agent_usage.txt
var agentUsageText string

func main() {
	rootCmd := &cobra.Command{
		Use:           "devproxy",
		Short:         "DevProxy CLI to manage your development proxy",
		Long:          "DevProxy CLI for humans and AI agents.",
		Example:       "  devproxy agent usage\n  devproxy app create web_server 30000\n  devproxy target add web_server nginx my-nginx 80\n  devproxy switch web_server nginx\n  devproxy status",
		SilenceUsage:  false, // エラー時にヘルプ（Usage）を表示しない
		SilenceErrors: false, // エラーメッセージ自体は表示する
	}

	// Persistent Flags (Available to all subcommands)
	rootCmd.PersistentFlags().StringVarP(&baseURL, "url", "u", getEnv("DEVPROXY_URL", "http://localhost:9000"), "Base URL of the control server")
	rootCmd.PersistentFlags().StringVarP(&targetsFile, "file", "f", getEnv("TARGETS_FILE", "conf/targets.json"), "Path to the targets.json file")

	// --- Status Command ---
	var statusAsJSON bool
	statusCmd := &cobra.Command{
		Use:     "status",
		Short:   "Show current proxy status",
		Long:    "Fetch and display the current configuration and active targets from the DevProxy control server.",
		Example: "  devproxy status\n  devproxy status --json\n  devproxy status --url http://127.0.0.1:9000",
		RunE: func(cmd *cobra.Command, args []string) error {
			return handleStatus(baseURL, statusAsJSON)
		},
	}
	statusCmd.Flags().BoolVar(&statusAsJSON, "json", false, "Print status as JSON for machine parsing")

	// --- Switch Command ---
	switchCmd := &cobra.Command{
		Use:     "switch [app] [target]",
		Short:   "Switch active target for an application",
		Long:    "Change the active routing target for a specific application defined in DevProxy.",
		Example: "  devproxy switch web_server nginx\n  devproxy switch api_server v2",
		Args:    cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return handleSwitch(baseURL, args[0], args[1])
		},
	}

	// --- Validate Command ---
	validateCmd := &cobra.Command{
		Use:     "validate",
		Short:   "Check targets.json format locally",
		Long:    "Perform a local validation of the specified targets.json file to ensure it is syntactically correct and compatible with DevProxy.",
		Example: "  devproxy validate\n  devproxy validate --file conf/my_targets.json",
		RunE: func(cmd *cobra.Command, args []string) error {
			return handleValidate(targetsFile)
		},
		SilenceUsage: true, // エラー時にヘルプ（Usage）を表示しない
	}

	// --- App Command ---
	appsCmd := &cobra.Command{
		Use:   "app",
		Short: "Manage applications",
	}

	appsCreateCmd := &cobra.Command{
		Use:     "create [app_name] [listen_port]",
		Short:   "Create or update an application",
		Long:    "Create a new app or update an existing app. Existing targets/active_target are preserved on update.",
		Example: "  devproxy apps create my_app 30005",
		Args:    cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			port, err := strconv.Atoi(args[1])
			if err != nil {
				return fmt.Errorf("invalid listen_port: %v", args[1])
			}
			return handleAppCreate(baseURL, args[0], port)
		},
	}

	appsRemoveCmd := &cobra.Command{
		Use:     "remove [app_name]",
		Short:   "Remove an application",
		Example: "  devproxy apps remove my_app",
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return handleAppRemove(baseURL, args[0])
		},
	}

	appsCmd.AddCommand(appsCreateCmd, appsRemoveCmd)

	// --- Target Command ---
	targetsCmd := &cobra.Command{
		Use:   "target",
		Short: "Manage targets",
		Long:  "Add/remove backend targets under an application.",
	}

	targetsAddCmd := &cobra.Command{
		Use:     "add [app_name] [target_name] [host] [port]",
		Short:   "Add a backend target",
		Example: "  devproxy targets add web_server nginx my-nginx 80",
		Args:    cobra.ExactArgs(4),
		RunE: func(cmd *cobra.Command, args []string) error {
			port, err := strconv.Atoi(args[3])
			if err != nil {
				return fmt.Errorf("invalid port number: %v", args[3])
			}
			return handleAdd(baseURL, args[0], args[1], args[2], port)
		},
	}

	targetsRemoveCmd := &cobra.Command{
		Use:     "remove [app_name] [target_name]",
		Short:   "Remove a backend target",
		Example: "  devproxy targets remove web_server apache",
		Args:    cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			return handleTargetRemove(baseURL, args[0], args[1])
		},
	}

	targetsCmd.AddCommand(targetsAddCmd, targetsRemoveCmd)

	// --- Agent Command (LLM-oriented guidance) ---
	agentCmd := &cobra.Command{
		Use:   "agent",
		Short: "Commands for AI agent guidance",
		Long:  "Guidance commands that explain deterministic operation flows for LLM-based agents.",
	}

	agentUsageCmd := &cobra.Command{
		Use:   "usage",
		Short: "Show LLM-oriented operation guide",
		Long:  "Print a concise, deterministic guide for AI agents including DevProxy domain concepts (app/target) and Envoy context.",
		Run: func(cmd *cobra.Command, args []string) {
			fmt.Print(agentUsageText)
		},
	}

	agentCmd.AddCommand(agentUsageCmd)

	// --- Version Command ---
	versionCmd := &cobra.Command{
		Use:     "version",
		Short:   "Show devproxy version",
		Long:    "Display the version of devproxy.",
		Example: "  devproxy version",
		Run: func(cmd *cobra.Command, args []string) {
			fmt.Printf("devproxy version %s\n", version)
		},
	}

	// --- TUI Command ---
	tuiCmd := &cobra.Command{
		Use:     "tui",
		Short:   "Start terminal UI",
		Long:    "Start an interactive terminal UI for status view and target switching.",
		Example: "  devproxy tui\n  devproxy tui --url http://127.0.0.1:9000",
		RunE: func(cmd *cobra.Command, args []string) error {
			return tui.Run(baseURL)
		},
	}

	rootCmd.AddCommand(statusCmd, switchCmd, validateCmd, appsCmd, targetsCmd, agentCmd, versionCmd, tuiCmd)

	if err := rootCmd.Execute(); err != nil {
		os.Exit(1)
	}
}

func getEnv(key, fallback string) string {
	if value, ok := os.LookupEnv(key); ok {
		return value
	}
	return fallback
}

func handleStatus(baseURL string, asJSON bool) error {
	apiResp, err := fetchState(baseURL)
	if err != nil {
		return err
	}

	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(apiResp); err != nil {
			return fmt.Errorf("failed to encode state as json: %v", err)
		}
		return nil
	}

	if apiResp.Error != "" {
		fmt.Printf("⚠️  Server Warning: %s\n\n", apiResp.Error)
	}

	if apiResp.Config == nil || len(apiResp.Config.Apps) == 0 {
		fmt.Println("No applications configured.")
		return nil
	}

	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "APP\tPORT\tACTIVE\tTARGETS")
	for name, app := range apiResp.Config.Apps {
		targets := ""
		for i, t := range app.Targets {
			if i > 0 {
				targets += ", "
			}
			targets += fmt.Sprintf("%s(%s:%d)", t.Name, t.Host, t.Port)
		}
		fmt.Fprintf(w, "%s\t%d\t%s\t%s\n", name, app.ListenPort, app.ActiveTarget, targets)
	}
	w.Flush()
	return nil
}

func handleSwitch(baseURL, appName, targetName string) error {
	payload := map[string]string{
		"app_name": appName,
		"target":   targetName,
	}
	return sendRequest(baseURL+"/api/switch", payload)
}

func handleAdd(baseURL, appName, targetName, host string, port int) error {
	payload := map[string]interface{}{
		"app_name": appName,
		"target": config.Target{
			Name: targetName,
			Host: host,
			Port: port,
		},
	}
	return sendRequest(baseURL+"/api/targets", payload)
}

func handleAppCreate(baseURL, appName string, port int) error {
	state, err := fetchState(baseURL)
	if err != nil {
		return err
	}

	appCfg := config.AppConfig{
		ListenPort:   port,
		ActiveTarget: "",
		Targets:      []config.Target{},
	}
	if state.Config != nil {
		if existing, ok := state.Config.Apps[appName]; ok {
			appCfg.ActiveTarget = existing.ActiveTarget
			if existing.Targets != nil {
				appCfg.Targets = append([]config.Target(nil), existing.Targets...)
			}
		}
	}

	payload := map[string]interface{}{
		"app_name": appName,
		"config":   appCfg,
	}
	return sendRequest(baseURL+"/api/apps", payload)
}

func handleAppRemove(baseURL, appName string) error {
	payload := map[string]string{
		"app_name": appName,
	}
	// DELETE メソッドを送信するために sendRequest を微調整するか、個別に実装
	data, _ := json.Marshal(payload)
	req, _ := http.NewRequest(http.MethodDelete, baseURL+"/api/apps", bytes.NewBuffer(data))
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("request failed: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("❌ Failed (status %d): %s", resp.StatusCode, string(body))
	}

	fmt.Println("✅ Success")
	return nil
}

func handleTargetRemove(baseURL, appName, targetName string) error {
	payload := map[string]string{
		"app_name":    appName,
		"target_name": targetName,
	}
	data, _ := json.Marshal(payload)
	req, _ := http.NewRequest(http.MethodDelete, baseURL+"/api/targets", bytes.NewBuffer(data))
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("request failed: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("❌ Failed (status %d): %s", resp.StatusCode, string(body))
	}

	fmt.Println("✅ Success")
	return nil
}

func handleValidate(path string) error {
	fmt.Printf("Validating %s...\n", path)
	_, err := config.Load(path)
	if err != nil {
		return fmt.Errorf("❌ Validation failed: %v", err)
	}
	fmt.Println("✅ Validation successful: The file format is correct.")
	return nil
}

func fetchState(baseURL string) (*APIResponse, error) {
	resp, err := http.Get(baseURL + "/api/state")
	if err != nil {
		return nil, fmt.Errorf("failed to connect to server: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("❌ Failed (status %d): %s", resp.StatusCode, string(body))
	}

	var apiResp APIResponse
	if err := json.NewDecoder(resp.Body).Decode(&apiResp); err != nil {
		return nil, fmt.Errorf("error decoding state: %v", err)
	}

	return &apiResp, nil
}

func sendRequest(url string, payload interface{}) error {
	data, _ := json.Marshal(payload)
	resp, err := http.Post(url, "application/json", bytes.NewBuffer(data))
	if err != nil {
		return fmt.Errorf("request failed: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("❌ Failed (status %d): %s", resp.StatusCode, string(body))
	}

	fmt.Println("✅ Success")
	return nil
}
