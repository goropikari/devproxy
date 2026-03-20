package tui

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/goropikari/devproxy/internal/config"
)

const refreshInterval = 2 * time.Second

type APIResponse struct {
	Config *config.Config `json:"config"`
	Error  string         `json:"error,omitempty"`
}

type HealthResponse struct {
	Targets map[string]map[string]TargetHealth `json:"targets"`
}

type TargetHealth struct {
	Alive     bool   `json:"alive"`
	LatencyMS int64  `json:"latency_ms"`
	Error     string `json:"error,omitempty"`
}

type Client struct {
	baseURL    string
	httpClient *http.Client
}

func NewClient(baseURL string) *Client {
	return &Client{
		baseURL: baseURL,
		httpClient: &http.Client{
			Timeout: 10 * time.Second,
		},
	}
}

func (c *Client) FetchState() (*config.Config, string, error) {
	resp, err := c.httpClient.Get(c.baseURL + "/api/state")
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, "", fmt.Errorf("state request failed (status %d): %s", resp.StatusCode, string(body))
	}

	var apiResp APIResponse
	if err := json.NewDecoder(resp.Body).Decode(&apiResp); err != nil {
		return nil, "", err
	}
	if apiResp.Config == nil {
		apiResp.Config = &config.Config{Apps: map[string]config.AppConfig{}}
	}
	if apiResp.Config.Apps == nil {
		apiResp.Config.Apps = map[string]config.AppConfig{}
	}
	return apiResp.Config, apiResp.Error, nil
}

func (c *Client) Switch(appName, targetName string) error {
	payload := map[string]string{
		"app_name": appName,
		"target":   targetName,
	}
	data, _ := json.Marshal(payload)

	resp, err := c.httpClient.Post(c.baseURL+"/api/switch", "application/json", bytes.NewBuffer(data))
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("switch failed (status %d): %s", resp.StatusCode, string(body))
	}
	return nil
}

func (c *Client) AddApp(appName string, appCfg config.AppConfig) error {
	payload := map[string]interface{}{
		"app_name": appName,
		"config":   appCfg,
	}
	data, _ := json.Marshal(payload)
	resp, err := c.httpClient.Post(c.baseURL+"/api/apps", "application/json", bytes.NewBuffer(data))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("add app failed (status %d): %s", resp.StatusCode, string(body))
	}
	return nil
}

func (c *Client) AddTarget(appName string, target config.Target) error {
	payload := map[string]interface{}{
		"app_name": appName,
		"target":   target,
	}
	data, _ := json.Marshal(payload)
	resp, err := c.httpClient.Post(c.baseURL+"/api/targets", "application/json", bytes.NewBuffer(data))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("add target failed (status %d): %s", resp.StatusCode, string(body))
	}
	return nil
}

func (c *Client) DeleteApp(appName string) error {
	payload := map[string]string{"app_name": appName}
	data, _ := json.Marshal(payload)
	req, err := http.NewRequest(http.MethodDelete, c.baseURL+"/api/apps", bytes.NewBuffer(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("delete app failed (status %d): %s", resp.StatusCode, string(body))
	}
	return nil
}

func (c *Client) DeleteTarget(appName, targetName string) error {
	payload := map[string]string{
		"app_name":    appName,
		"target_name": targetName,
	}
	data, _ := json.Marshal(payload)
	req, err := http.NewRequest(http.MethodDelete, c.baseURL+"/api/targets", bytes.NewBuffer(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("delete target failed (status %d): %s", resp.StatusCode, string(body))
	}
	return nil
}

func (c *Client) RenameApp(oldName, newName string) error {
	payload := map[string]string{"old_name": oldName, "new_name": newName}
	data, _ := json.Marshal(payload)
	resp, err := c.httpClient.Post(c.baseURL+"/api/apps/rename", "application/json", bytes.NewBuffer(data))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("rename app failed (status %d): %s", resp.StatusCode, string(body))
	}
	return nil
}

func (c *Client) RenameTarget(appName, oldName, newName string) error {
	payload := map[string]string{"app_name": appName, "old_name": oldName, "new_name": newName}
	data, _ := json.Marshal(payload)
	resp, err := c.httpClient.Post(c.baseURL+"/api/targets/rename", "application/json", bytes.NewBuffer(data))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("rename target failed (status %d): %s", resp.StatusCode, string(body))
	}
	return nil
}

func (c *Client) SetAppOrder(order []string) error {
	payload := map[string]interface{}{"app_order": order}
	data, _ := json.Marshal(payload)
	resp, err := c.httpClient.Post(c.baseURL+"/api/apps/order", "application/json", bytes.NewBuffer(data))
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("set app order failed (status %d): %s", resp.StatusCode, string(body))
	}
	return nil
}

func (c *Client) WaitForUpdate(ctx context.Context) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/api/events", nil)
	if err != nil {
		return err
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("events request failed (status %d): %s", resp.StatusCode, string(body))
	}

	scanner := bufio.NewScanner(resp.Body)
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(line, "data:") {
			return nil
		}
	}
	if scanner.Err() != nil {
		return scanner.Err()
	}
	return io.EOF
}

func (c *Client) FetchHealth() (map[string]map[string]TargetHealth, error) {
	resp, err := c.httpClient.Get(c.baseURL + "/api/health")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("health request failed (status %d): %s", resp.StatusCode, string(body))
	}

	var healthResp HealthResponse
	if err := json.NewDecoder(resp.Body).Decode(&healthResp); err != nil {
		return nil, err
	}
	if healthResp.Targets == nil {
		healthResp.Targets = map[string]map[string]TargetHealth{}
	}
	return healthResp.Targets, nil
}

type stateMsg struct {
	cfg       *config.Config
	serverErr string
	err       error
	health    map[string]map[string]TargetHealth
}

type switchMsg struct{ err error }

type addAppMsg struct{ err error }

type addTargetMsg struct{ err error }

type deleteAppMsg struct{ err error }

type deleteTargetMsg struct{ err error }

type renameAppMsg struct{ err error }

type renameTargetMsg struct{ err error }

type setAppOrderMsg struct{ err error }

type sseUpdateMsg struct{}

type sseErrMsg struct {
	err error
}

type pollMsg time.Time

type reconnectMsg time.Time

type mode int

const (
	modeNormal mode = iota
	modeAddApp
	modeAddTarget
	modeRenameApp
	modeRenameTarget
	modeConfirm
	modeSearch
	modeHelp
)

type model struct {
	client       *Client
	baseURL      string
	cfg          *config.Config
	apps         []string
	selectedApp  int
	targetCursor map[string]int
	serverErr    string
	errMsg       string
	width        int
	height       int
	switching    bool

	mode       mode
	formInputs []textinput.Model
	formFocus  int
	formErr    string

	confirmAction string
	confirmApp    string
	confirmTarget string

	renameApp    string
	renameTarget string

	appSearch   string
	searchInput textinput.Model
	health      map[string]map[string]TargetHealth
}

func Run(baseURL string) error {
	searchInput := textinput.New()
	searchInput.Placeholder = "search app..."
	searchInput.CharLimit = 128
	searchInput.Width = 36

	m := model{
		client:       NewClient(baseURL),
		baseURL:      baseURL,
		cfg:          &config.Config{Apps: map[string]config.AppConfig{}},
		targetCursor: map[string]int{},
		searchInput:  searchInput,
		health:       map[string]map[string]TargetHealth{},
	}
	p := tea.NewProgram(m, tea.WithAltScreen())
	_, err := p.Run()
	return err
}

func (m model) Init() tea.Cmd {
	return tea.Batch(fetchStateCmd(m.client), watchEventsCmd(m.client), pollCmd())
}

func fetchStateCmd(c *Client) tea.Cmd {
	return func() tea.Msg {
		cfg, serverErr, err := c.FetchState()
		if err != nil {
			return stateMsg{cfg: cfg, serverErr: serverErr, err: err}
		}
		health, healthErr := c.FetchHealth()
		if healthErr != nil {
			health = map[string]map[string]TargetHealth{}
		}
		return stateMsg{cfg: cfg, serverErr: serverErr, err: nil, health: health}
	}
}

func pollCmd() tea.Cmd {
	return tea.Tick(refreshInterval, func(t time.Time) tea.Msg {
		return pollMsg(t)
	})
}

func reconnectCmd() tea.Cmd {
	return tea.Tick(refreshInterval, func(t time.Time) tea.Msg {
		return reconnectMsg(t)
	})
}

func watchEventsCmd(c *Client) tea.Cmd {
	return func() tea.Msg {
		err := c.WaitForUpdate(context.Background())
		if err != nil {
			return sseErrMsg{err: err}
		}
		return sseUpdateMsg{}
	}
}

func switchCmd(c *Client, app, target string) tea.Cmd {
	return func() tea.Msg {
		return switchMsg{err: c.Switch(app, target)}
	}
}

func addAppCmd(c *Client, appName string, appCfg config.AppConfig) tea.Cmd {
	return func() tea.Msg {
		return addAppMsg{err: c.AddApp(appName, appCfg)}
	}
}

func addTargetCmd(c *Client, appName string, target config.Target) tea.Cmd {
	return func() tea.Msg {
		return addTargetMsg{err: c.AddTarget(appName, target)}
	}
}

func deleteAppCmd(c *Client, appName string) tea.Cmd {
	return func() tea.Msg {
		return deleteAppMsg{err: c.DeleteApp(appName)}
	}
}

func deleteTargetCmd(c *Client, appName, targetName string) tea.Cmd {
	return func() tea.Msg {
		return deleteTargetMsg{err: c.DeleteTarget(appName, targetName)}
	}
}

func renameAppCmd(c *Client, oldName, newName string) tea.Cmd {
	return func() tea.Msg {
		return renameAppMsg{err: c.RenameApp(oldName, newName)}
	}
}

func renameTargetCmd(c *Client, appName, oldName, newName string) tea.Cmd {
	return func() tea.Msg {
		return renameTargetMsg{err: c.RenameTarget(appName, oldName, newName)}
	}
}

func setAppOrderCmd(c *Client, order []string) tea.Cmd {
	return func() tea.Msg {
		return setAppOrderMsg{err: c.SetAppOrder(order)}
	}
}

func (m model) updateConfirmKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "y", "enter":
		return m.executeConfirm()
	case "n", "ctrl+c", "f2":
		m.mode = modeNormal
		m.confirmAction = ""
		m.confirmApp = ""
		m.confirmTarget = ""
		return m, nil
	}
	return m, nil
}

func (m model) updateSearchKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "enter", "esc", "ctrl+c", "f2":
		m.mode = modeNormal
		m.searchInput.Blur()
		return m, nil
	case "ctrl+u":
		m.searchInput.SetValue("")
		m.appSearch = ""
		m.syncApps()
		return m, nil
	default:
		var cmd tea.Cmd
		m.searchInput, cmd = m.searchInput.Update(msg)
		m.appSearch = strings.TrimSpace(m.searchInput.Value())
		m.syncApps()
		return m, cmd
	}
}

func (m model) updateHelpKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "?", "esc", "ctrl+c", "f2", "q":
		m.mode = modeNormal
		return m, nil
	}
	return m, nil
}

func (m model) executeConfirm() (tea.Model, tea.Cmd) {
	app := m.confirmApp
	target := m.confirmTarget
	action := m.confirmAction
	m.mode = modeNormal
	m.confirmAction = ""
	m.confirmApp = ""
	m.confirmTarget = ""

	switch action {
	case "delete-app":
		return m, deleteAppCmd(m.client, app)
	case "delete-target":
		return m, deleteTargetCmd(m.client, app, target)
	default:
		return m, nil
	}
}

func (m model) renderConfirm() string {
	titleStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("11"))
	boxStyle := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Padding(1, 2)

	title := "Confirm"
	body := ""
	switch m.confirmAction {
	case "delete-app":
		title = "Delete App"
		body = fmt.Sprintf("Delete app '%s'?", m.confirmApp)
	case "delete-target":
		title = "Delete Target"
		body = fmt.Sprintf("Delete target '%s' from app '%s'?", m.confirmTarget, m.confirmApp)
	}

	lines := []string{
		titleStyle.Render(title),
		"",
		body,
		"",
		"y/enter confirm  n/ctrl+c/f2 cancel",
	}
	return boxStyle.Render(strings.Join(lines, "\n"))
}

func newAddAppForm() []textinput.Model {
	inputs := make([]textinput.Model, 2)
	inputs[0] = textinput.New()
	inputs[0].Placeholder = "my-service"
	inputs[0].CharLimit = 64
	inputs[0].Width = 30
	inputs[0].Focus()
	inputs[1] = textinput.New()
	inputs[1].Placeholder = "8080"
	inputs[1].CharLimit = 5
	inputs[1].Width = 10
	return inputs
}

func newAddTargetForm() []textinput.Model {
	inputs := make([]textinput.Model, 3)
	inputs[0] = textinput.New()
	inputs[0].Placeholder = "production"
	inputs[0].CharLimit = 64
	inputs[0].Width = 30
	inputs[0].Focus()
	inputs[1] = textinput.New()
	inputs[1].Placeholder = "127.0.0.1"
	inputs[1].CharLimit = 128
	inputs[1].Width = 30
	inputs[2] = textinput.New()
	inputs[2].Placeholder = "8080"
	inputs[2].CharLimit = 5
	inputs[2].Width = 10
	return inputs
}

func newRenameForm(currentName string) []textinput.Model {
	inputs := make([]textinput.Model, 1)
	inputs[0] = textinput.New()
	inputs[0].Placeholder = "new-name"
	inputs[0].SetValue(currentName)
	inputs[0].CharLimit = 64
	inputs[0].Width = 30
	inputs[0].Focus()
	return inputs
}

func (m model) updateFormKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c", "f2":
		m.mode = modeNormal
		m.formInputs = nil
		m.formErr = ""
		return m, nil
	case "tab", "down":
		m.formInputs[m.formFocus].Blur()
		m.formFocus = (m.formFocus + 1) % len(m.formInputs)
		m.formInputs[m.formFocus].Focus()
		return m, textinput.Blink
	case "shift+tab", "up":
		m.formInputs[m.formFocus].Blur()
		m.formFocus = (m.formFocus - 1 + len(m.formInputs)) % len(m.formInputs)
		m.formInputs[m.formFocus].Focus()
		return m, textinput.Blink
	case "enter":
		if m.formFocus < len(m.formInputs)-1 {
			m.formInputs[m.formFocus].Blur()
			m.formFocus++
			m.formInputs[m.formFocus].Focus()
			return m, textinput.Blink
		}
		return m.submitForm()
	default:
		var cmd tea.Cmd
		m.formInputs[m.formFocus], cmd = m.formInputs[m.formFocus].Update(msg)
		return m, cmd
	}
}

func (m model) submitForm() (tea.Model, tea.Cmd) {
	switch m.mode {
	case modeAddApp:
		name := strings.TrimSpace(m.formInputs[0].Value())
		portStr := strings.TrimSpace(m.formInputs[1].Value())
		if name == "" {
			m.formErr = "app name is required"
			return m, nil
		}
		port, err := strconv.Atoi(portStr)
		if err != nil || port <= 0 || port > 65535 {
			m.formErr = "listen port must be 1-65535"
			return m, nil
		}
		if m.cfg != nil {
			for existingName, app := range m.cfg.Apps {
				if app.ListenPort == port {
					m.formErr = fmt.Sprintf("port %d is already used by %s", port, existingName)
					return m, nil
				}
			}
		}
		return m, addAppCmd(m.client, name, config.AppConfig{ListenPort: port})
	case modeAddTarget:
		if len(m.apps) == 0 {
			m.mode = modeNormal
			m.formInputs = nil
			return m, nil
		}
		appName := m.apps[m.selectedApp]
		targetName := strings.TrimSpace(m.formInputs[0].Value())
		host := strings.TrimSpace(m.formInputs[1].Value())
		portStr := strings.TrimSpace(m.formInputs[2].Value())
		if targetName == "" {
			m.formErr = "target name is required"
			return m, nil
		}
		if host == "" {
			m.formErr = "host is required"
			return m, nil
		}
		port, err := strconv.Atoi(portStr)
		if err != nil || port <= 0 || port > 65535 {
			m.formErr = "port must be 1-65535"
			return m, nil
		}
		return m, addTargetCmd(m.client, appName, config.Target{Name: targetName, Host: host, Port: port})
	case modeRenameApp:
		newName := strings.TrimSpace(m.formInputs[0].Value())
		if newName == "" {
			m.formErr = "name is required"
			return m, nil
		}
		if newName == m.renameApp {
			m.mode = modeNormal
			return m, nil
		}
		return m, renameAppCmd(m.client, m.renameApp, newName)
	case modeRenameTarget:
		newName := strings.TrimSpace(m.formInputs[0].Value())
		if newName == "" {
			m.formErr = "name is required"
			return m, nil
		}
		if newName == m.renameTarget {
			m.mode = modeNormal
			return m, nil
		}
		return m, renameTargetCmd(m.client, m.renameApp, m.renameTarget, newName)
	}
	return m, nil
}

func (m model) renderForm() string {
	titleStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("12"))
	errStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("9"))
	labelStyle := lipgloss.NewStyle().Width(14).Foreground(lipgloss.Color("7"))
	boxStyle := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Padding(1, 2)
	hintStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("8"))

	var title string
	var labels []string
	switch m.mode {
	case modeAddApp:
		title = "New App"
		labels = []string{"App Name", "Listen Port"}
	case modeAddTarget:
		app := ""
		if len(m.apps) > 0 && m.selectedApp < len(m.apps) {
			app = m.apps[m.selectedApp]
		}
		title = fmt.Sprintf("New Target  →  %s", app)
		labels = []string{"Target Name", "Host", "Port"}
	case modeRenameApp:
		title = fmt.Sprintf("Rename App: %s", m.renameApp)
		labels = []string{"New Name"}
	case modeRenameTarget:
		title = fmt.Sprintf("Rename Target: %s", m.renameTarget)
		labels = []string{"New Name"}
	}

	// modeAddApp 用: 使用中 listen_port 一覧を収集
	var usedPorts []string
	if m.mode == modeAddApp && m.cfg != nil {
		ports := make([]int, 0, len(m.cfg.Apps))
		for _, app := range m.cfg.Apps {
			ports = append(ports, app.ListenPort)
		}
		sort.Ints(ports)
		for _, p := range ports {
			usedPorts = append(usedPorts, strconv.Itoa(p))
		}
	}

	lines := []string{titleStyle.Render(title), ""}
	if m.formErr != "" {
		lines = append(lines, errStyle.Render("✗ "+m.formErr), "")
	}
	for i, input := range m.formInputs {
		lines = append(lines, labelStyle.Render(labels[i])+input.View())
		// Listen Port フィールド直下に使用中ポートを表示
		if m.mode == modeAddApp && labels[i] == "Listen Port" && len(usedPorts) > 0 {
			lines = append(lines, hintStyle.Render("  used: "+strings.Join(usedPorts, ", ")))
		}
	}
	lines = append(lines, "", "tab/↓ next  shift+tab/↑ prev  enter submit  ctrl+c/f2 cancel")
	return boxStyle.Render(strings.Join(lines, "\n"))
}

func (m model) renderHelp() string {
	titleStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("12"))
	labelStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	boxStyle := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Padding(1, 2)

	lines := []string{
		titleStyle.Render("Keybindings"),
		"",
		"a             add app",
		"t             add target (selected app)",
		"E             rename app (selected)",
		"e             rename target (selected)",
		"x             delete target (selected)",
		"X             delete app (selected)",
		"/             search apps",
		"ctrl+u        clear app search",
		"r             refresh",
		"K             move app up",
		"J             move app down",
		"",
		labelStyle.Render("Form mode:"),
		"tab/shift+tab move focus",
		"enter         submit",
		"ctrl+c/f2     cancel form",
		"",
		labelStyle.Render("Confirm mode:"),
		"y/enter       confirm",
		"n/ctrl+c/f2   cancel",
		"",
		labelStyle.Render("close: ? / esc / q"),
	}

	return boxStyle.Render(strings.Join(lines, "\n"))
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil
	case pollMsg:
		return m, tea.Batch(fetchStateCmd(m.client), pollCmd())
	case reconnectMsg:
		return m, watchEventsCmd(m.client)
	case sseUpdateMsg:
		return m, tea.Batch(fetchStateCmd(m.client), watchEventsCmd(m.client))
	case sseErrMsg:
		m.errMsg = "event stream disconnected, reconnecting..."
		return m, reconnectCmd()
	case stateMsg:
		if msg.err != nil {
			m.errMsg = msg.err.Error()
			return m, nil
		}
		m.cfg = msg.cfg
		m.serverErr = msg.serverErr
		m.health = msg.health
		if m.mode == modeNormal {
			m.errMsg = ""
		}
		m.syncApps()
		return m, nil
	case switchMsg:
		m.switching = false
		if msg.err != nil {
			m.errMsg = msg.err.Error()
			return m, nil
		}
		m.errMsg = ""
		return m, fetchStateCmd(m.client)
	case addAppMsg:
		if msg.err != nil {
			m.formErr = msg.err.Error()
			return m, nil
		}
		m.mode = modeNormal
		m.formInputs = nil
		m.formErr = ""
		return m, fetchStateCmd(m.client)
	case addTargetMsg:
		if msg.err != nil {
			m.formErr = msg.err.Error()
			return m, nil
		}
		m.mode = modeNormal
		m.formInputs = nil
		m.formErr = ""
		return m, fetchStateCmd(m.client)
	case deleteAppMsg:
		if msg.err != nil {
			m.errMsg = msg.err.Error()
			return m, nil
		}
		m.errMsg = ""
		return m, fetchStateCmd(m.client)
	case deleteTargetMsg:
		if msg.err != nil {
			m.errMsg = msg.err.Error()
			return m, nil
		}
		m.errMsg = ""
		return m, fetchStateCmd(m.client)
	case renameAppMsg:
		if msg.err != nil {
			m.formErr = msg.err.Error()
			return m, nil
		}
		m.mode = modeNormal
		m.formInputs = nil
		m.formErr = ""
		return m, fetchStateCmd(m.client)
	case renameTargetMsg:
		if msg.err != nil {
			m.formErr = msg.err.Error()
			return m, nil
		}
		m.mode = modeNormal
		m.formInputs = nil
		m.formErr = ""
		return m, fetchStateCmd(m.client)
	case setAppOrderMsg:
		if msg.err != nil {
			m.errMsg = msg.err.Error()
			return m, nil
		}
		return m, fetchStateCmd(m.client)
	case tea.KeyMsg:
		if m.mode == modeSearch {
			return m.updateSearchKey(msg)
		}
		if m.mode == modeHelp {
			return m.updateHelpKey(msg)
		}
		if m.mode == modeConfirm {
			return m.updateConfirmKey(msg)
		}
		if m.mode != modeNormal {
			return m.updateFormKey(msg)
		}
		switch msg.String() {
		case "ctrl+c", "q":
			return m, tea.Quit
		case "r":
			return m, fetchStateCmd(m.client)
		case "?":
			m.mode = modeHelp
			return m, nil
		case "/":
			m.mode = modeSearch
			m.searchInput.SetValue(m.appSearch)
			m.searchInput.CursorEnd()
			m.searchInput.Focus()
			return m, textinput.Blink
		case "ctrl+u":
			if m.appSearch != "" {
				m.appSearch = ""
				m.searchInput.SetValue("")
				m.syncApps()
			}
			return m, nil
		case "up", "k":
			m.moveApp(-1)
			return m, nil
		case "down", "j":
			m.moveApp(1)
			return m, nil
		case "K":
			return m.moveAppOrder(-1)
		case "J":
			return m.moveAppOrder(1)
		case "left", "h":
			m.moveTarget(-1)
			return m, nil
		case "right", "l":
			m.moveTarget(1)
			return m, nil
		case "enter", " ":
			app, target, ok := m.currentSelection()
			if !ok {
				return m, nil
			}
			m.switching = true
			return m, switchCmd(m.client, app, target)
		case "a":
			m.mode = modeAddApp
			m.formInputs = newAddAppForm()
			m.formFocus = 0
			m.formErr = ""
			return m, textinput.Blink
		case "t":
			if len(m.apps) == 0 {
				return m, nil
			}
			m.mode = modeAddTarget
			m.formInputs = newAddTargetForm()
			m.formFocus = 0
			m.formErr = ""
			return m, textinput.Blink
		case "E":
			if len(m.apps) == 0 {
				m.errMsg = "no app selected"
				return m, nil
			}
			m.mode = modeRenameApp
			m.renameApp = m.apps[m.selectedApp]
			m.formInputs = newRenameForm(m.renameApp)
			m.formFocus = 0
			m.formErr = ""
			return m, textinput.Blink
		case "e":
			app, target, ok := m.currentSelection()
			if !ok {
				m.errMsg = "no target selected"
				return m, nil
			}
			m.mode = modeRenameTarget
			m.renameApp = app
			m.renameTarget = target
			m.formInputs = newRenameForm(target)
			m.formFocus = 0
			m.formErr = ""
			return m, textinput.Blink
		case "x":
			app, target, ok := m.currentSelection()
			if !ok {
				m.errMsg = "no target selected"
				return m, nil
			}
			m.mode = modeConfirm
			m.confirmAction = "delete-target"
			m.confirmApp = app
			m.confirmTarget = target
			return m, nil
		case "X":
			if len(m.apps) == 0 {
				m.errMsg = "no app selected"
				return m, nil
			}
			m.mode = modeConfirm
			m.confirmAction = "delete-app"
			m.confirmApp = m.apps[m.selectedApp]
			m.confirmTarget = ""
			return m, nil
		}
	}
	// フォームモード時、未処理メッセージ（textinput.BlinkMsg 等）をフォーカス中の入力へ渡す
	if m.mode != modeNormal && len(m.formInputs) > 0 {
		var cmd tea.Cmd
		m.formInputs[m.formFocus], cmd = m.formInputs[m.formFocus].Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m *model) syncApps() {
	previousApp := ""
	if len(m.apps) > 0 && m.selectedApp >= 0 && m.selectedApp < len(m.apps) {
		previousApp = m.apps[m.selectedApp]
	}

	m.apps = m.apps[:0]
	query := strings.ToLower(strings.TrimSpace(m.appSearch))

	if query == "" {
		// 検索中ではない場合は AppOrder に従う
		for _, app := range m.cfg.AppOrder {
			if _, exists := m.cfg.Apps[app]; exists {
				m.apps = append(m.apps, app)
			}
		}
		// AppOrder に含まれていないアプリ（もしあれば）を最後に追加
		for app := range m.cfg.Apps {
			found := false
			for _, orderedApp := range m.cfg.AppOrder {
				if app == orderedApp {
					found = true
					break
				}
			}
			if !found {
				m.apps = append(m.apps, app)
			}
		}
		if len(m.cfg.AppOrder) == 0 {
			sort.Strings(m.apps)
		}
	} else {
		// 検索中の場合はフィルタリングしてアルファベット順
		for app := range m.cfg.Apps {
			if strings.Contains(strings.ToLower(app), query) {
				m.apps = append(m.apps, app)
			}
		}
		sort.Strings(m.apps)
	}

	if len(m.apps) == 0 {
		m.selectedApp = 0
		return
	}

	if previousApp != "" {
		for i, app := range m.apps {
			if app == previousApp {
				m.selectedApp = i
				m.ensureTargetCursor(app)
				return
			}
		}
	}

	if m.selectedApp >= len(m.apps) {
		m.selectedApp = len(m.apps) - 1
	}
	if m.selectedApp < 0 {
		m.selectedApp = 0
	}
	m.ensureTargetCursor(m.apps[m.selectedApp])
}

func (m *model) ensureTargetCursor(app string) {
	appCfg, ok := m.cfg.Apps[app]
	if !ok || len(appCfg.Targets) == 0 {
		m.targetCursor[app] = 0
		return
	}

	idx, exists := m.targetCursor[app]
	if !exists {
		idx = 0
		for i, t := range appCfg.Targets {
			if t.Name == appCfg.ActiveTarget {
				idx = i
				break
			}
		}
		m.targetCursor[app] = idx
		return
	}

	if idx >= len(appCfg.Targets) {
		m.targetCursor[app] = len(appCfg.Targets) - 1
	}
	if idx < 0 {
		m.targetCursor[app] = 0
	}
}

func (m *model) moveApp(delta int) {
	if len(m.apps) == 0 {
		return
	}
	m.selectedApp += delta
	if m.selectedApp < 0 {
		m.selectedApp = 0
	}
	if m.selectedApp >= len(m.apps) {
		m.selectedApp = len(m.apps) - 1
	}
	m.ensureTargetCursor(m.apps[m.selectedApp])
}

func (m model) moveAppOrder(delta int) (tea.Model, tea.Cmd) {
	if m.appSearch != "" || len(m.apps) <= 1 {
		return m, nil
	}

	newIdx := m.selectedApp + delta
	if newIdx < 0 || newIdx >= len(m.apps) {
		return m, nil
	}

	// Swap in m.apps
	m.apps[m.selectedApp], m.apps[newIdx] = m.apps[newIdx], m.apps[m.selectedApp]
	m.selectedApp = newIdx

	// Save the order to server
	return m, setAppOrderCmd(m.client, m.apps)
}

func (m *model) moveTarget(delta int) {
	if len(m.apps) == 0 {
		return
	}
	app := m.apps[m.selectedApp]
	appCfg := m.cfg.Apps[app]
	if len(appCfg.Targets) == 0 {
		return
	}
	m.ensureTargetCursor(app)
	idx := m.targetCursor[app] + delta
	if idx < 0 {
		idx = 0
	}
	if idx >= len(appCfg.Targets) {
		idx = len(appCfg.Targets) - 1
	}
	m.targetCursor[app] = idx
}

func (m *model) currentSelection() (string, string, bool) {
	if len(m.apps) == 0 {
		return "", "", false
	}
	app := m.apps[m.selectedApp]
	appCfg := m.cfg.Apps[app]
	if len(appCfg.Targets) == 0 {
		return "", "", false
	}
	m.ensureTargetCursor(app)
	idx := m.targetCursor[app]
	if idx < 0 || idx >= len(appCfg.Targets) {
		return "", "", false
	}
	return app, appCfg.Targets[idx].Name, true
}

func (m model) View() string {
	headerStyle := lipgloss.NewStyle().Bold(true).Padding(0, 1).Foreground(lipgloss.Color("12"))
	header := headerStyle.Render("devproxy tui") + "  " + m.baseURL
	searchStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("8"))
	renderWidth := m.width
	if renderWidth <= 0 {
		renderWidth = 100
	}

	searchLine := "Search (/): "
	if m.mode == modeSearch {
		searchLine += m.searchInput.View()
	} else if m.appSearch != "" {
		searchLine += m.appSearch
	} else {
		searchLine += "(none)"
	}
	searchLine = searchStyle.Render(fitText(searchLine, renderWidth-2))

	if m.mode == modeConfirm {
		return strings.Join([]string{header, searchLine, m.renderConfirm()}, "\n")
	}

	if m.mode == modeHelp {
		return strings.Join([]string{header, searchLine, m.renderHelp()}, "\n")
	}

	if m.mode == modeAddApp || m.mode == modeAddTarget || m.mode == modeRenameApp || m.mode == modeRenameTarget {
		return strings.Join([]string{header, searchLine, m.renderForm()}, "\n")
	}

	warnStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("11"))
	errStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("9"))
	boxStyle := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Padding(0, 1)
	activeStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("10"))
	cursorStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("14"))
	healthUpStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("10"))
	healthDownStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("9"))

	lines := []string{header, searchLine}

	if m.serverErr != "" {
		lines = append(lines, warnStyle.Render("server warning: "+m.serverErr))
	}
	if m.errMsg != "" {
		lines = append(lines, errStyle.Render("error: "+m.errMsg))
	}

	if len(m.apps) == 0 {
		if m.appSearch != "" {
			lines = append(lines, boxStyle.Render("No applications match your search."))
		} else {
			lines = append(lines, boxStyle.Render("No applications configured."))
		}
		lines = append(lines, "Keys: / search | ctrl+u clear-search | a add-app | r refresh | q quit")
		return strings.Join(lines, "\n")
	}

	selectedApp := m.apps[m.selectedApp]
	selectedCfg := m.cfg.Apps[selectedApp]
	m.ensureTargetCursor(selectedApp)

	appLines := make([]string, 0, len(m.apps))
	for i, app := range m.apps {
		prefix := "  "
		if i == m.selectedApp {
			prefix = "> "
		}
		appCfg := m.cfg.Apps[app]
		line := fmt.Sprintf("%s%s (%d)  active=%s", prefix, app, appCfg.ListenPort, appCfg.ActiveTarget)
		appLines = append(appLines, line)
	}
	left := boxStyle.Width(48).Render(strings.Join(appLines, "\n"))

	targetLines := []string{fmt.Sprintf("App: %s", selectedApp)}
	if len(selectedCfg.Targets) == 0 {
		targetLines = append(targetLines, "No targets")
	} else {
		for i, t := range selectedCfg.Targets {
			cursor := "  "
			if m.targetCursor[selectedApp] == i {
				cursor = "> "
			}
			label := fmt.Sprintf("%s%s %s:%d", cursor, t.Name, t.Host, t.Port)
			if appHealth, ok := m.health[selectedApp]; ok {
				if h, ok := appHealth[t.Name]; ok {
					if h.Alive {
						label += " " + healthUpStyle.Render(fmt.Sprintf("[UP %dms]", h.LatencyMS))
					} else {
						label += " " + healthDownStyle.Render("[DOWN]")
					}
				}
			}
			if t.Name == selectedCfg.ActiveTarget {
				label = activeStyle.Render(label + " [active]")
			}
			if m.targetCursor[selectedApp] == i {
				label = cursorStyle.Render(label)
			}
			targetLines = append(targetLines, label)
		}
	}
	if m.switching {
		targetLines = append(targetLines, "")
		targetLines = append(targetLines, "switching...")
	}
	right := boxStyle.Width(52).Render(strings.Join(targetLines, "\n"))

	body := lipgloss.JoinHorizontal(lipgloss.Top, left, right)
	footerItems := []string{"up/down app", "left/right target", "q quit", "? keybind help"}
	footer := renderFooter(renderWidth, footerItems)

	lines = append(lines, body, footer)
	return strings.Join(lines, "\n")
}

func renderFooter(width int, items []string) string {
	if width <= 0 {
		width = 100
	}
	maxWidth := width - 2
	if maxWidth < 24 {
		maxWidth = 24
	}

	lines := []string{}
	current := "Keys:"
	for _, item := range items {
		candidate := current + " " + item
		if current != "Keys:" {
			candidate = current + " | " + item
		}

		if len(candidate) > maxWidth && current != "Keys:" {
			lines = append(lines, current)
			current = item
			continue
		}
		current = candidate
	}
	lines = append(lines, current)
	return strings.Join(lines, "\n")
}

func fitText(s string, max int) string {
	if max <= 0 {
		return s
	}
	if len(s) <= max {
		return s
	}
	if max <= 3 {
		return s[:max]
	}
	return s[:max-3] + "..."
}
