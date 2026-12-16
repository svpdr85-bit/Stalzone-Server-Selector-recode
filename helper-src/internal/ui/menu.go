// Package ui renders the interactive menu shown when cli.exe has no arguments.
package ui

import (
	"os/exec"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/SilentBless/stalzone-tunnel-switcher/internal/buildinfo"
	"github.com/SilentBless/stalzone-tunnel-switcher/internal/elevate"
	"github.com/SilentBless/stalzone-tunnel-switcher/internal/i18n"
	"github.com/SilentBless/stalzone-tunnel-switcher/internal/installer"
)

const (
	brandName   = "STALZONE"
	productName = "Tunnel Switcher"
)

type screen int

const (
	screenMain screen = iota
	screenStartupWarning
	screenStatus
	screenLanguage
	screenAutoRegion
	screenTunnelRegions
	screenTunnelPools
	screenTunnelEndpoints
	screenTunnelSearch
	screenTunnelMode
	screenTunnelExclusions
	screenTunnelResults
)

type noticeKind int

const (
	noticeInfo noticeKind = iota
	noticeSuccess
	noticeWarning
	noticeError
)

const transientNoticeTTL = 5 * time.Second

type menuItem struct {
	label    string
	detail   string
	active   bool
	disabled bool
	tone     lipgloss.TerminalColor
	run      func(*menuModel) tea.Cmd
}

type menuModel struct {
	screen         screen
	selected       int
	width          int
	height         int
	catalog        *i18n.Catalog
	lang           i18n.Language
	statusEntries  []installer.Entry
	startupWarning string
	notice         string
	noticeKind     noticeKind
	noticeID       int
	tunnelMenu     tunnelMenuState
}

type actionResultMsg struct {
	kind noticeKind
	text string
}

type clearNoticeMsg struct {
	id int
}

// Run displays the top-level menu until the user chooses Exit.
func Run() error {
	catalog, err := i18n.Load()
	if err != nil {
		return err
	}

	prepareTerminal()
	lang := catalog.Resolve(i18n.Current())
	model := menuModel{catalog: catalog, lang: lang}
	if warning := installWarning(catalog, lang); warning != "" {
		model.screen = screenStartupWarning
		model.startupWarning = warning
	}

	_, err = tea.NewProgram(model, tea.WithAltScreen()).Run()
	return err
}

func (m menuModel) Init() tea.Cmd {
	return nil
}

func (m menuModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		return m.handleKey(msg)
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil
	case actionResultMsg:
		return m, m.setNotice(msg.kind, msg.text)
	case tunnelExportMsg:
		var cmd tea.Cmd
		switch {
		case msg.err != nil:
			cmd = m.setNotice(noticeError, m.t(i18n.NoticeExportFailed, msg.err.Error()))
		case msg.empty:
			cmd = m.setNotice(noticeWarning, m.t(i18n.NoticeExportNone))
		default:
			openInNotepad(msg.path)
			if msg.missing != "" {
				cmd = m.setNotice(noticeWarning, m.t(i18n.NoticeExportPartial, msg.path, msg.missing))
			} else {
				cmd = m.setNotice(noticeSuccess, m.t(i18n.NoticeExportDone, msg.path))
			}
		}
		return m, cmd
	case clearNoticeMsg:
		if m.noticeID == msg.id {
			m.clearNotice()
		}
		return m, nil
	default:
		if cmd, handled := m.updateTunnel(msg); handled {
			m.clampSelection()
			return m, cmd
		}
		return m, nil
	}
}

func (m menuModel) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "ctrl+c", "q", "й":
		return m, tea.Quit
	case "esc", "backspace", "left":
		m.goBack()
		return m, nil
	case "up", "k", "л":
		if m.selected > 0 {
			m.selected--
		} else {
			m.selected = len(m.items()) - 1
		}
		return m, nil
	case "down", "j", "о":
		if max := len(m.items()) - 1; m.selected < max {
			m.selected++
		} else {
			m.selected = 0
		}
		return m, nil
	case "enter", " ":
		items := m.items()
		if len(items) == 0 || m.selected >= len(items) {
			return m, nil
		}
		if items[m.selected].disabled || items[m.selected].run == nil {
			return m, nil
		}
		cmd := items[m.selected].run(&m)
		return m, cmd
	default:
		return m, nil
	}
}

func (m *menuModel) goBack() {
	switch m.screen {
	case screenStartupWarning:
		m.ignoreStartupWarning()
	case screenMain:
		return
	case screenLanguage, screenAutoRegion, screenTunnelRegions:
		m.openMain()
	case screenTunnelPools:
		m.showTunnelRegions()
	case screenTunnelEndpoints:
		m.showTunnelPools()
	case screenTunnelSearch:
		m.showTunnelPools()
	case screenTunnelMode:
		m.returnFromTunnelMode()
	case screenTunnelExclusions:
		m.returnFromTunnelExclusions()
	case screenTunnelResults:
		m.showTunnelSearch()
	default:
		m.openMain()
	}
}

func (m *menuModel) openMain() {
	m.stopTunnelProbes()
	m.stopTunnelCatalog()
	m.tunnelMenu.catalogRequest++
	m.screen = screenMain
	m.selected = 0
	m.statusEntries = nil
}

func (m *menuModel) ignoreStartupWarning() {
	m.openMain()
	m.clearNotice()
}

func (m *menuModel) openStatus() {
	m.screen = screenStatus
	m.selected = 0
	m.statusEntries = installer.Status()
	m.clearNotice()
}

func (m *menuModel) openLanguage() {
	m.screen = screenLanguage
	m.selected = 0
	m.clearNotice()
}

func (m menuModel) items() []menuItem {
	switch m.screen {
	case screenStartupWarning:
		return m.startupWarningItems()
	case screenStatus:
		return m.statusItems()
	case screenLanguage:
		return m.languageItems()
	case screenAutoRegion:
		return m.autoRegionItems()
	case screenTunnelRegions,
		screenTunnelPools,
		screenTunnelEndpoints,
		screenTunnelSearch,
		screenTunnelMode,
		screenTunnelExclusions,
		screenTunnelResults:
		return m.tunnelItems()
	default:
		return m.mainItems()
	}
}

func (m menuModel) startupWarningItems() []menuItem {
	return []menuItem{
		{
			label:  m.t(i18n.MainInstallLabel),
			detail: m.t(i18n.MainInstallDetail),
			run:    (*menuModel).install,
		},
		{
			label:  m.t(i18n.StartupIgnoreLabel),
			detail: m.t(i18n.StartupIgnoreDetail),
			run: func(m *menuModel) tea.Cmd {
				m.ignoreStartupWarning()
				return nil
			},
		},
	}
}

func (m menuModel) mainItems() []menuItem {
	return []menuItem{
		{
			label:  m.t(i18n.MainInstallLabel),
			detail: m.t(i18n.MainInstallDetail),
			run:    (*menuModel).install,
		},
		{
			label:  m.t(i18n.MainUninstallLabel),
			detail: m.t(i18n.MainUninstallDetail),
			run: func(m *menuModel) tea.Cmd {
				m.setStickyNotice(noticeInfo, m.t(i18n.NoticeRemovingHook))
				return uninstallCmd(m.catalog, m.lang)
			},
		},
		{
			label:  m.t(i18n.MainStatusLabel),
			detail: m.t(i18n.MainStatusDetail),
			run: func(m *menuModel) tea.Cmd {
				m.openStatus()
				return nil
			},
		},
		{
			label:  m.t(i18n.MainTunnelLabel),
			detail: m.t(i18n.MainTunnelDetail),
			run: func(m *menuModel) tea.Cmd {
				return m.openTunnel()
			},
		},
		{
			label:  m.t(i18n.AutoRegionLabel),
			detail: m.t(i18n.AutoRegionDetail),
			run:    (*menuModel).openAutoRegion,
		},
		{
			label:  m.t(i18n.MainLanguageLabel),
			detail: m.t(i18n.MainLanguageDetail),
			run: func(m *menuModel) tea.Cmd {
				m.openLanguage()
				return nil
			},
		},
		{
			label:  m.t(i18n.MainExportLabel),
			detail: m.t(i18n.MainExportDetail),
			run: func(m *menuModel) tea.Cmd {
				return m.exportTunnels()
			},
		},
		{
			label:  m.t(i18n.MainExitLabel),
			detail: m.t(i18n.MainExitDetail),
			run: func(m *menuModel) tea.Cmd {
				return tea.Quit
			},
		},
	}
}

func (m *menuModel) install() tea.Cmd {
	if warning := installWarning(m.catalog, m.lang); warning != "" {
		return m.setNotice(noticeError, warning)
	}
	if m.screen == screenStartupWarning {
		m.openMain()
	}
	m.setStickyNotice(noticeInfo, m.t(i18n.NoticeRequestAdmin))
	return installCmd(m.catalog, m.lang)
}

func (m menuModel) languageItems() []menuItem {
	available := m.catalog.Available()
	items := make([]menuItem, 0, len(available)+1)
	for _, lang := range available {
		l := lang
		items = append(items, menuItem{
			label:  m.catalog.DisplayName(l),
			detail: m.languageDetail(l),
			active: l == m.lang,
			run: func(m *menuModel) tea.Cmd {
				if err := i18n.Set(l); err != nil {
					return m.setNotice(noticeError, err.Error())
				}
				m.lang = l
				m.openMain()
				return m.setNotice(
					noticeSuccess,
					m.t(i18n.NoticeLanguageSelected, m.catalog.DisplayName(l)),
				)
			},
		})
	}
	items = append(items, menuItem{
		label:  m.t(i18n.BackLabel),
		detail: m.t(i18n.BackMain),
		run: func(m *menuModel) tea.Cmd {
			m.openMain()
			return nil
		},
	})
	return items
}

func (m menuModel) languageDetail(lang i18n.Language) string {
	switch lang {
	case i18n.Russian:
		return m.t(i18n.LanguageRussianDetail)
	default:
		return m.t(i18n.LanguageEnglishDetail)
	}
}

func (m menuModel) statusItems() []menuItem {
	return []menuItem{
		{
			label:  m.t(i18n.BackLabel),
			detail: m.t(i18n.BackMain),
			run: func(m *menuModel) tea.Cmd {
				m.openMain()
				return nil
			},
		},
	}
}

func (m menuModel) View() string {
	contentWidth := m.contentWidth()
	body := m.screenBody()
	detail := m.selectedDetail()

	var before strings.Builder
	before.WriteString(topBar(contentWidth))
	before.WriteString("\n\n")
	before.WriteString(m.screenTitle())
	before.WriteString("\n\n")

	if body != "" {
		before.WriteString(body)
		before.WriteString("\n\n")
	}

	var after strings.Builder
	if detail != "" {
		after.WriteString("\n\n")
		after.WriteString(detailBoxStyle.Width(contentWidth).Render(detail))
	}
	if m.notice != "" {
		after.WriteString("\n\n")
		after.WriteString(m.renderNotice())
	}
	after.WriteString("\n\n")
	after.WriteString(m.footer(contentWidth))

	items := m.items()
	itemRows := m.itemRowBudget(before.String(), after.String())
	var renderedItems string
	if m.screen == screenTunnelResults {
		renderedItems = m.renderTunnelResultWindow(items, contentWidth, itemRows)
	} else {
		renderedItems = renderItemWindow(items, m.selected, contentWidth, itemRows)
	}

	content := before.String() + renderedItems + after.String()
	panel := panelStyle.Width(m.panelWidth()).Render(content)
	return m.renderCanvas(panel)
}

func (m menuModel) itemRowBudget(before, after string) int {
	if m.height <= 0 {
		return len(m.items())
	}

	fixedPanel := panelStyle.
		Width(m.panelWidth()).
		Render(before + after)
	fixedCanvas := appStyle.
		Width(maxInt(m.width, m.panelWidth()+4)).
		Render(fixedPanel)
	return maxInt(1, m.height-lipgloss.Height(fixedCanvas))
}

func (m menuModel) panelWidth() int {
	if m.width <= 0 {
		return defaultPanelWidth
	}
	available := m.width - 4
	return clampInt(available, minPanelWidth, maxPanelWidth)
}

func (m menuModel) itemWidth() int {
	return maxInt(36, m.panelWidth()-6)
}

func (m menuModel) contentWidth() int {
	return m.itemWidth()
}

func (m menuModel) renderCanvas(panel string) string {
	width := maxInt(m.width, m.panelWidth()+4)
	height := maxInt(m.height, lipgloss.Height(panel)+4)
	return appStyle.Width(width).Height(height).Render(panel)
}

func (m menuModel) selectedDetail() string {
	items := m.items()
	if len(items) == 0 || m.selected < 0 || m.selected >= len(items) {
		return ""
	}
	return items[m.selected].detail
}

func (m *menuModel) clampSelection() {
	max := len(m.items()) - 1
	switch {
	case max < 0:
		m.selected = 0
	case m.selected > max:
		m.selected = max
	case m.selected < 0:
		m.selected = 0
	}
}

func (m menuModel) t(key i18n.Key, args ...any) string {
	return m.catalog.T(m.lang, key, args...)
}

func topBar(width int) string {
	left := brandStyle.Render(brandName) + productStyle.Render(productName)
	right := versionStyle.Render("by SilentBless")
	if lipgloss.Width(left)+1+lipgloss.Width(right) > width {
		return renderSolidRow(width, colorSurface, left)
	}
	return renderSplitRow(width, colorSurface, left, right)
}

func (m menuModel) footer(width int) string {
	help := helpStyle.Render(m.t(i18n.FooterHelp))
	version := versionStyle.Render(buildLabel())
	if lipgloss.Width(help)+1+lipgloss.Width(version) > width {
		help = helpStyle.Render(m.t(i18n.FooterHelpShort))
	}
	if lipgloss.Width(help)+1+lipgloss.Width(version) > width {
		return renderSplitRow(width, colorSurface, "", version)
	}
	return renderSplitRow(width, colorSurface, help, version)
}

func buildLabel() string {
	if buildinfo.Commit == "" || buildinfo.Commit == "unknown" {
		return buildinfo.Version
	}
	return buildinfo.Version + " - " + buildinfo.Commit
}

func (m menuModel) screenTitle() string {
	switch m.screen {
	case screenStartupWarning:
		return sectionStyle.Render(m.t(i18n.TitleSetup))
	case screenStatus:
		return sectionStyle.Render(m.t(i18n.TitleStatus))
	case screenLanguage:
		return sectionStyle.Render(m.t(i18n.TitleLanguage))
	case screenAutoRegion:
		return sectionStyle.Render(m.t(i18n.AutoRegionLabel))
	case screenTunnelRegions,
		screenTunnelPools,
		screenTunnelEndpoints,
		screenTunnelSearch,
		screenTunnelMode,
		screenTunnelExclusions,
		screenTunnelResults:
		return m.tunnelTitle()
	default:
		return sectionStyle.Render(m.t(i18n.TitleMain))
	}
}

func (m menuModel) screenBody() string {
	switch m.screen {
	case screenStartupWarning:
		return warningBoxStyle.Width(m.contentWidth()).Render(m.startupWarning)
	case screenStatus:
		return m.statusBody()
	case screenLanguage:
		return mutedStyle.Render(m.t(i18n.LanguageBody))
	case screenAutoRegion:
		return mutedStyle.Width(m.contentWidth()).Render(m.t(i18n.AutoRegionBody))
	case screenTunnelRegions,
		screenTunnelPools,
		screenTunnelEndpoints,
		screenTunnelSearch,
		screenTunnelMode,
		screenTunnelExclusions,
		screenTunnelResults:
		return m.tunnelBody()
	}
	return ""
}

func (m menuModel) statusBody() string {
	lines := statusLines(m.catalog, m.lang, m.statusEntries)
	for i := range lines {
		lines[i] = mutedStyle.Render(lines[i])
	}
	return strings.Join(lines, "\n")
}

func (m menuModel) renderNotice() string {
	switch m.noticeKind {
	case noticeSuccess:
		return successStyle.Render(m.notice)
	case noticeWarning:
		return warningStyle.Render(m.notice)
	case noticeError:
		return errorStyle.Render(m.notice)
	default:
		return infoStyle.Render(m.notice)
	}
}

func (m *menuModel) setNotice(kind noticeKind, text string) tea.Cmd {
	if text == "" {
		m.clearNotice()
		return nil
	}

	m.noticeID++
	id := m.noticeID
	m.noticeKind = kind
	m.notice = text

	if !noticeAutoClears(kind) {
		return nil
	}
	return clearNoticeAfter(id)
}

func (m *menuModel) setStickyNotice(kind noticeKind, text string) {
	m.noticeID++
	m.noticeKind = kind
	m.notice = text
}

func (m *menuModel) clearNotice() {
	m.noticeID++
	m.notice = ""
}

func noticeAutoClears(kind noticeKind) bool {
	return kind == noticeSuccess || kind == noticeError
}

func clearNoticeAfter(id int) tea.Cmd {
	return tea.Tick(transientNoticeTTL, func(time.Time) tea.Msg {
		return clearNoticeMsg{id: id}
	})
}

func renderItems(items []menuItem, selected int, width int) string {
	if len(items) == 0 {
		return ""
	}

	lines := make([]string, 0, len(items))
	for i, item := range items {
		lines = append(lines, renderItem(item, i == selected, width))
	}
	return lipgloss.JoinVertical(lipgloss.Left, lines...)
}

func renderItemWindow(
	items []menuItem,
	selected,
	width,
	maxRows int,
) string {
	if len(items) == 0 || maxRows <= 0 {
		return ""
	}
	selected = clampInt(selected, 0, len(items)-1)
	if len(items) <= maxRows {
		return renderItems(items, selected, width)
	}
	if maxRows < 3 {
		start := clampInt(selected-maxRows/2, 0, len(items)-maxRows)
		return renderItems(items[start:start+maxRows], selected-start, width)
	}

	itemRows := maxRows - 2
	start := clampInt(selected-itemRows/2, 0, len(items)-itemRows)
	end := start + itemRows

	lines := make([]string, 0, maxRows)
	if start > 0 {
		lines = append(lines, renderListBoundary(width, "^"))
	}
	rendered := renderItems(items[start:end], selected-start, width)
	if rendered != "" {
		lines = append(lines, rendered)
	}
	if end < len(items) {
		lines = append(lines, renderListBoundary(width, "v"))
	}
	return lipgloss.JoinVertical(lipgloss.Left, lines...)
}

func renderListBoundary(width int, marker string) string {
	return renderSolidRow(
		width,
		colorSurface,
		rowTextStyle(colorSurface, colorMuted).Render("  "+marker),
	)
}

func renderItem(item menuItem, selected bool, width int) string {
	bg := colorSurface
	markerColor := colorMuted
	var labelColor lipgloss.TerminalColor = colorText
	if selected {
		bg = colorSelected
		markerColor = colorBlue
	}
	if item.tone != nil {
		labelColor = item.tone
	}
	if item.disabled {
		labelColor = colorMuted
	}

	cursor := " "
	if selected {
		cursor = ">"
	}
	active := " "
	if item.active {
		active = "*"
	}

	labelStyle := rowTextStyle(bg, labelColor)
	if item.active {
		labelStyle = labelStyle.Bold(true)
		if !item.disabled && item.tone == nil {
			labelStyle = labelStyle.Foreground(colorGreen)
		}
	}
	label := labelStyle.Render(truncateMiddle(item.label, maxInt(0, width-4)))
	markerStyle := rowTextStyle(bg, markerColor)
	if selected {
		markerStyle = markerStyle.Bold(true)
	}
	return renderSolidRow(
		width,
		bg,
		markerStyle.Render(cursor),
		rowTextStyle(bg, colorMuted).Render(" "),
		markerStyle.Render(active),
		rowTextStyle(bg, colorMuted).Render(" "),
		label,
	)
}

func installCmd(catalog *i18n.Catalog, lang i18n.Language) tea.Cmd {
	return func() tea.Msg {
		code, err := elevate.Run("install")
		switch {
		case err != nil:
			return actionResultMsg{kind: noticeError, text: err.Error()}
		case code != 0:
			return actionResultMsg{kind: noticeError, text: catalog.T(lang, i18n.NoticeInstallFailed, code)}
		default:
			return actionResultMsg{kind: noticeSuccess, text: catalog.T(lang, i18n.NoticeInstallDone)}
		}
	}
}

func openInNotepad(path string) {
	if path == "" {
		return
	}
	_ = exec.Command("notepad.exe", path).Start() // .Start() doesn't block parent
}

func uninstallCmd(catalog *i18n.Catalog, lang i18n.Language) tea.Cmd {
	return func() tea.Msg {
		code, err := elevate.Run("uninstall")
		if err != nil {
			return actionResultMsg{kind: noticeError, text: err.Error()}
		}
		if code != 0 {
			return actionResultMsg{kind: noticeError, text: catalog.T(lang, i18n.NoticeUninstallFailed, code)}
		}
		return actionResultMsg{kind: noticeSuccess, text: catalog.T(lang, i18n.NoticeUninstallDone)}
	}
}

func statusLines(catalog *i18n.Catalog, lang i18n.Language, entries []installer.Entry) []string {
	if len(entries) == 0 {
		return []string{catalog.T(lang, i18n.StatusNone)}
	}
	lines := make([]string, 0, len(entries))
	for _, e := range entries {
		switch {
		case e.Err != nil:
			lines = append(lines, catalog.T(lang, i18n.StatusReadFailed, e.Target, e.Err.Error()))
		case !e.Installed:
			lines = append(lines, catalog.T(lang, i18n.StatusNotInstalled, e.Target))
		case e.Owned:
			lines = append(lines, catalog.T(lang, i18n.StatusInstalled, e.Target))
		default:
			lines = append(lines, catalog.T(lang, i18n.StatusForeign, e.Target))
		}
	}
	return lines
}

func installWarning(catalog *i18n.Catalog, lang i18n.Language) string {
	_, exists, err := installer.LocalServiceExists()
	if err != nil {
		return catalog.T(lang, i18n.WarnServiceCheck, err.Error())
	}
	if !exists {
		return catalog.T(lang, i18n.WarnServiceMiss)
	}

	for _, entry := range installer.Status() {
		if entry.Err != nil {
			return catalog.T(lang, i18n.StatusReadFailed, entry.Target, entry.Err.Error())
		}
		if entry.Installed && !entry.Owned {
			return catalog.T(lang, i18n.WarnHookOther, entry.Target)
		}
	}
	return ""
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func renderSolidRow(width int, bg lipgloss.TerminalColor, parts ...string) string {
	content := strings.Join(parts, "")
	if padding := width - lipgloss.Width(content); padding > 0 {
		content += lipgloss.NewStyle().
			Background(bg).
			Render(strings.Repeat(" ", padding))
	}
	return content
}

func renderSplitRow(width int, bg lipgloss.TerminalColor, left, right string) string {
	spacing := width - lipgloss.Width(left) - lipgloss.Width(right)
	if spacing < 1 {
		return renderSolidRow(width, bg, left)
	}
	return strings.Join([]string{
		left,
		lipgloss.NewStyle().Background(bg).Render(strings.Repeat(" ", spacing)),
		right,
	}, "")
}

func rowTextStyle(bg lipgloss.TerminalColor, fg lipgloss.TerminalColor) lipgloss.Style {
	return lipgloss.NewStyle().Foreground(fg).Background(bg)
}

func surfaceSpace() string {
	return rowTextStyle(colorSurface, colorText).Render(" ")
}

func truncateMiddle(s string, maxWidth int) string {
	if maxWidth <= 0 || lipgloss.Width(s) <= maxWidth {
		return s
	}

	runes := []rune(s)
	if maxWidth <= 3 {
		return string(runes[:minInt(maxWidth, len(runes))])
	}

	left := (maxWidth - 3) / 2
	right := maxWidth - 3 - left
	return string(runes[:minInt(left, len(runes))]) + "..." + string(runes[maxInt(0, len(runes)-right):])
}

var (
	minPanelWidth     = 58
	defaultPanelWidth = 92
	maxPanelWidth     = 112

	colorCanvas   = lipgloss.Color("#0E1116")
	colorSurface  = lipgloss.Color("#141A22")
	colorRaised   = lipgloss.Color("#1B2630")
	colorSelected = lipgloss.Color("#1A2028")
	colorLine     = lipgloss.Color("#52798A")
	colorCream    = lipgloss.Color("#E8DFC9")
	colorText     = lipgloss.Color("#C9D1D9")
	colorMuted    = lipgloss.Color("#8B98A7")
	colorBlue     = lipgloss.Color("#8CBFD4")
	colorRed      = lipgloss.Color("#C98282")
	colorGreen    = lipgloss.Color("#9BCBB1")
	colorAmber    = lipgloss.Color("#D9B97A")

	appStyle = lipgloss.NewStyle().
			Background(colorCanvas).
			Padding(2, 2, 1, 2)

	panelStyle = lipgloss.NewStyle().
			Foreground(colorText).
			Background(colorSurface).
			Border(lipgloss.RoundedBorder()).
			BorderForeground(colorLine).
			Padding(1, 2)

	brandStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(colorCream).
			Background(colorLine).
			Padding(0, 1)

	productStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(colorCream).
			Background(lipgloss.Color("#7A3D3D")).
			Padding(0, 1)

	versionStyle = lipgloss.NewStyle().
			Foreground(colorMuted).
			Background(colorSurface)

	detailBoxStyle = lipgloss.NewStyle().
			Foreground(colorMuted).
			Background(colorRaised).
			Padding(0, 1)

	warningBoxStyle = lipgloss.NewStyle().
			Foreground(colorAmber).
			Background(colorRaised).
			Padding(0, 1)

	sectionStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(colorBlue).
			Background(colorSurface)

	itemStyle = lipgloss.NewStyle().
			Foreground(colorText).
			Background(colorSurface).
			Padding(0, 1)

	selectedStyle = lipgloss.NewStyle().
			Padding(0, 1).
			Foreground(colorText).
			Background(colorSelected)

	itemMarkerStyle = lipgloss.NewStyle().
			Foreground(colorMuted).
			Background(colorSurface)

	selectedMarkerStyle = lipgloss.NewStyle().
				Foreground(colorBlue).
				Background(colorSelected).
				Bold(true)

	itemLabelStyle = lipgloss.NewStyle().
			Foreground(colorText).
			Background(colorSurface)

	selectedLabelStyle = lipgloss.NewStyle().
				Foreground(colorText).
				Background(colorSelected)

	itemDetailStyle = lipgloss.NewStyle().
			Foreground(colorMuted).
			Background(colorSurface)

	selectedDetailStyle = lipgloss.NewStyle().
				Foreground(colorMuted).
				Background(colorSelected)

	itemActiveStyle = lipgloss.NewStyle().
			Foreground(colorGreen).
			Background(colorSurface).
			Bold(true)

	selectedActiveStyle = lipgloss.NewStyle().
				Foreground(colorGreen).
				Background(colorSelected).
				Bold(true)

	mutedStyle = lipgloss.NewStyle().
			Foreground(colorMuted).
			Background(colorSurface)

	activeStyle = lipgloss.NewStyle().
			Foreground(colorGreen).
			Background(colorSurface).
			Bold(true)

	infoStyle = lipgloss.NewStyle().
			Foreground(colorBlue).
			Background(colorSurface)

	successStyle = lipgloss.NewStyle().
			Foreground(colorGreen).
			Background(colorSurface).
			Bold(true)

	warningStyle = lipgloss.NewStyle().
			Foreground(colorAmber).
			Background(colorSurface).
			Bold(true)

	errorStyle = lipgloss.NewStyle().
			Foreground(colorRed).
			Background(colorSurface).
			Bold(true)

	helpStyle = lipgloss.NewStyle().
			Foreground(colorMuted).
			Background(colorSurface)
)
