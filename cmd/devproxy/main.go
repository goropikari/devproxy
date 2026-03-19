package main

import (
	"bytes"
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
)

type APIResponse struct {
	Config *config.Config `json:"config"`
	Error  string         `json:"error,omitempty"`
}

func main() {
	rootCmd := &cobra.Command{
		Use:           "devproxy",
		Short:         "DevProxy CLI to manage your development proxy",
		SilenceUsage:  false, // エラー時にヘルプ（Usage）を表示しない
		SilenceErrors: false, // エラーメッセージ自体は表示する
	}

	// Persistent Flags (Available to all subcommands)
	rootCmd.PersistentFlags().StringVarP(&baseURL, "url", "u", getEnv("DEVPROXY_URL", "http://localhost:9000"), "Base URL of the control server")
	rootCmd.PersistentFlags().StringVarP(&targetsFile, "file", "f", getEnv("TARGETS_FILE", "conf/targets.json"), "Path to the targets.json file")

	// --- Status Command ---
	statusCmd := &cobra.Command{
		Use:     "status",
		Short:   "Show current proxy status",
		Long:    "Fetch and display the current configuration and active targets from the DevProxy control server.",
		Example: "  devproxy status\n  devproxy status --url http://127.0.0.1:9000",
		RunE: func(cmd *cobra.Command, args []string) error {
			return handleStatus(baseURL)
		},
	}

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

	// --- Add Command ---
	addCmd := &cobra.Command{
		Use:     "add [app] [name] [host] [port]",
		Short:   "Add a new target to an application",
		Long:    "Register a new backend target (host and port) for a specific application.",
		Example: "  devproxy add web_server new_feature host.docker.internal 8080",
		Args:    cobra.ExactArgs(4),
		RunE: func(cmd *cobra.Command, args []string) error {
			port, err := strconv.Atoi(args[3])
			if err != nil {
				return fmt.Errorf("invalid port number: %v", args[3])
			}
			return handleAdd(baseURL, args[0], args[1], args[2], port)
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

	// --- Apps Command ---
	appsCmd := &cobra.Command{
		Use:   "apps",
		Short: "Manage applications",
	}

	appsCreateCmd := &cobra.Command{
		Use:     "create [app_name] [listen_port]",
		Short:   "Create or update an application",
		Example: "  devproxy apps create my_app 30005",
		Args:    cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			port, _ := strconv.Atoi(args[1])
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

	rootCmd.AddCommand(statusCmd, switchCmd, addCmd, validateCmd, appsCmd, tuiCmd)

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

func handleStatus(baseURL string) error {
	resp, err := http.Get(baseURL + "/api/state")
	if err != nil {
		return fmt.Errorf("failed to connect to server: %v", err)
	}
	defer resp.Body.Close()

	var apiResp APIResponse
	if err := json.NewDecoder(resp.Body).Decode(&apiResp); err != nil {
		return fmt.Errorf("error decoding state: %v", err)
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
	payload := map[string]interface{}{
		"app_name": appName,
		"config": config.AppConfig{
			ListenPort: port,
			Targets:    []config.Target{},
		},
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

func handleValidate(path string) error {
	fmt.Printf("Validating %s...\n", path)
	_, err := config.Load(path)
	if err != nil {
		return fmt.Errorf("❌ Validation failed: %v", err)
	}
	fmt.Println("✅ Validation successful: The file format is correct.")
	return nil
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
