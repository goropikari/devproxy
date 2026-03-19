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
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/goropikari/devproxy/internal/config"
)

const refreshInterval = 2 * time.Second

type APIResponse struct {
	Config *config.Config `json:"config"`
	Error  string         `json:"error,omitempty"`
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

type stateMsg struct {
	cfg       *config.Config
	serverErr string
	err       error
}

type switchMsg struct {
	err error
}

type sseUpdateMsg struct{}

type sseErrMsg struct {
	err error
}

type pollMsg time.Time

type reconnectMsg time.Time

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
}

func Run(baseURL string) error {
	m := model{
		client:       NewClient(baseURL),
		baseURL:      baseURL,
		cfg:          &config.Config{Apps: map[string]config.AppConfig{}},
		targetCursor: map[string]int{},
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
		return stateMsg{cfg: cfg, serverErr: serverErr, err: err}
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

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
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
		m.errMsg = ""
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
	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c", "q":
			return m, tea.Quit
		case "r":
			return m, fetchStateCmd(m.client)
		case "up", "k":
			m.moveApp(-1)
			return m, nil
		case "down", "j":
			m.moveApp(1)
			return m, nil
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
		}
	}
	return m, nil
}

func (m *model) syncApps() {
	previousApp := ""
	if len(m.apps) > 0 && m.selectedApp >= 0 && m.selectedApp < len(m.apps) {
		previousApp = m.apps[m.selectedApp]
	}

	m.apps = m.apps[:0]
	for app := range m.cfg.Apps {
		m.apps = append(m.apps, app)
	}
	sort.Strings(m.apps)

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
	warnStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("11"))
	errStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("9"))
	boxStyle := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).Padding(0, 1)
	activeStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("10"))
	cursorStyle := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("14"))

	header := headerStyle.Render("devproxy tui") + "  " + m.baseURL
	lines := []string{header}

	if m.serverErr != "" {
		lines = append(lines, warnStyle.Render("server warning: "+m.serverErr))
	}
	if m.errMsg != "" {
		lines = append(lines, errStyle.Render("error: "+m.errMsg))
	}

	if len(m.apps) == 0 {
		lines = append(lines, boxStyle.Render("No applications configured."))
		lines = append(lines, "Keys: q quit | r refresh")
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
	footer := "Keys: up/down app | left/right target | enter switch | r refresh | q quit"

	lines = append(lines, body, footer)
	return strings.Join(lines, "\n")
}
