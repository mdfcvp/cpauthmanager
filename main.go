package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/table"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// ─── Screens ──────────────────────────────────────────────────────────────────

type screenID int

const (
	screenConfig screenID = iota
	screenMenu
	screenLoading
	// Account service
	screenPATList
	screenPATCreate
	screenPATDetail
	screenUserInfo
	screenUserInfoEdit
	screenPhoneList
	screenPhoneCreate
	screenAddressList
	screenAddressCreate
	screenAgreementList
	screenHistory
	// Auth management
	screenSearch        // search input before any list
	screenClientList
	screenClientDetail
	screenClientCreate
	screenClientScopes  // manage scopes on a client
	screenClientSecrets // manage secrets on a client
	screenScopeList
	screenScopeCreate
	screenResourceList
	screenResourceCreate
	screenRoleList
	screenRoleCreate
)

// ─── Async messages ───────────────────────────────────────────────────────────

type errMsg struct{ err error }
type userInfoMsg struct{ info *UserInfoResponse }
type patListMsg struct{ pats []TokenDtoResponse }
type patCreatedMsg struct{ token string }
type phoneListMsg struct{ phones []PhoneNumberResponse }
type phoneDoneMsg struct{}
type addressListMsg struct{ addresses []AddressResponse }
type addressDoneMsg struct{}
type agreementListMsg struct{ agreements []AgreementResponse }
type historyMsg struct{ history []UserHistoryResponse }
type genericDoneMsg struct{ msg string }
// Auth management messages
type clientListMsg struct {
	clients    []ClientSummary
	total      int
	query      string
	page       int
}
type clientDetailMsg struct{ client *ClientDto }
type clientDoneMsg struct{ msg string }
type scopeListMsg struct {
	scopes []ApiScopeDto
	total  int
	query  string
	page   int
}
type scopeDoneMsg struct{ msg string }
type resourceListMsg struct {
	resources []ApiResourceDto
	total     int
	query     string
	page      int
}
type resourceDoneMsg struct{ msg string }
type roleListMsg struct {
	roles []AuthRoleDto
	total int
	query string
	page  int
}
type roleDoneMsg struct{ msg string }

// ─── Styles ───────────────────────────────────────────────────────────────────

var (
	stylePrimary   = lipgloss.NewStyle().Foreground(lipgloss.Color("33"))
	styleSecondary = lipgloss.NewStyle().Foreground(lipgloss.Color("240"))
	styleSuccess   = lipgloss.NewStyle().Foreground(lipgloss.Color("42"))
	styleError     = lipgloss.NewStyle().Foreground(lipgloss.Color("196"))
	styleBold      = lipgloss.NewStyle().Bold(true)
	styleTitle     = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("33")).MarginBottom(1)
	styleBorder    = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color("238")).
			Padding(0, 1)
	styleHelp     = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
	styleFocused  = lipgloss.NewStyle().Foreground(lipgloss.Color("33"))
	styleSelected = lipgloss.NewStyle().Foreground(lipgloss.Color("229")).Background(lipgloss.Color("57"))
)

// ─── Model ────────────────────────────────────────────────────────────────────

type Model struct {
	screen screenID
	prev   screenID
	width  int
	height int

	// Config
	cfg       Config
	cfgInputs []textinput.Model
	cfgFocus  int

	// API
	api     *APIClient // account service
	authAPI *APIClient // auth management service

	// Loading
	spinner    spinner.Model
	loadingMsg string

	// Status
	status    string
	statusErr bool

	// Table (shared)
	table table.Model

	// Viewport (unused but imported to keep dep)
	viewport viewport.Model

	// Form inputs (shared across create screens)
	inputs     []textinput.Model
	inputFocus int

	// Account service data
	pats       []TokenDtoResponse
	userInfo   *UserInfoResponse
	phones     []PhoneNumberResponse
	addresses  []AddressResponse
	agreements []AgreementResponse
	history    []UserHistoryResponse

	// Auth management data
	clients    []ClientSummary
	selClient  *ClientDto // full detail of selected client
	scopes     []ApiScopeDto
	resources  []ApiResourceDto
	roles      []AuthRoleDto

	// Search state (shared across auth management lists)
	searchInput   textinput.Model
	searchTarget  screenID // which screen to go to after search
	searchQuery   string   // last executed query
	searchPage    int      // current page (1-based)
	searchTotal   int      // total results from last query

	// PAT detail token
	newToken string

	// Secondary table for sub-lists (e.g. client scopes, client secrets)
	subTable table.Model

	// Menu selection
	menuIdx int
}

var menuItems = []string{
	"── Account Service ──",
	"Personal Access Tokens",
	"User Info",
	"Phone Numbers",
	"Physical Addresses",
	"Agreements",
	"Account History",
	"── Auth Management ──",
	"Clients",
	"API Scopes",
	"API Resources",
	"Roles",
	"─────────────────────",
	"Edit Config",
	"Quit",
}

var menuSeparators = map[string]bool{
	"── Account Service ──": true,
	"── Auth Management ──": true,
	"─────────────────────": true,
}

func initialModel() Model {
	cfg := loadConfig()

	sp := spinner.New()
	sp.Spinner = spinner.Dot
	sp.Style = stylePrimary

	m := Model{
		cfg:     cfg,
		spinner: sp,
	}

	if cfg.ClientID == "" || cfg.ClientSecret == "" {
		m.screen = screenConfig
		m.cfgInputs = makeConfigInputs(cfg)
	} else {
		m.screen = screenMenu
		m.api = NewAPIClient(cfg)
		m.authAPI = newAuthMgmtClient(cfg)
	}
	return m
}

func newAuthMgmtClient(cfg Config) *APIClient {
	authCfg := cfg
	authCfg.BaseURL = cfg.AuthMgmtBaseURL
	if authCfg.BaseURL == "" {
		authCfg.BaseURL = DefaultAuthMgmtBaseURL
	}
	authCfg.Scope = cfg.AuthMgmtScope
	if authCfg.Scope == "" {
		authCfg.Scope = DefaultAuthMgmtScope
	}
	return NewAPIClient(authCfg)
}

// ─── Init ─────────────────────────────────────────────────────────────────────

func (m Model) Init() tea.Cmd {
	return tea.Batch(m.spinner.Tick, textinput.Blink)
}

// ─── Update ───────────────────────────────────────────────────────────────────

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {

	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.resizeTable()
		m.viewport = viewport.New(msg.Width-4, msg.Height-8)
		return m, nil

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd

	case tea.KeyMsg:
		return m.handleKey(msg)

	case errMsg:
		m.status = msg.err.Error()
		m.statusErr = true
		if m.prev == screenMenu || m.prev == 0 {
			m.screen = screenMenu
		} else {
			m.screen = m.prev
		}
		m.resizeTable()
		return m, nil

	case userInfoMsg:
		m.userInfo = msg.info
		m.screen = screenUserInfo
		return m, nil

	case patListMsg:
		m.pats = msg.pats
		m.screen = screenPATList
		m.buildPATTable()
		return m, nil

	case patCreatedMsg:
		m.newToken = msg.token
		m.screen = screenPATDetail
		return m, nil

	case phoneListMsg:
		m.phones = msg.phones
		m.screen = screenPhoneList
		m.buildPhoneTable()
		return m, nil

	case phoneDoneMsg:
		m.status = "Phone saved."
		m.statusErr = false
		return m, fetchPhones(m.api)

	case addressListMsg:
		m.addresses = msg.addresses
		m.screen = screenAddressList
		m.buildAddressTable()
		return m, nil

	case addressDoneMsg:
		m.status = "Address saved."
		m.statusErr = false
		return m, fetchAddresses(m.api)

	case agreementListMsg:
		m.agreements = msg.agreements
		m.screen = screenAgreementList
		m.buildAgreementTable()
		return m, nil

	case historyMsg:
		m.history = msg.history
		m.screen = screenHistory
		m.buildHistoryTable()
		return m, nil

	case genericDoneMsg:
		m.status = msg.msg
		m.statusErr = false
		// After revoking a PAT, reload the list
		return m, fetchPATs(m.api)

	// ── Auth management ──
	case clientListMsg:
		m.clients = msg.clients
		m.searchTotal = msg.total
		m.searchQuery = msg.query
		m.searchPage = msg.page
		m.searchTarget = screenClientList
		m.screen = screenClientList
		m.buildClientTable()
		return m, nil

	case clientDetailMsg:
		m.selClient = msg.client
		m.screen = screenClientDetail
		m.buildClientScopeTable()
		return m, nil

	case clientDoneMsg:
		m.status = msg.msg
		m.statusErr = false
		// reload client detail if we were managing scopes/secrets on a client
		if m.selClient != nil && (m.prev == screenClientDetail || m.screen == screenClientScopes || m.screen == screenClientSecrets) {
			cid := m.selClient.ClientId
			api := m.authAPI
			return m, func() tea.Msg {
				c, err := api.GetClient(cid)
				if err != nil {
					return errMsg{err}
				}
				return clientDetailMsg{c}
			}
		}
		// after delete, go back to search
		return m.openSearch(screenClientList, "Search clients")

	case scopeListMsg:
		m.scopes = msg.scopes
		m.searchTotal = msg.total
		m.searchQuery = msg.query
		m.searchPage = msg.page
		m.searchTarget = screenScopeList
		m.screen = screenScopeList
		m.buildScopeTable()
		return m, nil

	case scopeDoneMsg:
		m.status = msg.msg
		m.statusErr = false
		// Re-run the same search to refresh the list
		return m, fetchScopes(m.authAPI, m.searchQuery, m.searchPage)

	case resourceListMsg:
		m.resources = msg.resources
		m.searchTotal = msg.total
		m.searchQuery = msg.query
		m.searchPage = msg.page
		m.searchTarget = screenResourceList
		m.screen = screenResourceList
		m.buildResourceTable()
		return m, nil

	case resourceDoneMsg:
		m.status = msg.msg
		m.statusErr = false
		return m, fetchResources(m.authAPI, m.searchQuery, m.searchPage)

	case roleListMsg:
		m.roles = msg.roles
		m.searchTotal = msg.total
		m.searchQuery = msg.query
		m.searchPage = msg.page
		m.searchTarget = screenRoleList
		m.screen = screenRoleList
		m.buildRoleTable()
		return m, nil

	case roleDoneMsg:
		m.status = msg.msg
		m.statusErr = false
		return m, fetchRoles(m.authAPI, m.searchQuery, m.searchPage)
	}

	return m, nil
}

func (m Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	// Global quit
	if msg.String() == "ctrl+c" {
		return m, tea.Quit
	}

	switch m.screen {
	case screenConfig:
		return m.handleConfigKey(msg)
	case screenMenu:
		return m.handleMenuKey(msg)
	case screenSearch:
		return m.handleSearchKey(msg)
	case screenPATList:
		return m.handleTableKey(msg, func() tea.Cmd {
			idx := m.table.Cursor()
			if idx < 0 || idx >= len(m.pats) {
				return nil
			}
			return revokePAT(m.api, m.pats[idx].Key)
		})
	case screenPATCreate:
		return m.handleFormKey(msg, m.submitPATCreate)
	case screenPATDetail:
		if msg.String() == "q" || msg.String() == "esc" {
			m.screen = screenLoading
			m.loadingMsg = "Loading tokens…"
			return m, fetchPATs(m.api)
		}
	case screenUserInfo:
		switch msg.String() {
		case "q", "esc":
			m.screen = screenMenu
		case "e":
			m.screen = screenUserInfoEdit
			m.inputs = makeUserInfoInputs(m.userInfo)
			m.inputFocus = 0
			return m, textinput.Blink
		}
	case screenUserInfoEdit:
		return m.handleFormKey(msg, m.submitUserInfoEdit)
	case screenPhoneList:
		return m.handleTableKey(msg, func() tea.Cmd {
			idx := m.table.Cursor()
			if idx < 0 || idx >= len(m.phones) {
				return nil
			}
			return deletePhone(m.api, m.phones[idx].ID)
		})
	case screenPhoneCreate:
		return m.handleFormKey(msg, m.submitPhoneCreate)
	case screenAddressList:
		return m.handleTableKey(msg, func() tea.Cmd {
			idx := m.table.Cursor()
			if idx < 0 || idx >= len(m.addresses) {
				return nil
			}
			return deleteAddress(m.api, m.addresses[idx].ID)
		})
	case screenAddressCreate:
		return m.handleFormKey(msg, m.submitAddressCreate)
	case screenAgreementList, screenHistory:
		switch msg.String() {
		case "q", "esc":
			m.screen = screenMenu
			return m, nil
		}
		var cmd tea.Cmd
		m.table, cmd = m.table.Update(msg)
		return m, cmd

	// ── Auth management ──
	case screenClientList:
		return m.handleTableKey(msg, func() tea.Cmd {
			idx := m.table.Cursor()
			if idx < 0 || idx >= len(m.clients) {
				return nil
			}
			cid := m.clients[idx].ClientId
			return deleteClient(m.authAPI, cid)
		})

	case screenClientDetail:
		return m.handleClientDetailKey(msg)

	case screenClientCreate:
		return m.handleFormKey(msg, m.submitClientCreate)

	case screenClientScopes:
		return m.handleClientScopesKey(msg)

	case screenClientSecrets:
		return m.handleClientSecretsKey(msg)

	case screenScopeList:
		return m.handleTableKey(msg, func() tea.Cmd {
			idx := m.table.Cursor()
			if idx < 0 || idx >= len(m.scopes) {
				return nil
			}
			id := m.scopes[idx].Id
			return deleteScope(m.authAPI, id)
		})

	case screenScopeCreate:
		return m.handleFormKey(msg, m.submitScopeCreate)

	case screenResourceList:
		return m.handleTableKey(msg, func() tea.Cmd {
			idx := m.table.Cursor()
			if idx < 0 || idx >= len(m.resources) {
				return nil
			}
			id := m.resources[idx].Id
			return deleteResource(m.authAPI, id)
		})

	case screenResourceCreate:
		return m.handleFormKey(msg, m.submitResourceCreate)

	case screenRoleList:
		return m.handleTableKey(msg, func() tea.Cmd {
			idx := m.table.Cursor()
			if idx < 0 || idx >= len(m.roles) {
				return nil
			}
			id := m.roles[idx].Id
			return deleteRole(m.authAPI, id)
		})

	case screenRoleCreate:
		return m.handleFormKey(msg, m.submitRoleCreate)
	}

	return m, nil
}

// ─── Screen handlers ──────────────────────────────────────────────────────────

func (m Model) handleConfigKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "tab", "down":
		m.cfgInputs[m.cfgFocus].Blur()
		m.cfgFocus = (m.cfgFocus + 1) % len(m.cfgInputs)
		m.cfgInputs[m.cfgFocus].Focus()
		return m, textinput.Blink
	case "shift+tab", "up":
		m.cfgInputs[m.cfgFocus].Blur()
		m.cfgFocus = (m.cfgFocus - 1 + len(m.cfgInputs)) % len(m.cfgInputs)
		m.cfgInputs[m.cfgFocus].Focus()
		return m, textinput.Blink
	case "enter":
		if m.cfgFocus < len(m.cfgInputs)-1 {
			m.cfgInputs[m.cfgFocus].Blur()
			m.cfgFocus++
			m.cfgInputs[m.cfgFocus].Focus()
			return m, textinput.Blink
		}
		// Save on last field
		d := DefaultConfig()
		strVal := func(i int, def string) string {
			v := strings.TrimSpace(m.cfgInputs[i].Value())
			if v == "" {
				return def
			}
			return v
		}
		m.cfg = Config{
			ClientID:        strings.TrimSpace(m.cfgInputs[0].Value()),
			ClientSecret:    strings.TrimSpace(m.cfgInputs[1].Value()),
			BaseURL:         strVal(2, d.BaseURL),
			AuthURL:         strVal(3, d.AuthURL),
			Scope:           strVal(4, d.Scope),
			AuthMgmtBaseURL: strVal(5, d.AuthMgmtBaseURL),
			AuthMgmtScope:   strVal(6, d.AuthMgmtScope),
		}
		saveConfig(m.cfg)
		m.api = NewAPIClient(m.cfg)
		m.authAPI = newAuthMgmtClient(m.cfg)
		m.screen = screenMenu
		m.status = "Config saved."
		m.statusErr = false
		return m, nil
	case "esc":
		if m.api != nil {
			m.screen = screenMenu
		}
		return m, nil
	default:
		var cmd tea.Cmd
		m.cfgInputs[m.cfgFocus], cmd = m.cfgInputs[m.cfgFocus].Update(msg)
		return m, cmd
	}
}

func isSeparator(item string) bool {
	return menuSeparators[item]
}

func isPagedScreen(s screenID) bool {
	switch s {
	case screenClientList, screenScopeList, screenResourceList, screenRoleList:
		return true
	}
	return false
}

func (m Model) openSearch(target screenID, placeholder string) (tea.Model, tea.Cmd) {
	ti := textinput.New()
	ti.Placeholder = placeholder
	ti.Width = 60
	ti.Focus()
	m.searchInput = ti
	m.searchTarget = target
	m.searchQuery = ""
	m.searchPage = 1
	m.screen = screenSearch
	return m, textinput.Blink
}

func (m Model) handleSearchKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "q":
		m.screen = screenMenu
		return m, nil
	case "ctrl+g":
		// Fetch client by exact ID (only on client search screen)
		if m.searchTarget == screenClientList {
			id := strings.TrimSpace(m.searchInput.Value())
			if id == "" {
				return m, nil
			}
			m.prev = screenClientList
			m.screen = screenLoading
			m.loadingMsg = "Fetching client…"
			return m, fetchClientDetail(m.authAPI, id)
		}
	case "enter":
		query := strings.TrimSpace(m.searchInput.Value())
		m.searchQuery = query
		m.searchPage = 1
		return m.executeSearch()
	default:
		var cmd tea.Cmd
		m.searchInput, cmd = m.searchInput.Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m Model) executeSearch() (tea.Model, tea.Cmd) {
	m.screen = screenLoading
	query := m.searchQuery
	page := m.searchPage
	switch m.searchTarget {
	case screenClientList:
		m.loadingMsg = fmt.Sprintf("Searching clients for %q…", query)
		return m, fetchClients(m.authAPI, query, page)
	case screenScopeList:
		m.loadingMsg = fmt.Sprintf("Searching scopes for %q…", query)
		return m, fetchScopes(m.authAPI, query, page)
	case screenResourceList:
		m.loadingMsg = fmt.Sprintf("Searching resources for %q…", query)
		return m, fetchResources(m.authAPI, query, page)
	case screenRoleList:
		m.loadingMsg = fmt.Sprintf("Searching roles for %q…", query)
		return m, fetchRoles(m.authAPI, query, page)
	}
	m.screen = screenMenu
	return m, nil
}

func (m Model) handleMenuKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q":
		return m, tea.Quit
	case "up", "k":
		for i := m.menuIdx - 1; i >= 0; i-- {
			if !isSeparator(menuItems[i]) {
				m.menuIdx = i
				break
			}
		}
	case "down", "j":
		for i := m.menuIdx + 1; i < len(menuItems); i++ {
			if !isSeparator(menuItems[i]) {
				m.menuIdx = i
				break
			}
		}
	case "enter", " ":
		m.status = ""
		return m.selectMenuItem()
	}
	return m, nil
}

func (m Model) selectMenuItem() (tea.Model, tea.Cmd) {
	item := menuItems[m.menuIdx]
	m.prev = screenMenu
	switch item {
	// ── Account Service ──
	case "Personal Access Tokens":
		m.screen = screenLoading
		m.loadingMsg = "Loading tokens…"
		return m, fetchPATs(m.api)
	case "User Info":
		m.screen = screenLoading
		m.loadingMsg = "Loading user info…"
		return m, fetchUserInfo(m.api)
	case "Phone Numbers":
		m.screen = screenLoading
		m.loadingMsg = "Loading phones…"
		return m, fetchPhones(m.api)
	case "Physical Addresses":
		m.screen = screenLoading
		m.loadingMsg = "Loading addresses…"
		return m, fetchAddresses(m.api)
	case "Agreements":
		m.screen = screenLoading
		m.loadingMsg = "Loading agreements…"
		return m, fetchAgreements(m.api)
	case "Account History":
		m.screen = screenLoading
		m.loadingMsg = "Loading history…"
		return m, fetchHistory(m.api)
	// ── Auth Management ──
	case "Clients":
		return m.openSearch(screenClientList, "Search clients (partial name or ID, blank for recent)")
	case "API Scopes":
		return m.openSearch(screenScopeList, "Search scopes (partial name, blank for first page)")
	case "API Resources":
		return m.openSearch(screenResourceList, "Search resources (partial name, blank for first page)")
	case "Roles":
		return m.openSearch(screenRoleList, "Search roles (partial name, blank for first page)")
	// ── Meta ──
	case "Edit Config":
		m.screen = screenConfig
		m.cfgInputs = makeConfigInputs(m.cfg)
		m.cfgFocus = 0
		return m, textinput.Blink
	case "Quit":
		return m, tea.Quit
	}
	return m, nil
}

func (m Model) handleTableKey(msg tea.KeyMsg, deleteAction func() tea.Cmd) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q", "esc":
		m.screen = screenMenu
		return m, nil
	case "/":
		// Re-open search for auth management lists
		switch m.screen {
		case screenClientList, screenScopeList, screenResourceList, screenRoleList:
			placeholder := "New search query"
			return m.openSearch(m.searchTarget, placeholder)
		}
	case "]":
		// next page: allow if totalCount says there are more, OR if we don't know
		// the total (searchTotal==0) — fetching will return empty if we're past the end
		if isPagedScreen(m.screen) && (m.searchTotal == 0 || m.searchPage*defaultPageSize < m.searchTotal) {
			m.searchPage++
			return m.executeSearch()
		}
	case "[":
		// prev page
		if isPagedScreen(m.screen) && m.searchPage > 1 {
			m.searchPage--
			return m.executeSearch()
		}
	case "enter":
		// Client list: enter to view detail
		if m.screen == screenClientList {
			idx := m.table.Cursor()
			if idx >= 0 && idx < len(m.clients) {
				cid := m.clients[idx].ClientId
				m.prev = screenClientList
				m.screen = screenLoading
				m.loadingMsg = "Loading client…"
				return m, fetchClientDetail(m.authAPI, cid)
			}
		}
	case "n":
		switch m.screen {
		case screenPATList:
			m.screen = screenPATCreate
			m.inputs = makePATInputs()
			m.inputFocus = 0
		case screenPhoneList:
			m.screen = screenPhoneCreate
			m.inputs = makePhoneInputs()
			m.inputFocus = 0
		case screenAddressList:
			m.screen = screenAddressCreate
			m.inputs = makeAddressInputs()
			m.inputFocus = 0
		case screenClientList:
			m.screen = screenClientCreate
			m.inputs = makeClientInputs()
			m.inputFocus = 0
		case screenScopeList:
			m.screen = screenScopeCreate
			m.inputs = makeScopeInputs()
			m.inputFocus = 0
		case screenResourceList:
			m.screen = screenResourceCreate
			m.inputs = makeResourceInputs()
			m.inputFocus = 0
		case screenRoleList:
			m.screen = screenRoleCreate
			m.inputs = makeRoleInputs()
			m.inputFocus = 0
		}
		return m, textinput.Blink
	case "d", "delete":
		cmd := deleteAction()
		if cmd == nil {
			return m, nil
		}
		m.prev = m.screen
		m.screen = screenLoading
		m.loadingMsg = "Deleting…"
		return m, cmd
	}
	var cmd tea.Cmd
	m.table, cmd = m.table.Update(msg)
	return m, cmd
}

func (m Model) handleFormKey(msg tea.KeyMsg, submit func() tea.Cmd) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		switch m.screen {
		case screenPATCreate:
			m.screen = screenPATList
		case screenPhoneCreate:
			m.screen = screenPhoneList
		case screenAddressCreate:
			m.screen = screenAddressList
		case screenUserInfoEdit:
			m.screen = screenUserInfo
		case screenClientCreate:
			// could be: new client, add scope, or add secret
			if m.prev == screenClientScopes {
				m.screen = screenClientScopes
			} else if m.prev == screenClientSecrets {
				m.screen = screenClientSecrets
			} else {
				m.screen = screenClientList
			}
		case screenScopeCreate:
			m.screen = screenScopeList
		case screenResourceCreate:
			m.screen = screenResourceList
		case screenRoleCreate:
			m.screen = screenRoleList
		default:
			m.screen = screenMenu
		}
		return m, nil
	case "tab", "down":
		m.inputs[m.inputFocus].Blur()
		m.inputFocus = (m.inputFocus + 1) % len(m.inputs)
		m.inputs[m.inputFocus].Focus()
		return m, textinput.Blink
	case "shift+tab", "up":
		m.inputs[m.inputFocus].Blur()
		m.inputFocus = (m.inputFocus - 1 + len(m.inputs)) % len(m.inputs)
		m.inputs[m.inputFocus].Focus()
		return m, textinput.Blink
	case "enter":
		if m.inputFocus < len(m.inputs)-1 {
			m.inputs[m.inputFocus].Blur()
			m.inputFocus++
			m.inputs[m.inputFocus].Focus()
			return m, textinput.Blink
		}
		cmd := submit()
		if cmd != nil {
			m.prev = m.screen
			m.screen = screenLoading
			m.loadingMsg = "Saving…"
			return m, cmd
		}
		return m, nil
	default:
		var cmd tea.Cmd
		m.inputs[m.inputFocus], cmd = m.inputs[m.inputFocus].Update(msg)
		return m, cmd
	}
}

// ─── Submit actions ───────────────────────────────────────────────────────────

func (m Model) submitPATCreate() tea.Cmd {
	desc := strings.TrimSpace(m.inputs[0].Value())
	expStr := strings.TrimSpace(m.inputs[1].Value())
	scopesStr := strings.TrimSpace(m.inputs[2].Value())
	if desc == "" {
		return nil
	}
	expiry, err := time.Parse("2006-01-02", expStr)
	if err != nil || expStr == "" {
		expiry = time.Now().AddDate(1, 0, 0)
	}
	var scopes []string
	for _, s := range strings.Split(scopesStr, ",") {
		s = strings.TrimSpace(s)
		if s != "" {
			scopes = append(scopes, s)
		}
	}
	api := m.api
	return func() tea.Msg {
		token, err := api.CreatePAT(desc, expiry, scopes)
		if err != nil {
			return errMsg{err}
		}
		return patCreatedMsg{token}
	}
}

func (m Model) submitUserInfoEdit() tea.Cmd {
	first := strings.TrimSpace(m.inputs[0].Value())
	last := strings.TrimSpace(m.inputs[1].Value())
	dob := strings.TrimSpace(m.inputs[2].Value())
	api := m.api
	return func() tea.Msg {
		info, err := api.UpdateUserInfo(first, last, dob)
		if err != nil {
			return errMsg{err}
		}
		return userInfoMsg{info}
	}
}

func (m Model) submitPhoneCreate() tea.Cmd {
	number := strings.TrimSpace(m.inputs[0].Value())
	label := strings.TrimSpace(m.inputs[1].Value())
	cc := strings.TrimSpace(m.inputs[2].Value())
	if cc == "" {
		cc = "1"
	}
	sms := strings.ToLower(strings.TrimSpace(m.inputs[3].Value())) == "y"
	voice := strings.ToLower(strings.TrimSpace(m.inputs[4].Value())) == "y"
	def := strings.ToLower(strings.TrimSpace(m.inputs[5].Value())) == "y"
	if number == "" {
		return nil
	}
	api := m.api
	return func() tea.Msg {
		_, err := api.CreatePhone(number, label, cc, sms, voice, def)
		if err != nil {
			return errMsg{err}
		}
		return phoneDoneMsg{}
	}
}

func (m Model) submitAddressCreate() tea.Cmd {
	label := strings.TrimSpace(m.inputs[0].Value())
	addr1 := strings.TrimSpace(m.inputs[1].Value())
	addr2 := strings.TrimSpace(m.inputs[2].Value())
	city := strings.TrimSpace(m.inputs[3].Value())
	state := strings.TrimSpace(m.inputs[4].Value())
	zip := strings.TrimSpace(m.inputs[5].Value())
	country := strings.TrimSpace(m.inputs[6].Value())
	if country == "" {
		country = "US"
	}
	countryLabel := strings.TrimSpace(m.inputs[7].Value())
	if countryLabel == "" {
		countryLabel = "United States"
	}
	if label == "" || city == "" {
		return nil
	}
	api := m.api
	return func() tea.Msg {
		_, err := api.CreateAddress(label, addr1, addr2, city, state, zip, country, countryLabel, false)
		if err != nil {
			return errMsg{err}
		}
		return addressDoneMsg{}
	}
}

// ─── Input constructors ───────────────────────────────────────────────────────

var configLabels = []string{
	"Client ID",
	"Client Secret",
	"Account API Base URL",
	"Auth Token URL",
	"Account Scope",
	"Auth Mgmt Base URL",
	"Auth Mgmt Scope",
}

func makeConfigInputs(cfg Config) []textinput.Model {
	type field struct {
		value    string
		password bool
	}
	d := DefaultConfig()
	fields := []field{
		{cfg.ClientID, false},
		{cfg.ClientSecret, true},
		{cfg.BaseURL, false},
		{cfg.AuthURL, false},
		{cfg.Scope, false},
		{cfg.AuthMgmtBaseURL, false},
		{cfg.AuthMgmtScope, false},
	}
	placeholders := []string{
		"e.g. my-client-id",
		"••••••••",
		d.BaseURL,
		d.AuthURL,
		d.Scope,
		d.AuthMgmtBaseURL,
		"get_clients create_client ...",
	}
	inputs := make([]textinput.Model, len(fields))
	for i, f := range fields {
		ti := textinput.New()
		ti.Placeholder = placeholders[i]
		ti.SetValue(f.value)
		ti.Width = 70
		if f.password {
			ti.EchoMode = textinput.EchoPassword
		}
		if i == 0 {
			ti.Focus()
		}
		inputs[i] = ti
	}
	return inputs
}

func makeFormInputs(placeholders []string) []textinput.Model {
	ins := make([]textinput.Model, len(placeholders))
	for i, p := range placeholders {
		ti := textinput.New()
		ti.Placeholder = p
		ti.Width = 60
		if i == 0 {
			ti.Focus()
		}
		ins[i] = ti
	}
	return ins
}

func makePATInputs() []textinput.Model {
	return makeFormInputs([]string{
		"Description *",
		"Expiration YYYY-MM-DD (blank = 1 year from now)",
		"Scopes comma-separated (blank = no extra scopes)",
	})
}

func makePhoneInputs() []textinput.Model {
	return makeFormInputs([]string{
		"Number (10 digits) *",
		"Label  e.g. Mobile",
		"Country code  (default: 1)",
		"Allow SMS?    y/n",
		"Allow Voice?  y/n",
		"Default?      y/n",
	})
}

func makeAddressInputs() []textinput.Model {
	return makeFormInputs([]string{
		"Label *  e.g. Home",
		"Address Line 1",
		"Address Line 2  (optional)",
		"City *",
		"State / Governing District *",
		"ZIP / Postal Area *",
		"Country code  (default: US)",
		"Country label (default: United States)",
	})
}

func makeUserInfoInputs(info *UserInfoResponse) []textinput.Model {
	ins := makeFormInputs([]string{"First Name", "Last Name", "Date of Birth  YYYY-MM-DD"})
	if info != nil {
		ins[0].SetValue(info.FirstName)
		ins[1].SetValue(info.LastName)
		ins[2].SetValue(info.DateOfBirth)
	}
	return ins
}

// ─── Table builders ───────────────────────────────────────────────────────────

func (m *Model) resizeTable() {
	if m.width == 0 {
		return
	}
	m.table.SetWidth(m.width - 4)
	h := m.height - 10
	if h < 4 {
		h = 4
	}
	m.table.SetHeight(h)
}

func makeTable(cols []table.Column, rows []table.Row, height int) table.Model {
	s := table.DefaultStyles()
	s.Header = s.Header.
		BorderStyle(lipgloss.NormalBorder()).
		BorderForeground(lipgloss.Color("240")).
		BorderBottom(true).
		Bold(true).
		Foreground(lipgloss.Color("33"))
	s.Selected = s.Selected.
		Foreground(lipgloss.Color("229")).
		Background(lipgloss.Color("57")).
		Bold(false)
	t := table.New(
		table.WithColumns(cols),
		table.WithRows(rows),
		table.WithFocused(true),
		table.WithHeight(height),
	)
	t.SetStyles(s)
	return t
}

func (m *Model) tableHeight() int {
	h := m.height - 10
	if h < 4 {
		h = 4
	}
	return h
}

func (m *Model) tableWidth() int {
	w := m.width - 4
	if w < 60 {
		w = 100
	}
	return w
}

func (m *Model) buildPATTable() {
	w := m.tableWidth()
	// key prefix (8 chars of UUID) + description + dates
	keyW := 8
	descW := w - keyW - 20 - 20 - 8
	if descW < 12 {
		descW = 24
	}
	cols := []table.Column{
		{Title: "Key prefix", Width: keyW},
		{Title: "Description", Width: descW},
		{Title: "Created", Width: 18},
		{Title: "Expires", Width: 18},
	}
	rows := make([]table.Row, len(m.pats))
	for i, p := range m.pats {
		keyPrefix := p.Key
		if len(keyPrefix) > keyW {
			keyPrefix = keyPrefix[:keyW]
		}
		rows[i] = table.Row{
			keyPrefix,
			truncate(p.Description, descW),
			formatDate(p.CreatedDate),
			formatDate(p.Expiration),
		}
	}
	m.table = makeTable(cols, rows, m.tableHeight())
}

func (m *Model) buildPhoneTable() {
	w := m.tableWidth()
	labelW := w - 12 - 18 - 18 - 6
	if labelW < 8 {
		labelW = 12
	}
	cols := []table.Column{
		{Title: "ID", Width: 10},
		{Title: "Number", Width: 16},
		{Title: "Label", Width: labelW},
		{Title: "Flags", Width: 16},
	}
	rows := make([]table.Row, len(m.phones))
	for i, p := range m.phones {
		var flags []string
		if p.AllowSMS {
			flags = append(flags, "SMS")
		}
		if p.AllowVoice {
			flags = append(flags, "Voice")
		}
		if p.IsDefaultNumber {
			flags = append(flags, "Default")
		}
		rows[i] = table.Row{
			truncate(p.ID, 10),
			"+" + p.CountryCode + " " + p.Number,
			truncate(p.Label, labelW),
			strings.Join(flags, " "),
		}
	}
	m.table = makeTable(cols, rows, m.tableHeight())
}

func (m *Model) buildAddressTable() {
	w := m.tableWidth()
	addrW := w - 12 - 18 - 6
	if addrW < 10 {
		addrW = 20
	}
	cols := []table.Column{
		{Title: "ID", Width: 10},
		{Title: "Label", Width: 16},
		{Title: "Address", Width: addrW},
	}
	rows := make([]table.Row, len(m.addresses))
	for i, a := range m.addresses {
		full := a.FullAddress
		if full == "" {
			parts := []string{}
			if a.Address1 != "" {
				parts = append(parts, a.Address1)
			}
			if a.City != "" {
				parts = append(parts, a.City)
			}
			if a.GoverningDistrict != "" {
				parts = append(parts, a.GoverningDistrict)
			}
			if a.PostalArea != "" {
				parts = append(parts, a.PostalArea)
			}
			full = strings.Join(parts, ", ")
		}
		rows[i] = table.Row{
			truncate(a.ID, 10),
			truncate(a.Label, 16),
			truncate(full, addrW),
		}
	}
	m.table = makeTable(cols, rows, m.tableHeight())
}

func (m *Model) buildAgreementTable() {
	w := m.tableWidth()
	typeW := w - 10 - 20 - 10 - 6
	if typeW < 10 {
		typeW = 20
	}
	cols := []table.Column{
		{Title: "Type", Width: typeW},
		{Title: "Version", Width: 8},
		{Title: "Created", Width: 18},
		{Title: "Latest", Width: 8},
	}
	rows := make([]table.Row, len(m.agreements))
	for i, a := range m.agreements {
		latest := "no"
		if a.IsLatest {
			latest = "yes"
		}
		rows[i] = table.Row{
			truncate(a.Type, typeW),
			fmt.Sprintf("%d", a.Version),
			formatDate(a.Created),
			latest,
		}
	}
	m.table = makeTable(cols, rows, m.tableHeight())
}

func (m *Model) buildHistoryTable() {
	w := m.tableWidth()
	changeW := w - 20 - 4
	if changeW < 10 {
		changeW = 20
	}
	cols := []table.Column{
		{Title: "Date", Width: 18},
		{Title: "Change", Width: changeW},
	}
	rows := make([]table.Row, len(m.history))
	for i, h := range m.history {
		change := summarizeHistory(h.OldValues, h.NewValues)
		rows[i] = table.Row{
			formatDate(h.Created),
			truncate(change, changeW),
		}
	}
	m.table = makeTable(cols, rows, m.tableHeight())
}

func summarizeHistory(old, new *HistoryPayload) string {
	if old == nil && new == nil {
		return "—"
	}
	var parts []string
	if new != nil {
		if new.WrittenLanguage != "" {
			parts = append(parts, "language→"+new.WrittenLanguage)
		}
		if new.Timezone != "" {
			parts = append(parts, "timezone→"+new.Timezone)
		}
		if new.PhoneNumbers != "" {
			parts = append(parts, "phones updated")
		}
		if new.Addresses != "" {
			parts = append(parts, "addresses updated")
		}
		if new.LastPasswordChange != "" {
			parts = append(parts, "password changed")
		}
		if new.DownloadedPersonalData != "" {
			parts = append(parts, "data downloaded")
		}
	}
	if len(parts) == 0 {
		return "updated"
	}
	return strings.Join(parts, ", ")
}

// ─── Async commands ───────────────────────────────────────────────────────────

func fetchUserInfo(api *APIClient) tea.Cmd {
	return func() tea.Msg {
		info, err := api.GetUserInfo()
		if err != nil {
			return errMsg{err}
		}
		return userInfoMsg{info}
	}
}

func fetchPATs(api *APIClient) tea.Cmd {
	return func() tea.Msg {
		pats, err := api.ListPATs()
		if err != nil {
			return errMsg{err}
		}
		return patListMsg{pats}
	}
}

func revokePAT(api *APIClient, key string) tea.Cmd {
	return func() tea.Msg {
		if err := api.RevokePAT(key); err != nil {
			return errMsg{err}
		}
		return genericDoneMsg{"Token revoked."}
	}
}

func fetchPhones(api *APIClient) tea.Cmd {
	return func() tea.Msg {
		phones, err := api.ListPhones()
		if err != nil {
			return errMsg{err}
		}
		return phoneListMsg{phones}
	}
}

func deletePhone(api *APIClient, id string) tea.Cmd {
	return func() tea.Msg {
		if err := api.DeletePhone(id); err != nil {
			return errMsg{err}
		}
		return phoneDoneMsg{}
	}
}

func fetchAddresses(api *APIClient) tea.Cmd {
	return func() tea.Msg {
		addresses, err := api.ListAddresses()
		if err != nil {
			return errMsg{err}
		}
		return addressListMsg{addresses}
	}
}

func deleteAddress(api *APIClient, id string) tea.Cmd {
	return func() tea.Msg {
		if err := api.DeleteAddress(id); err != nil {
			return errMsg{err}
		}
		return addressDoneMsg{}
	}
}

func fetchAgreements(api *APIClient) tea.Cmd {
	return func() tea.Msg {
		agreements, err := api.ListAgreements()
		if err != nil {
			return errMsg{err}
		}
		return agreementListMsg{agreements}
	}
}

func fetchHistory(api *APIClient) tea.Cmd {
	return func() tea.Msg {
		history, err := api.GetUserHistory()
		if err != nil {
			return errMsg{err}
		}
		return historyMsg{history}
	}
}

// ─── View ─────────────────────────────────────────────────────────────────────

func (m Model) View() string {
	switch m.screen {
	case screenConfig:
		return m.viewConfig()
	case screenMenu:
		return m.viewMenu()
	case screenLoading:
		return m.viewLoading()
	case screenPATList:
		return m.viewTable("Personal Access Tokens", "↑↓ navigate   n new   d revoke   q back")
	case screenPATCreate:
		return m.viewForm("Create Personal Access Token", "tab next field   enter confirm   esc cancel")
	case screenPATDetail:
		return m.viewPATDetail()
	case screenUserInfo:
		return m.viewUserInfo()
	case screenUserInfoEdit:
		return m.viewForm("Edit User Info", "tab next field   enter confirm   esc cancel")
	case screenPhoneList:
		return m.viewTable("Phone Numbers", "↑↓ navigate   n new   d delete   q back")
	case screenPhoneCreate:
		return m.viewForm("Add Phone Number", "tab next field   enter confirm   esc cancel")
	case screenAddressList:
		return m.viewTable("Physical Addresses", "↑↓ navigate   n new   d delete   q back")
	case screenAddressCreate:
		return m.viewForm("Add Address", "tab next field   enter confirm   esc cancel")
	case screenAgreementList:
		return m.viewTable("Agreements", "↑↓ navigate   q back")
	case screenHistory:
		return m.viewTable("Account History", "↑↓ navigate   q back")
	// ── Auth management ──
	case screenClientList:
		return m.viewTable("Clients", "↑↓ navigate   enter view   n new   d delete   [ ] page   / search   q back")
	case screenClientDetail:
		return m.viewClientDetail()
	case screenClientCreate:
		return m.viewForm("Create Client", "tab next field   enter confirm   esc cancel")
	case screenClientScopes:
		return m.viewClientScopes()
	case screenClientSecrets:
		return m.viewClientSecrets()
	case screenScopeList:
		return m.viewTable("API Scopes", "↑↓ navigate   n new   d delete   [ ] page   / search   q back")
	case screenScopeCreate:
		return m.viewForm("Create API Scope", "tab next field   enter confirm   esc cancel")
	case screenResourceList:
		return m.viewTable("API Resources", "↑↓ navigate   n new   d delete   [ ] page   / search   q back")
	case screenResourceCreate:
		return m.viewForm("Create API Resource", "tab next field   enter confirm   esc cancel")
	case screenRoleList:
		return m.viewTable("Roles", "↑↓ navigate   n new   d delete   [ ] page   / search   q back")
	case screenRoleCreate:
		return m.viewForm("Create Role", "tab next field   enter confirm   esc cancel")
	case screenSearch:
		return m.viewSearch()
	}
	return ""
}

func (m Model) viewSearch() string {
	var b strings.Builder
	target := ""
	switch m.searchTarget {
	case screenClientList:
		target = "Clients"
	case screenScopeList:
		target = "API Scopes"
	case screenResourceList:
		target = "API Resources"
	case screenRoleList:
		target = "Roles"
	}
	b.WriteString(m.header("Search " + target))
	b.WriteString("\n  ")
	b.WriteString(m.searchInput.View())
	b.WriteString("\n\n")
	if m.searchTarget == screenClientList {
		b.WriteString(styleHelp.Render("enter  search   ctrl+g  get by ID   esc  back"))
	} else {
		b.WriteString(styleHelp.Render("enter  search   esc  back"))
	}
	b.WriteString(m.statusBar())
	return b.String()
}

func (m Model) header(title string) string {
	return styleTitle.Render("◆ "+title) + "\n"
}

// wrapItems renders a list of strings as wrapped lines, each indented by indent,
// fitting within maxWidth characters per line.
func wrapItems(items []string, maxWidth int, indent string) string {
	if maxWidth < 20 {
		maxWidth = 80
	}
	var b strings.Builder
	lineLen := len(indent)
	b.WriteString(indent)
	for i, item := range items {
		// +2 for the "  " separator between items
		needed := len(item)
		if i > 0 {
			needed += 2
		}
		if i > 0 && lineLen+needed > maxWidth {
			b.WriteString("\n" + indent)
			lineLen = len(indent)
		}
		if i > 0 {
			b.WriteString("  ")
			lineLen += 2
		}
		b.WriteString(stylePrimary.Render(item))
		lineLen += len(item)
	}
	b.WriteString("\n")
	return b.String()
}

func (m Model) statusBar() string {
	if m.status == "" {
		return ""
	}
	s := styleSuccess
	if m.statusErr {
		s = styleError
	}
	return "\n" + s.Render(m.status)
}

func (m Model) viewLoading() string {
	return "\n" + m.header("Working") +
		"  " + m.spinner.View() + " " + m.loadingMsg + "\n\n" +
		styleHelp.Render("ctrl+c  quit")
}

func (m Model) viewConfig() string {
	var b strings.Builder
	b.WriteString("\n")
	b.WriteString(m.header("Configuration"))
	for i, inp := range m.cfgInputs {
		label := configLabels[i]
		if i == m.cfgFocus {
			b.WriteString(styleFocused.Render("▸ "+label) + "\n")
		} else {
			b.WriteString(styleSecondary.Render("  "+label) + "\n")
		}
		b.WriteString("  " + inp.View() + "\n\n")
	}
	b.WriteString(styleHelp.Render("tab/↓ next   shift+tab/↑ prev   enter save/next   esc back"))
	b.WriteString(m.statusBar())
	return b.String()
}

func (m Model) viewMenu() string {
	var b strings.Builder
	b.WriteString("\n")
	b.WriteString(styleTitle.Render("◆ CivicPlus Account Manager") + "\n\n")

	for i, item := range menuItems {
		if isSeparator(item) {
			b.WriteString("  " + styleSecondary.Render(item) + "\n")
			continue
		}
		if i == m.menuIdx {
			b.WriteString(styleSelected.Render(" ▸ "+item+"  ") + "\n")
		} else {
			b.WriteString("   " + item + "\n")
		}
	}

	b.WriteString("\n" + styleHelp.Render("↑↓/jk navigate   enter select   q quit"))
	b.WriteString(m.statusBar())
	return b.String()
}

func (m Model) viewTable(title, help string) string {
	var b strings.Builder
	b.WriteString("\n")
	// For paged screens, show pagination info in the header
	if isPagedScreen(m.screen) && m.searchTotal > 0 {
		start := (m.searchPage-1)*defaultPageSize + 1
		end := start + len(m.table.Rows()) - 1
		pageInfo := fmt.Sprintf("  (%d–%d of %d)", start, end, m.searchTotal)
		b.WriteString(styleTitle.Render("◆ "+title) + styleSecondary.Render(pageInfo) + "\n")
	} else {
		b.WriteString(m.header(title))
	}
	if len(m.table.Rows()) == 0 {
		b.WriteString("  " + styleSecondary.Render("(no results — press / to search)") + "\n")
	} else {
		b.WriteString(styleBorder.Render(m.table.View()) + "\n")
	}
	b.WriteString("\n" + styleHelp.Render(help))
	b.WriteString(m.statusBar())
	return b.String()
}

func (m Model) viewForm(title, help string) string {
	var b strings.Builder
	b.WriteString("\n")
	b.WriteString(m.header(title))
	for i, inp := range m.inputs {
		if i == m.inputFocus {
			b.WriteString(styleFocused.Render("▸ ") + inp.View() + "\n\n")
		} else {
			b.WriteString("  " + inp.View() + "\n\n")
		}
	}
	b.WriteString(styleHelp.Render(help))
	b.WriteString(m.statusBar())
	return b.String()
}

func (m Model) viewUserInfo() string {
	var b strings.Builder
	b.WriteString("\n")
	b.WriteString(m.header("User Info"))
	if m.userInfo == nil {
		b.WriteString(styleSecondary.Render("  No data."))
	} else {
		u := m.userInfo
		kv := func(label, value string) {
			if value == "" {
				value = styleSecondary.Render("—")
			}
			b.WriteString("  " + styleBold.Render(label+":") + "  " + value + "\n")
		}
		kv("User ID", u.UserID)
		kv("Email", u.Email)
		kv("Name", strings.TrimSpace(u.FirstName+" "+u.LastName))
		kv("Date of Birth", u.DateOfBirth)
		kv("Written Language", u.WrittenLanguage)
		kv("Spoken Language", u.SpokenLanguage)
		kv("Timezone", u.Timezone)
		kv("Last Modified", formatDate(u.LastModified))
		if u.JobInfo != nil {
			b.WriteString("\n")
			kv("Department", u.JobInfo.DepartmentName)
			kv("Focus Area", u.JobInfo.FocusAreaName)
		}
	}
	b.WriteString("\n\n" + styleHelp.Render("e edit   q back"))
	b.WriteString(m.statusBar())
	return b.String()
}

func (m Model) viewPATDetail() string {
	var b strings.Builder
	b.WriteString("\n")
	b.WriteString(m.header("Token Created"))
	b.WriteString(styleSuccess.Render("✓ Personal access token created successfully") + "\n\n")
	b.WriteString(styleBorder.Render(
		styleBold.Render(m.newToken),
	) + "\n\n")
	b.WriteString(styleError.Render("⚠  Copy this token now — it will not be shown again.") + "\n\n")
	b.WriteString(styleHelp.Render("q/esc back to token list"))
	return b.String()
}

// ─── Config persistence ───────────────────────────────────────────────────────

func configPath() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".config", "cpauthmanager", "config.json")
}

func loadConfig() Config {
	cfg := DefaultConfig()
	b, err := os.ReadFile(configPath())
	if err != nil {
		return cfg
	}
	_ = json.Unmarshal(b, &cfg)
	return cfg
}

func saveConfig(cfg Config) {
	p := configPath()
	_ = os.MkdirAll(filepath.Dir(p), 0700)
	b, _ := json.MarshalIndent(cfg, "", "  ")
	_ = os.WriteFile(p, b, 0600)
}

// ─── Main ─────────────────────────────────────────────────────────────────────

func main() {
	m := initialModel()
	p := tea.NewProgram(m, tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// AUTH MANAGEMENT — Table builders
// ═══════════════════════════════════════════════════════════════════════════════

func (m *Model) buildClientTable() {
	w := m.tableWidth()
	nameW := w - 24 - 18 - 10 - 8
	if nameW < 12 {
		nameW = 20
	}
	cols := []table.Column{
		{Title: "Client ID", Width: 22},
		{Title: "Name", Width: nameW},
		{Title: "Grant Types", Width: 16},
		{Title: "On", Width: 4},
	}
	rows := make([]table.Row, len(m.clients))
	for i, c := range m.clients {
		enabled := "✓"
		if !c.Enabled {
			enabled = "✗"
		}
		rows[i] = table.Row{
			truncate(c.ClientId, 22),
			truncate(c.ClientName, nameW),
			truncate(strings.Join(c.AllowedGrantTypes, " "), 16),
			enabled,
		}
	}
	m.table = makeTable(cols, rows, m.tableHeight())
}

func (m *Model) buildClientScopeTable() {
	if m.selClient == nil {
		return
	}
	h := m.height - 18
	if h < 4 {
		h = 6
	}
	cols := []table.Column{
		{Title: "Scope", Width: m.tableWidth() - 4},
	}
	rows := make([]table.Row, len(m.selClient.AllowedScopes))
	for i, s := range m.selClient.AllowedScopes {
		rows[i] = table.Row{s}
	}
	m.subTable = makeTable(cols, rows, h)
}

func (m *Model) buildClientSecretTable() {
	if m.selClient == nil {
		return
	}
	h := m.height - 18
	if h < 4 {
		h = 6
	}
	w := m.tableWidth()
	cols := []table.Column{
		{Title: "ID", Width: 6},
		{Title: "Type", Width: 12},
		{Title: "Description", Width: w - 6 - 12 - 20 - 8},
		{Title: "Expires", Width: 18},
	}
	rows := make([]table.Row, len(m.selClient.Secrets))
	for i, s := range m.selClient.Secrets {
		rows[i] = table.Row{
			fmt.Sprintf("%d", s.Id),
			s.Type,
			truncate(s.Description, cols[2].Width),
			formatDate(s.Expiration),
		}
	}
	m.subTable = makeTable(cols, rows, h)
}

func (m *Model) buildScopeTable() {
	w := m.tableWidth()
	nameW := w - 20 - 10 - 6
	if nameW < 12 {
		nameW = 20
	}
	cols := []table.Column{
		{Title: "Name", Width: nameW},
		{Title: "Display Name", Width: 18},
		{Title: "On", Width: 4},
	}
	rows := make([]table.Row, len(m.scopes))
	for i, s := range m.scopes {
		enabled := "✓"
		if !s.Enabled {
			enabled = "✗"
		}
		rows[i] = table.Row{
			truncate(s.Name, nameW),
			truncate(s.DisplayName, 18),
			enabled,
		}
	}
	m.table = makeTable(cols, rows, m.tableHeight())
}

func (m *Model) buildResourceTable() {
	w := m.tableWidth()
	nameW := w - 20 - 10 - 6
	if nameW < 12 {
		nameW = 20
	}
	cols := []table.Column{
		{Title: "Name", Width: nameW},
		{Title: "Display Name", Width: 18},
		{Title: "On", Width: 4},
	}
	rows := make([]table.Row, len(m.resources))
	for i, r := range m.resources {
		enabled := "✓"
		if !r.Enabled {
			enabled = "✗"
		}
		rows[i] = table.Row{
			truncate(r.Name, nameW),
			truncate(r.DisplayName, 18),
			enabled,
		}
	}
	m.table = makeTable(cols, rows, m.tableHeight())
}

func (m *Model) buildRoleTable() {
	w := m.tableWidth()
	descW := w - 24 - 6
	if descW < 12 {
		descW = 20
	}
	cols := []table.Column{
		{Title: "Name", Width: 22},
		{Title: "Description", Width: descW},
	}
	rows := make([]table.Row, len(m.roles))
	for i, r := range m.roles {
		rows[i] = table.Row{
			truncate(r.Name, 22),
			truncate(r.Description, descW),
		}
	}
	m.table = makeTable(cols, rows, m.tableHeight())
}

// ═══════════════════════════════════════════════════════════════════════════════
// AUTH MANAGEMENT — Key handlers
// ═══════════════════════════════════════════════════════════════════════════════

func (m Model) handleClientDetailKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q", "esc":
		m.screen = screenClientList
		return m, nil
	case "s":
		// manage scopes
		m.buildClientScopeTable()
		m.screen = screenClientScopes
		return m, nil
	case "k":
		// manage secrets
		m.buildClientSecretTable()
		m.screen = screenClientSecrets
		return m, nil
	case "d":
		if m.selClient == nil {
			return m, nil
		}
		cid := m.selClient.ClientId
		m.prev = screenClientDetail
		m.screen = screenLoading
		m.loadingMsg = "Deleting client…"
		return m, deleteClient(m.authAPI, cid)
	}
	return m, nil
}

func (m Model) handleClientScopesKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q", "esc":
		m.screen = screenClientDetail
		return m, nil
	case "n":
		return m.openAddScopeForm()
	case "d", "delete":
		idx := m.subTable.Cursor()
		if m.selClient == nil || idx < 0 || idx >= len(m.selClient.AllowedScopes) {
			return m, nil
		}
		scope := m.selClient.AllowedScopes[idx]
		cid := m.selClient.ClientId
		m.prev = screenClientScopes
		m.screen = screenLoading
		m.loadingMsg = "Removing scope…"
		return m, removeScopeFromClient(m.authAPI, cid, scope)
	}
	var cmd tea.Cmd
	m.subTable, cmd = m.subTable.Update(msg)
	return m, cmd
}

func (m Model) openAddScopeForm() (tea.Model, tea.Cmd) {
	// Use form screen to add a scope — we redirect to screenClientScopes after
	// We store the intent by checking m.prev when the form is submitted
	m.prev = screenClientScopes
	m.inputs = makeFormInputs([]string{"Scope name to add"})
	m.inputFocus = 0
	// We'll handle the submit via a special path in handleFormKey:
	// screenClientCreate is already occupied so let's reuse it with a context flag.
	// Simpler: just use a one-field form on the ClientScopes screen itself.
	// We can't easily do this with the existing form mechanism without a new screen.
	// For now, repurpose screenClientCreate to mean "add scope if coming from scopes screen".
	m.screen = screenClientCreate
	return m, textinput.Blink
}

func (m Model) handleClientSecretsKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "q", "esc":
		m.screen = screenClientDetail
		return m, nil
	case "n":
		m.inputs = makeSecretInputs()
		m.inputFocus = 0
		m.prev = screenClientSecrets
		m.screen = screenClientCreate // reused, see submitClientCreate logic
		return m, textinput.Blink
	case "d", "delete":
		idx := m.subTable.Cursor()
		if m.selClient == nil || idx < 0 || idx >= len(m.selClient.Secrets) {
			return m, nil
		}
		secretId := m.selClient.Secrets[idx].Id
		cid := m.selClient.ClientId
		m.prev = screenClientSecrets
		m.screen = screenLoading
		m.loadingMsg = "Deleting secret…"
		return m, deleteClientSecret(m.authAPI, cid, secretId)
	}
	var cmd tea.Cmd
	m.subTable, cmd = m.subTable.Update(msg)
	return m, cmd
}

// ═══════════════════════════════════════════════════════════════════════════════
// AUTH MANAGEMENT — Input constructors
// ═══════════════════════════════════════════════════════════════════════════════

func makeClientInputs() []textinput.Model {
	return makeFormInputs([]string{
		"Client ID *  (unique string identifier)",
		"Client Name",
		"Description",
		"Grant Types  comma-sep  e.g. client_credentials,authorization_code",
		"Allowed Scopes  comma-sep  e.g. account.api,openid",
		"Redirect URIs  comma-sep  (for interactive clients)",
		"Enabled?  y/n  (default y)",
	})
}

func makeScopeInputs() []textinput.Model {
	return makeFormInputs([]string{
		"Name *  (unique scope identifier, e.g. read:reports)",
		"Display Name",
		"Description",
		"Enabled?  y/n  (default y)",
		"Show in Discovery Document?  y/n  (default y)",
	})
}

func makeResourceInputs() []textinput.Model {
	return makeFormInputs([]string{
		"Name *  (unique resource identifier)",
		"Display Name",
		"Description",
		"Enabled?  y/n  (default y)",
	})
}

func makeRoleInputs() []textinput.Model {
	return makeFormInputs([]string{
		"Name *",
		"Description",
	})
}

func makeSecretInputs() []textinput.Model {
	return makeFormInputs([]string{
		"Secret Value *",
		"Description",
		"Type  (default: SharedSecret)",
		"Expiration  YYYY-MM-DD  (blank = no expiry)",
	})
}

// ═══════════════════════════════════════════════════════════════════════════════
// AUTH MANAGEMENT — Submit actions
// ═══════════════════════════════════════════════════════════════════════════════

func splitComma(s string) []string {
	var out []string
	for _, p := range strings.Split(s, ",") {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func yesNo(s string) bool {
	s = strings.ToLower(strings.TrimSpace(s))
	return s == "" || s == "y" || s == "yes"
}

func (m Model) submitClientCreate() tea.Cmd {
	// If coming from scope management, treat this as "add scope"
	if m.prev == screenClientScopes && m.selClient != nil {
		scope := strings.TrimSpace(m.inputs[0].Value())
		if scope == "" {
			return nil
		}
		cid := m.selClient.ClientId
		api := m.authAPI
		return func() tea.Msg {
			if err := api.AddScopeToClient(cid, scope); err != nil {
				return errMsg{err}
			}
			c, err := api.GetClient(cid)
			if err != nil {
				return errMsg{err}
			}
			return clientDetailMsg{c}
		}
	}
	// If coming from secrets management, treat this as "add secret"
	if m.prev == screenClientSecrets && m.selClient != nil {
		val := strings.TrimSpace(m.inputs[0].Value())
		if val == "" {
			return nil
		}
		desc := strings.TrimSpace(m.inputs[1].Value())
		typ := strings.TrimSpace(m.inputs[2].Value())
		if typ == "" {
			typ = "SharedSecret"
		}
		exp := strings.TrimSpace(m.inputs[3].Value())
		secret := AuthSecretDto{Value: val, Description: desc, Type: typ, Expiration: exp}
		cid := m.selClient.ClientId
		api := m.authAPI
		return func() tea.Msg {
			if _, err := api.AddClientSecret(cid, secret); err != nil {
				return errMsg{err}
			}
			c, err := api.GetClient(cid)
			if err != nil {
				return errMsg{err}
			}
			return clientDetailMsg{c}
		}
	}
	// Normal client create
	clientId := strings.TrimSpace(m.inputs[0].Value())
	if clientId == "" {
		return nil
	}
	dto := ClientDto{
		ClientId:          clientId,
		ClientName:        strings.TrimSpace(m.inputs[1].Value()),
		Description:       strings.TrimSpace(m.inputs[2].Value()),
		AllowedGrantTypes: splitComma(m.inputs[3].Value()),
		AllowedScopes:     splitComma(m.inputs[4].Value()),
		RedirectUris:      splitComma(m.inputs[5].Value()),
		Enabled:           yesNo(m.inputs[6].Value()),
	}
	api := m.authAPI
	return func() tea.Msg {
		if _, err := api.CreateClient(dto); err != nil {
			return errMsg{err}
		}
		return clientDoneMsg{"Client created."}
	}
}

func (m Model) submitScopeCreate() tea.Cmd {
	name := strings.TrimSpace(m.inputs[0].Value())
	if name == "" {
		return nil
	}
	dto := ApiScopeDto{
		Name:                    name,
		DisplayName:             strings.TrimSpace(m.inputs[1].Value()),
		Description:             strings.TrimSpace(m.inputs[2].Value()),
		Enabled:                 yesNo(m.inputs[3].Value()),
		ShowInDiscoveryDocument: yesNo(m.inputs[4].Value()),
	}
	api := m.authAPI
	return func() tea.Msg {
		if _, err := api.CreateApiScope(dto); err != nil {
			return errMsg{err}
		}
		return scopeDoneMsg{"Scope created."}
	}
}

func (m Model) submitResourceCreate() tea.Cmd {
	name := strings.TrimSpace(m.inputs[0].Value())
	if name == "" {
		return nil
	}
	dto := ApiResourceDto{
		Name:        name,
		DisplayName: strings.TrimSpace(m.inputs[1].Value()),
		Description: strings.TrimSpace(m.inputs[2].Value()),
		Enabled:     yesNo(m.inputs[3].Value()),
	}
	api := m.authAPI
	return func() tea.Msg {
		if _, err := api.CreateApiResource(dto); err != nil {
			return errMsg{err}
		}
		return resourceDoneMsg{"Resource created."}
	}
}

func (m Model) submitRoleCreate() tea.Cmd {
	name := strings.TrimSpace(m.inputs[0].Value())
	if name == "" {
		return nil
	}
	dto := AuthRoleDto{
		Name:        name,
		Description: strings.TrimSpace(m.inputs[1].Value()),
	}
	api := m.authAPI
	return func() tea.Msg {
		if _, err := api.CreateRole(dto); err != nil {
			return errMsg{err}
		}
		return roleDoneMsg{"Role created."}
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// AUTH MANAGEMENT — Async commands
// ═══════════════════════════════════════════════════════════════════════════════

func fetchClients(api *APIClient, search string, page int) tea.Cmd {
	return func() tea.Msg {
		result, err := api.ListClients(search, page)
		if err != nil {
			return errMsg{err}
		}
		return clientListMsg{clients: result.Items, total: result.TotalCount, query: search, page: page}
	}
}

func fetchClientDetail(api *APIClient, clientId string) tea.Cmd {
	return func() tea.Msg {
		c, err := api.GetClient(clientId)
		if err != nil {
			return errMsg{err}
		}
		return clientDetailMsg{c}
	}
}

func deleteClient(api *APIClient, clientId string) tea.Cmd {
	return func() tea.Msg {
		if err := api.DeleteClient(clientId); err != nil {
			return errMsg{err}
		}
		// Return empty list — caller will go back to search
		return clientDoneMsg{"Client deleted. Press / to search again."}
	}
}

func removeScopeFromClient(api *APIClient, clientId, scope string) tea.Cmd {
	return func() tea.Msg {
		if err := api.RemoveScopeFromClient(clientId, scope); err != nil {
			return errMsg{err}
		}
		c, err := api.GetClient(clientId)
		if err != nil {
			return errMsg{err}
		}
		return clientDetailMsg{c}
	}
}

func deleteClientSecret(api *APIClient, clientId string, secretId int) tea.Cmd {
	return func() tea.Msg {
		if err := api.DeleteClientSecret(secretId); err != nil {
			return errMsg{err}
		}
		c, err := api.GetClient(clientId)
		if err != nil {
			return errMsg{err}
		}
		return clientDetailMsg{c}
	}
}

func fetchScopes(api *APIClient, search string, page int) tea.Cmd {
	return func() tea.Msg {
		result, err := api.ListApiScopes(search, page)
		if err != nil {
			return errMsg{err}
		}
		return scopeListMsg{scopes: result.Items, total: result.TotalCount, query: search, page: page}
	}
}

func deleteScope(api *APIClient, id int) tea.Cmd {
	return func() tea.Msg {
		if err := api.DeleteApiScope(id); err != nil {
			return errMsg{err}
		}
		return scopeDoneMsg{"Scope deleted. Press / to search again."}
	}
}

func fetchResources(api *APIClient, search string, page int) tea.Cmd {
	return func() tea.Msg {
		result, err := api.ListApiResources(search, page)
		if err != nil {
			return errMsg{err}
		}
		return resourceListMsg{resources: result.Items, total: result.TotalCount, query: search, page: page}
	}
}

func deleteResource(api *APIClient, id int) tea.Cmd {
	return func() tea.Msg {
		if err := api.DeleteApiResource(id); err != nil {
			return errMsg{err}
		}
		return resourceDoneMsg{"Resource deleted. Press / to search again."}
	}
}

func fetchRoles(api *APIClient, search string, page int) tea.Cmd {
	return func() tea.Msg {
		result, err := api.ListRoles(search, page)
		if err != nil {
			return errMsg{err}
		}
		return roleListMsg{roles: result.Items, total: result.TotalCount, query: search, page: page}
	}
}

func deleteRole(api *APIClient, id string) tea.Cmd {
	return func() tea.Msg {
		if err := api.DeleteRole(id); err != nil {
			return errMsg{err}
		}
		return roleDoneMsg{"Role deleted. Press / to search again."}
	}
}

// ═══════════════════════════════════════════════════════════════════════════════
// AUTH MANAGEMENT — Views
// ═══════════════════════════════════════════════════════════════════════════════

func (m Model) viewClientDetail() string {
	var b strings.Builder
	b.WriteString("\n")
	if m.selClient == nil {
		b.WriteString(m.header("Client Detail"))
		b.WriteString(styleSecondary.Render("  No client loaded."))
		return b.String()
	}
	c := m.selClient
	b.WriteString(m.header("Client: " + c.ClientId))

	kv := func(label, value string) {
		if value == "" {
			value = styleSecondary.Render("—")
		}
		b.WriteString("  " + styleBold.Render(label+":") + "  " + value + "\n")
	}

	kv("Name", c.ClientName)
	kv("Description", c.Description)
	kv("Enabled", boolStr(c.Enabled))
	kv("Grant Types", strings.Join(c.AllowedGrantTypes, ", "))
	kv("Redirect URIs", strings.Join(c.RedirectUris, ", "))
	b.WriteString("\n")
	kv("Allow Offline Access", boolStr(c.AllowOfflineAccess))
	kv("Access Token Lifetime", intStr(c.AccessTokenLifetime)+" s")
	kv("Require PKCE", boolStr(c.RequirePkce))
	b.WriteString("\n")

	// Scopes summary — wrapped
	b.WriteString("  " + styleBold.Render("Allowed Scopes:") + "\n")
	if len(c.AllowedScopes) == 0 {
		b.WriteString("    " + styleSecondary.Render("(none)") + "\n")
	} else {
		b.WriteString(wrapItems(c.AllowedScopes, m.width-6, "    "))
	}
	b.WriteString("\n")

	// Secrets summary
	b.WriteString("  " + styleBold.Render(fmt.Sprintf("Secrets: %d", len(c.Secrets))) + "\n\n")

	b.WriteString(styleHelp.Render("s manage scopes   k manage secrets   d delete client   q back"))
	b.WriteString(m.statusBar())
	return b.String()
}

func (m Model) viewClientScopes() string {
	var b strings.Builder
	b.WriteString("\n")
	clientId := ""
	if m.selClient != nil {
		clientId = m.selClient.ClientId
	}
	b.WriteString(m.header("Scopes — " + clientId))
	if len(m.subTable.Rows()) == 0 {
		b.WriteString("  " + styleSecondary.Render("(no scopes)") + "\n")
	} else {
		b.WriteString(styleBorder.Render(m.subTable.View()) + "\n")
	}
	b.WriteString("\n" + styleHelp.Render("↑↓ navigate   n add scope   d remove selected   q back"))
	b.WriteString(m.statusBar())
	return b.String()
}

func (m Model) viewClientSecrets() string {
	var b strings.Builder
	b.WriteString("\n")
	clientId := ""
	if m.selClient != nil {
		clientId = m.selClient.ClientId
	}
	b.WriteString(m.header("Secrets — " + clientId))
	b.WriteString(styleError.Render("  Secret values are hashed — new values shown only at creation.") + "\n\n")
	if len(m.subTable.Rows()) == 0 {
		b.WriteString("  " + styleSecondary.Render("(no secrets)") + "\n")
	} else {
		b.WriteString(styleBorder.Render(m.subTable.View()) + "\n")
	}
	b.WriteString("\n" + styleHelp.Render("↑↓ navigate   n add secret   d delete selected   q back"))
	b.WriteString(m.statusBar())
	return b.String()
}
