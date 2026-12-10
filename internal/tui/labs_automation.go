package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/purpesec/htbmd-cli/internal/config"
	"github.com/purpesec/htbmd-cli/internal/labs"
)

type automationLoadedMsg struct {
	dir        string
	report     labs.Enumeration
	detectedIP string
	vpnFile    string
	vpnWarning string
	err        error
	saveErr    error
}

type prepLoadedMsg struct {
	dir  string
	prep labs.PrepReport
	err  error
}

func validateSudo(password string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	auth := exec.CommandContext(ctx, "sudo", "-S", "-p", "", "-v")
	auth.Stdin = strings.NewReader(password + "\n")
	auth.Stdout = io.Discard
	auth.Stderr = io.Discard
	return auth.Run()
}

type sudoAuthDoneMsg struct {
	intent string // "auto" or "vpn"
	err    error
}

type autoPipelineEventMsg struct {
	dir      string
	token    uint64
	phase    string
	vpn      *labs.VPNStatus
	targetIP string
	done     bool
	err      error
}

type vpnToggleDoneMsg struct {
	dir     string
	stopped bool
	vpn     labs.VPNStatus
	err     error
}

type enumEventMsg struct {
	dir     string
	token   uint64
	phase   string
	partial *labs.Enumeration
	done    *labs.EnumRunResult
}

type searchsploitDoneMsg struct {
	dir     string
	token   uint64
	results []labs.ServiceExploits
	err     error
}

const maxSearchsploitRows = 6

type labsAutomation struct {
	vpnDownloadStatus string
	sudoIntent        string
	validatingSudo    bool
	machine           labs.Machine
	dir               string
	report            labs.Enumeration
	issue             string
	vpnWarning        string
	loaded            bool
	view              viewport.Model

	prep            labs.PrepReport
	prepLoaded      bool
	installPassword textinput.Model
	details         bool

	vpnStatus       labs.VPNStatus
	pipelineRunning bool
	pipelineAuto    bool
	pipelineToken   uint64
	pipelinePhase   string
	pipelineCh      chan autoPipelineEventMsg
	pipelineCancel  context.CancelFunc

	enumRunning     bool
	enumToken       uint64
	enumPhase       string
	enumNotice      string
	enumInputActive bool
	enumInput       textinput.Model
	enumCh          chan enumEventMsg
	enumCancel      context.CancelFunc

	exploitRunning bool
	exploitToken   uint64
	exploitCancel  context.CancelFunc
	exploitResults []labs.ServiceExploits
	exploitNotice  string
}

func (m Model) currentHostEnv() labs.HostEnv {
	if m.hostEnv != nil {
		return m.hostEnv()
	}
	return labs.DetectHostEnv()
}

func (m Model) automationBoxDims() (boxW, innerW, vpH int) {
	boxW = max(60, m.width-4)
	innerW = max(40, boxW-4)
	vpH = max(6, m.height-7)
	return boxW, innerW, vpH
}

func (m Model) renderAutomationObjective() string {
	a := m.automation
	ip := strings.TrimSpace(a.machine.IP)
	ipTxt := stYellow.Render("pendiente")
	if ip != "" {
		ipTxt = stHTB.Bold(true).Render(ip)
	}
	vpnTxt := stYellow.Render("sin túnel")
	if a.vpnStatus.Connected && a.vpnStatus.IPv4 != "" {
		vpnTxt = stCyan.Render(Truncate(a.vpnStatus.Interface+" -> "+a.vpnStatus.IPv4, 30))
	} else if a.pipelineRunning {
		vpnTxt = stHTB.Render(m.spin.View() + " conectando")
	}
	return fmt.Sprintf(" %s   %s %s   %s %s",
		stBold.Render(Truncate(automationText(a.machine.Name), 18)),
		stDim.Render("OBJETIVO"), ipTxt, stDim.Render("VPN"), vpnTxt)
}

func (m *Model) cancelAutomationWork() {
	a := &m.automation
	if a.pipelineCancel != nil {
		a.pipelineCancel()
		a.pipelineCancel = nil
	}
	if a.enumCancel != nil {
		a.enumCancel()
		a.enumCancel = nil
	}
	if a.exploitCancel != nil {
		a.exploitCancel()
		a.exploitCancel = nil
	}
	a.pipelineRunning = false
	a.pipelineAuto = false
	a.enumRunning = false
	a.exploitRunning = false
	a.enumInputActive = false
	a.enumInput.Blur()
	a.sudoIntent = ""
	a.validatingSudo = false
	a.installPassword = textinput.Model{}
}

func (m Model) openLabsAutomation(mc labs.Machine) (tea.Model, tea.Cmd) {
	m.cancelAutomationWork()
	m.labsSearchActive = false
	m.labsSearch.Blur()
	m.wuSearchActive = false
	m.wuSearch.Blur()
	// Always clear any cached list IP so the live HTB API resolves/spawns this exact machine.
	mc.IP = ""
	dir := labs.MachineRuntimeDir(mc)
	input := textinput.New()
	input.Placeholder = "IP objetivo (ej. 10.129.1.1)"
	input.Prompt = "IP > "
	input.PromptStyle = stHTB
	input.TextStyle = stBold
	input.PlaceholderStyle = stDim
	input.Width = 36
	_, innerW, vpH := m.automationBoxDims()
	m.automation = labsAutomation{
		machine:   mc,
		dir:       dir,
		view:      viewport.New(innerW, vpH),
		enumInput: input,
	}
	m.screen = viewLabsAutomation
	m.updateAutomationContent()
	cmds := []tea.Cmd{m.refreshLabsAutomation(), m.refreshAutomationPrep()}
	if intelCmd := m.ensureMachineIntelCmd(mc); intelCmd != nil {
		cmds = append(cmds, intelCmd)
	}
	// Kali: auto-run VPN -> IP -> enumeration when tunnel is already up or sudo is cached.
	if m.autoStartPipeline && m.currentHostEnv().IsKali &&
		!m.automation.pipelineRunning && !m.automation.enumRunning {
		tunnelReady := m.hasActiveTunnel != nil && m.hasActiveTunnel(mc)
		if !tunnelReady && m.needsSudo != nil && m.needsSudo() {
			m.automation.enumNotice = "OpenVPN requiere autorización sudo (pulsa [a] para conectar)."
			m.updateAutomationContent()
		} else {
			m2, autoCmd := m.beginFullAutoPipelineMode(true)
			if mm, ok := m2.(Model); ok {
				m = mm
			}
			if autoCmd != nil {
				cmds = append(cmds, autoCmd)
			}
		}
	}
	return m, tea.Batch(cmds...)
}

func (m *Model) refreshLabsAutomation() tea.Cmd {
	dir, mc, token := m.automation.dir, m.automation.machine, m.settings.LabsToken
	enumActive := m.automation.enumRunning
	if m.automationBusy[dir] {
		return nil
	}
	if m.automationBusy == nil {
		m.automationBusy = make(map[string]bool)
	}
	m.automationBusy[dir] = true
	m.automation.issue = ""
	m.automation.vpnDownloadStatus = ""
	if token != "" && !labs.HasVPNProfile(dir) {
		m.automation.vpnDownloadStatus = "Descargando perfil .ovpn…"
		m.automation.vpnWarning = ""
	}
	m.updateAutomationContent()
	return func() tea.Msg {
		result := automationLoadedMsg{dir: dir}
		if err := os.MkdirAll(filepath.Join(dir, "vpn"), 0o700); err != nil {
			result.err = err
			return result
		}
		if !enumActive {
			labs.CleanPartialXMLs(filepath.Join(dir, "nmap", "xml"))
		}
		client, clientErr := labs.NewClient(token)

		// Download matching .ovpn into internal runtime cache if missing (no user workspace folders created).
		if !labs.HasVPNProfile(dir) {
			if clientErr != nil {
				result.vpnWarning = "Configura una sesión de HTB Labs para descargar el perfil."
			} else {
				dl, derr := labs.DownloadVPN(client, labs.MachineVPNProduct(mc), filepath.Join(dir, "vpn"))
				if derr != nil {
					result.vpnWarning = derr.Error()
				} else {
					result.vpnFile = dl.FilePath
				}
			}
		}

		// Check if HTB already assigned an active IP to this machine.
		if client != nil && strings.TrimSpace(mc.IP) == "" {
			if ip, _, _, _ := labs.FetchMachineTargetIP(client, mc); ip != "" {
				result.detectedIP = ip
			}
		}

		result.report, result.err = labs.ReadEnumeration(dir)
		return result
	}
}

func (m *Model) applyLabsAutomation(msg automationLoadedMsg) tea.Cmd {
	delete(m.automationBusy, msg.dir)
	if m.screen != viewLabsAutomation || msg.dir != m.automation.dir {
		return nil
	}
	a := &m.automation
	a.vpnWarning = msg.vpnWarning
	a.vpnDownloadStatus = ""
	if msg.vpnFile != "" {
		a.vpnDownloadStatus = "Perfil descargado: " + filepath.Base(msg.vpnFile)
	}
	if msg.detectedIP != "" && strings.TrimSpace(a.machine.IP) == "" {
		a.machine.IP = msg.detectedIP
	}
	if msg.err != nil {
		a.issue = "No se pudo leer el workspace: " + msg.err.Error()
	} else {
		a.loaded = true
		if serviceSignature(a.report.Services) != serviceSignature(msg.report.Services) {
			if a.exploitRunning && a.exploitCancel != nil {
				a.exploitCancel()
				a.exploitRunning = false
				a.exploitCancel = nil
				a.exploitToken = 0 // discard the in-flight SearchSploit result
				a.exploitNotice = "Servicios actualizados: pulsa [s] para volver a buscar exploits."
			}
			a.exploitResults = nil
		}
		a.report = msg.report
		if msg.saveErr != nil {
			a.issue = "No se pudo guardar " + labs.EnumerationFile + ": " + msg.saveErr.Error()
		}
	}
	m.updateAutomationContent()
	return m.refreshAutomationPrep()
}

func serviceSignature(services []labs.ObservedService) string {
	var b strings.Builder
	for _, svc := range services {
		fmt.Fprintf(&b, "%s|%s|%d|%s|%s\n", svc.Address, svc.Protocol, svc.Port, svc.Name, svc.Version)
	}
	return b.String()
}

// refreshAutomationPrep runs the local Preparación diagnostics in background.
func (m *Model) refreshAutomationPrep() tea.Cmd {
	dir := m.automation.dir
	key := dir + "|prep"
	if m.automationBusy[key] {
		return nil
	}
	if m.automationBusy == nil {
		m.automationBusy = make(map[string]bool)
	}
	m.automationBusy[key] = true
	ip := m.automation.machine.IP
	hostFn := m.hostEnv
	return func() tea.Msg {
		return prepLoadedMsg{dir: dir, prep: labs.CheckPreparationOpts(dir, ip, labs.PrepOptions{Host: hostFn})}
	}
}

func (m *Model) applyAutomationPrep(msg prepLoadedMsg) {
	delete(m.automationBusy, msg.dir+"|prep")
	if m.screen != viewLabsAutomation || msg.dir != m.automation.dir {
		return
	}
	m.automation.prepLoaded = true
	m.automation.prep = msg.prep
	if cur := labs.ActiveTunnelStatus(); cur.Connected {
		m.automation.vpnStatus = cur
	}
	m.updateAutomationContent()
}

func (m Model) runWithSudoIfNeeded(intent string, next func(Model) (tea.Model, tea.Cmd)) (tea.Model, tea.Cmd) {
	if intent == "auto" && m.hasActiveTunnel != nil && m.hasActiveTunnel(m.automation.machine) {
		return next(m)
	}
	needs := false
	if m.needsSudo != nil {
		needs = m.needsSudo()
	}
	if !needs {
		return next(m)
	}
	m.automation.issue = ""
	m.automation.sudoIntent = intent
	return m.promptSudo()
}

func (m Model) promptSudo() (tea.Model, tea.Cmd) {
	field := textinput.New()
	field.Prompt = "Contraseña sudo: "
	field.EchoMode = textinput.EchoPassword
	cmd := field.Focus()
	m.automation.installPassword = field
	return m, cmd
}

func (m Model) applySudoAuthDone(msg sudoAuthDoneMsg) (tea.Model, tea.Cmd) {
	m.automation.validatingSudo = false
	m.automation.sudoIntent = ""
	if msg.err != nil {
		m.automation.issue = "Autenticación sudo cancelada o fallida (OpenVPN requiere permisos sudo en Kali Linux)."
		m.updateAutomationContent()
		return m, nil
	}
	switch msg.intent {
	case "auto":
		return m.beginFullAutoPipeline()
	case "vpn":
		return m.beginVPNConnect()
	}
	return m, nil
}

func (m Model) beginFullAutoPipeline() (tea.Model, tea.Cmd) {
	return m.beginFullAutoPipelineMode(false)
}

// beginFullAutoPipelineMode runs VPN -> IP -> enumeration. auto=true means it was
// triggered by opening the card (it skips re-scanning when reports already exist).
func (m Model) beginFullAutoPipelineMode(auto bool) (tea.Model, tea.Cmd) {
	a := &m.automation
	if a.pipelineRunning || a.enumRunning {
		return m, nil
	}
	a.pipelineRunning = true
	a.pipelineAuto = auto
	a.pipelinePhase = "Iniciando VPN + detección de IP..."
	a.enumNotice = ""
	a.issue = ""
	m.enumSeq++
	token := m.enumSeq
	a.pipelineToken = token
	ctx, cancel := context.WithCancel(context.Background())
	a.pipelineCancel = cancel
	ch := make(chan autoPipelineEventMsg, 32)
	a.pipelineCh = ch

	dir := a.dir
	mc := a.machine
	labsToken := m.settings.LabsToken
	vpnStarter := m.vpnStarter
	ipResolver := m.ipResolver

	go func() {
		defer close(ch)
		emit := func(p string) {
			ch <- autoPipelineEventMsg{dir: dir, token: token, phase: p}
		}

		// 1. Download .ovpn (if needed) and start OpenVPN in background.
		var vpnSt labs.VPNStatus
		if vpnStarter != nil {
			st, err := vpnStarter(ctx, dir, mc, labsToken, emit)
			if err != nil {
				ch <- autoPipelineEventMsg{dir: dir, token: token, done: true, err: err}
				return
			}
			vpnSt = st
			vpnCopy := vpnSt
			ch <- autoPipelineEventMsg{
				dir:   dir,
				token: token,
				phase: fmt.Sprintf("VPN conectada (%s -> %s) · Buscando IP de %s...", vpnSt.Interface, vpnSt.IPv4, mc.Name),
				vpn:   &vpnCopy,
			}
		}

		// 2. Always resolve or spawn the live target IP for this exact machine on HTB Labs.
		targetIP := ""
		if ipResolver != nil {
			var err error
			targetIP, err = ipResolver(ctx, labsToken, mc, emit)
			if err != nil {
				vpnCopy := vpnSt
				ch <- autoPipelineEventMsg{dir: dir, token: token, vpn: &vpnCopy, done: true, err: err}
				return
			}
		} else {
			targetIP = strings.TrimSpace(mc.IP)
		}

		vpnCopy := vpnSt
		ch <- autoPipelineEventMsg{
			dir:      dir,
			token:    token,
			vpn:      &vpnCopy,
			targetIP: targetIP,
			done:     true,
		}
	}()

	m.updateAutomationContent()
	return m, waitAutoPipelineEventCmd(ch)
}

func waitAutoPipelineEventCmd(ch chan autoPipelineEventMsg) tea.Cmd {
	return func() tea.Msg {
		ev, ok := <-ch
		if !ok {
			return autoPipelineEventMsg{done: true, err: errors.New("el flujo automático terminó sin resultado")}
		}
		return ev
	}
}

func (m *Model) applyAutoPipelineEvent(msg autoPipelineEventMsg) tea.Cmd {
	a := &m.automation
	if msg.dir != a.dir || msg.token != a.pipelineToken {
		return nil
	}
	if msg.vpn != nil && (msg.vpn.Connected || msg.vpn.IPv4 != "") {
		a.vpnStatus = *msg.vpn
	}
	if msg.done {
		wasAuto := a.pipelineAuto
		a.pipelineRunning = false
		a.pipelineAuto = false
		a.pipelineCancel = nil
		if msg.err != nil {
			if errors.Is(msg.err, context.Canceled) {
				a.enumNotice = "Flujo automático detenido."
				m.updateAutomationContent()
				return m.refreshAutomationPrep()
			}
			a.issue = msg.err.Error()
			if !wasAuto && a.vpnStatus.Connected {
				// Explicit [a] press: open manual IP prompt if HTB couldn't auto-spawn/fetch IP.
				a.enumInputActive = true
				a.enumInput.SetValue("")
				a.enumInput.Focus()
			} else {
				// Auto-start failure must never trap keyboard focus in enumInputActive.
				a.enumInputActive = false
				a.enumInput.Blur()
				a.enumNotice = "Pulsa [a] para reintentar o [e] para escribir la IP manualmente."
			}
			m.updateAutomationContent()
			a.view.GotoTop()
			return m.refreshAutomationPrep()
		}

		if strings.TrimSpace(msg.targetIP) == "" {
			if !wasAuto {
				a.enumInputActive = true
				a.enumInput.SetValue("")
				a.enumInput.Focus()
				a.enumNotice = fmt.Sprintf("VPN activa (%s -> %s). Escribe la IP objetivo para enumerar.", a.vpnStatus.Interface, a.vpnStatus.IPv4)
			} else {
				a.enumInputActive = false
				a.enumInput.Blur()
				a.enumNotice = fmt.Sprintf("VPN activa (%s -> %s). Pulsa [a] para reintentar o [e] para escribir la IP.", a.vpnStatus.Interface, a.vpnStatus.IPv4)
			}
			m.updateAutomationContent()
			a.view.GotoTop()
			return m.refreshAutomationPrep()
		}

		a.machine.IP = msg.targetIP
		// Auto-opened card: don't repeat a long scan when reports already exist for this IP.
		if wasAuto && labs.HasEnumerationResults(a.dir, msg.targetIP) {
			a.enumNotice = fmt.Sprintf("VPN %s -> %s | Objetivo %s | Ya hay informes cargados ([a] fuerza una nueva enumeración).",
				a.vpnStatus.Interface, a.vpnStatus.IPv4, msg.targetIP)
			m.updateAutomationContent()
			return tea.Batch(m.refreshAutomationPrep(), m.refreshLabsAutomation())
		}
		a.enumNotice = fmt.Sprintf("VPN %s -> %s | Objetivo %s | Iniciando enumeración...",
			a.vpnStatus.Interface, a.vpnStatus.IPv4, msg.targetIP)
		m.updateAutomationContent()
		return tea.Batch(m.refreshAutomationPrep(), m.startEnumerationCmd(msg.targetIP))
	}

	a.pipelinePhase = msg.phase
	m.updateAutomationContent()
	return waitAutoPipelineEventCmd(a.pipelineCh)
}

func (m Model) beginVPNConnect() (tea.Model, tea.Cmd) {
	a := &m.automation
	if a.pipelineRunning {
		return m, nil
	}
	a.pipelineRunning = true
	a.pipelinePhase = "Conectando OpenVPN en segundo plano..."
	a.issue = ""
	a.enumNotice = ""
	ctx, cancel := context.WithCancel(context.Background())
	a.pipelineCancel = cancel

	dir, mc, token := a.dir, a.machine, m.settings.LabsToken
	starter := m.vpnStarter
	cmd := func() tea.Msg {
		if starter == nil {
			return vpnToggleDoneMsg{dir: dir, err: errors.New("gestor VPN no disponible")}
		}
		st, err := starter(ctx, dir, mc, token, nil)
		return vpnToggleDoneMsg{dir: dir, vpn: st, err: err}
	}
	m.updateAutomationContent()
	return m, cmd
}

func (m Model) beginVPNDisconnect() (tea.Model, tea.Cmd) {
	a := &m.automation
	a.pipelineRunning = true
	a.pipelinePhase = "Deteniendo OpenVPN en segundo plano..."
	a.issue = ""
	dir := a.dir
	stopper := m.vpnStopper
	cmd := func() tea.Msg {
		if stopper == nil {
			return vpnToggleDoneMsg{dir: dir, stopped: true}
		}
		err := stopper()
		return vpnToggleDoneMsg{dir: dir, stopped: true, err: err}
	}
	m.updateAutomationContent()
	return m, cmd
}

func (m *Model) applyVPNToggleDone(msg vpnToggleDoneMsg) tea.Cmd {
	a := &m.automation
	if msg.dir != a.dir {
		return nil
	}
	a.pipelineRunning = false
	a.pipelineCancel = nil
	if msg.err != nil {
		if !errors.Is(msg.err, context.Canceled) {
			a.issue = msg.err.Error()
		}
		m.updateAutomationContent()
		return m.refreshAutomationPrep()
	}
	if msg.stopped {
		a.vpnStatus = labs.VPNStatus{}
		a.enumNotice = "Túnel VPN en segundo plano desconectado."
	} else {
		a.vpnStatus = msg.vpn
		a.enumNotice = fmt.Sprintf("VPN conectada en 2do plano: %s -> %s (%s)", msg.vpn.Interface, msg.vpn.IPv4, msg.vpn.Profile)
	}
	m.updateAutomationContent()
	return m.refreshAutomationPrep()
}

// startEnumerationCmd launches the nmap enumeration in background and
// streams phase updates through enumEventMsg.
func (m *Model) startEnumerationCmd(ip string) tea.Cmd {
	a := &m.automation
	if a.enumRunning {
		return nil
	}
	host := m.currentHostEnv()
	if !host.IsKali {
		a.issue = fmt.Sprintf("La automatización solo funciona en Kali Linux (actual: %s). Ubícate en Kali Linux y ejecuta htb2md desde ahí.", host.PrettyName)
		m.updateAutomationContent()
		return nil
	}
	targetIP := strings.TrimSpace(ip)
	if len(a.report.Services) > 0 {
		for _, svc := range a.report.Services {
			if svc.Address.String() != targetIP {
				a.report.Services = nil
				a.report.Warnings = nil
				a.exploitResults = nil
				break
			}
		}
	}
	a.enumRunning = true
	a.enumPhase = "Iniciando..."
	a.issue = ""
	m.enumSeq++
	token := m.enumSeq
	a.enumToken = token
	ctx, cancel := context.WithCancel(context.Background())
	a.enumCancel = cancel
	ch := make(chan enumEventMsg, 64)
	a.enumCh = ch
	dir, wsDir := a.dir, a.dir
	runner := m.enumRunner
	hostFn := m.hostEnv
	go func() {
		defer close(ch)
		result := runner(ctx, labs.EnumRunOptions{
			WorkspaceDir: wsDir,
			TargetIP:     ip,
			Host:         hostFn,
			OnPhase:      func(phase string) { ch <- enumEventMsg{dir: dir, token: token, phase: phase} },
			OnPartial: func() {
				if rep, err := labs.ReadEnumeration(wsDir); err == nil {
					ch <- enumEventMsg{
						dir:     dir,
						token:   token,
						phase:   "Puertos detectados · identificando versiones...",
						partial: &rep,
					}
				}
			},
		})
		ch <- enumEventMsg{dir: dir, token: token, done: &result}
	}()
	m.updateAutomationContent()
	return waitEnumEventCmd(ch)
}

func waitEnumEventCmd(ch chan enumEventMsg) tea.Cmd {
	return func() tea.Msg {
		ev, ok := <-ch
		if !ok {
			return enumEventMsg{done: &labs.EnumRunResult{Err: errors.New("la enumeración terminó sin resultado")}}
		}
		return ev
	}
}

func (m *Model) applyEnumEvent(msg enumEventMsg) tea.Cmd {
	a := &m.automation
	if msg.dir != a.dir || msg.token != a.enumToken {
		return nil
	}
	if msg.done != nil {
		a.enumRunning = false
		a.enumCancel = nil
		res := msg.done
		switch {
		case res.Cancelled:
			a.enumNotice = "Enumeración detenida: los informes parciales quedan en " + config.ShortenHome(res.ScansDir)
		case res.Err != nil:
			a.enumNotice = "Enumeración falló: " + res.Err.Error()
		default:
			a.enumNotice = fmt.Sprintf("Enumeración terminada (%s). Pulsa [r] para actualizar el resumen.", res.Env)
		}
		m.updateAutomationContent()
		return m.refreshLabsAutomation()
	}
	if msg.partial != nil {
		a.report = *msg.partial
		a.loaded = true
	}
	a.enumPhase = msg.phase
	m.updateAutomationContent()
	return waitEnumEventCmd(m.automation.enumCh)
}

// triggerSearchSploit searches Exploit-DB for every observed port/service.
func (m Model) triggerSearchSploit() (tea.Model, tea.Cmd) {
	a := &m.automation
	if a.exploitRunning {
		return m, nil
	}
	if a.enumRunning || a.pipelineRunning {
		a.issue = "Espera a que termine la enumeración para buscar exploits."
		m.updateAutomationContent()
		return m, nil
	}
	host := m.currentHostEnv()
	if !host.IsKali {
		a.issue = fmt.Sprintf("SearchSploit solo se lanza en Kali Linux (actual: %s).", host.PrettyName)
		m.updateAutomationContent()
		return m, nil
	}
	if len(a.report.Services) == 0 {
		a.exploitNotice = "[!] No hay puertos observados: enumera primero con [a] o [e]."
		m.updateAutomationContent()
		return m, nil
	}

	services := append([]labs.ObservedService(nil), a.report.Services...)
	dir := a.dir
	searcher := m.exploitSearcher
	if searcher == nil {
		searcher = labs.SearchExploits
	}
	a.exploitRunning = true
	a.exploitNotice = ""
	a.exploitResults = nil
	a.issue = ""
	m.enumSeq++
	token := m.enumSeq
	a.exploitToken = token
	ctx, cancel := context.WithCancel(context.Background())
	a.exploitCancel = cancel
	m.updateAutomationContent()
	return m, func() tea.Msg {
		results, err := searcher(ctx, services)
		return searchsploitDoneMsg{dir: dir, token: token, results: results, err: err}
	}
}

func (m *Model) applySearchSploitDone(msg searchsploitDoneMsg) {
	a := &m.automation
	if msg.dir != a.dir || msg.token != a.exploitToken {
		return
	}
	a.exploitRunning = false
	a.exploitCancel = nil
	if msg.err != nil {
		if errors.Is(msg.err, context.Canceled) {
			a.exploitNotice = "Búsqueda SearchSploit detenida."
		} else {
			a.exploitNotice = "[!] " + msg.err.Error()
		}
		m.updateAutomationContent()
		return
	}
	a.exploitResults = msg.results
	a.exploitNotice = "[+] " + labs.FormatExploitSummary(msg.results) + " · pulsa [s] para rebuscar."
	m.updateAutomationContent()
}

func (m Model) triggerAutomationAuto() (tea.Model, tea.Cmd) {
	a := &m.automation
	if a.enumRunning || a.pipelineRunning {
		a.issue = "Ya hay un proceso en curso ([x] detiene)."
		m.updateAutomationContent()
		return m, nil
	}
	host := m.currentHostEnv()
	if !host.IsKali {
		a.issue = fmt.Sprintf("La automatización solo funciona en Kali Linux (actual: %s). Ubícate en Kali Linux y ejecuta htb2md desde ahí.", host.PrettyName)
		m.updateAutomationContent()
		return m, nil
	}
	return m.runWithSudoIfNeeded("auto", Model.beginFullAutoPipeline)
}

func (m Model) updateLabsAutomationKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	a := &m.automation
	key := strings.ToLower(msg.String())
	if a.validatingSudo {
		switch key {
		case "ctrl+c":
			return m, tea.Quit
		case "esc":
			a.validatingSudo = false
			a.sudoIntent = ""
			a.enumNotice = "Autorización sudo cancelada."
			m.updateAutomationContent()
			a.view.GotoTop()
			return m, nil
		}
		return m, nil
	}
	if a.sudoIntent != "" {
		switch key {
		case "ctrl+c":
			return m, tea.Quit
		case "esc":
			a.sudoIntent = ""
			a.installPassword = textinput.Model{}
		case "enter":
			intent := a.sudoIntent
			password := a.installPassword.Value()
			a.installPassword = textinput.Model{}
			a.validatingSudo = true
			return m, func() tea.Msg { return sudoAuthDoneMsg{intent: intent, err: validateSudo(password)} }
		default:
			var cmd tea.Cmd
			a.installPassword, cmd = a.installPassword.Update(msg)
			return m, cmd
		}
		return m, nil
	}
	if a.enumInputActive {
		switch key {
		case "ctrl+c":
			return m, tea.Quit
		case "esc":
			a.enumInputActive = false
			a.enumInput.Blur()
			m.updateAutomationContent()
			return m, nil
		case "enter":
			ip := strings.TrimSpace(a.enumInput.Value())
			if err := labs.ValidateTargetIP(ip); err != nil {
				a.issue = err.Error()
				m.updateAutomationContent()
				a.view.GotoTop()
				return m, nil
			}
			a.machine.IP = ip
			a.enumInputActive = false
			a.enumInput.Blur()
			return m, m.startEnumerationCmd(ip)
		}
		var cmd tea.Cmd
		a.enumInput, cmd = a.enumInput.Update(msg)
		m.updateAutomationContent()
		return m, cmd
	}
	switch key {
	case "ctrl+c":
		return m, tea.Quit
	case "1":
		m.cancelAutomationWork()
		return m.switchLabsTab(1)
	case "2":
		m.cancelAutomationWork()
		return m.switchLabsTab(2)
	case "3":
		m.cancelAutomationWork()
		return m.switchLabsTab(3)
	case "esc", "q":
		m.cancelAutomationWork()
		m.screen = viewLabsMachines
		for i, mc := range m.labsFiltered {
			if labs.MachineRuntimeDir(mc) == m.automation.dir {
				m.labsCursor = i
				m.clampLabsScroll()
				break
			}
		}
		return m, nil
	case "r":
		return m, tea.Batch(m.refreshLabsAutomation(), m.refreshAutomationPrep())
	case "?":
		a.details = !a.details
		m.updateAutomationContent()
		a.view.GotoTop()
		return m, nil
	case "m":
		return m.jumpToAcademyModules(a.machine)
	case "b":
		wu, _ := labs.ResolveMachineWriteup(a.machine, m.creatorCatalog, m.writeups)
		return m, m.openWriteupCmd(a.machine.ID, a.machine.Name, wu)
	case "a":
		res, cmd := m.triggerAutomationAuto()
		if mm, ok := res.(Model); ok {
			mm.automation.view.GotoTop()
			res = mm
		}
		return res, cmd
	case "v":
		if a.enumRunning || a.pipelineRunning {
			a.issue = "Ya hay un proceso en curso ([x] detiene)."
			m.updateAutomationContent()
			a.view.GotoTop()
			return m, nil
		}
		host := m.currentHostEnv()
		if !host.IsKali {
			a.issue = fmt.Sprintf("La VPN en segundo plano solo se lanza en Kali Linux (actual: %s). Ubícate en Kali Linux y ejecuta htb2md desde ahí.", host.PrettyName)
			m.updateAutomationContent()
			a.view.GotoTop()
			return m, nil
		}
		if a.vpnStatus.Connected && a.vpnStatus.Managed {
			return m.beginVPNDisconnect()
		}
		return m.runWithSudoIfNeeded("vpn", Model.beginVPNConnect)
	case "e":
		if a.enumRunning || a.pipelineRunning {
			a.issue = "Ya hay un proceso en curso ([x] detiene)."
			m.updateAutomationContent()
			a.view.GotoTop()
			return m, nil
		}
		host := m.currentHostEnv()
		if !host.IsKali {
			a.issue = fmt.Sprintf("La automatización solo funciona en Kali Linux (actual: %s). Ubícate en Kali Linux y ejecuta htb2md desde ahí.", host.PrettyName)
			m.updateAutomationContent()
			a.view.GotoTop()
			return m, nil
		}
		ip := strings.TrimSpace(a.machine.IP)
		if ip == "" {
			a.enumInputActive = true
			a.enumInput.SetValue("")
			a.enumInput.Focus()
			m.updateAutomationContent()
			a.view.GotoTop()
			return m, nil
		}
		if err := labs.ValidateTargetIP(ip); err != nil {
			a.issue = err.Error()
			m.updateAutomationContent()
			a.view.GotoTop()
			return m, nil
		}
		return m, m.startEnumerationCmd(ip)
	case "s":
		res, cmd := m.triggerSearchSploit()
		if mm, ok := res.(Model); ok {
			mm.automation.view.GotoTop()
			res = mm
		}
		return res, cmd
	case "x":
		if a.pipelineRunning && a.pipelineCancel != nil {
			a.pipelineCancel()
			a.pipelinePhase = "Deteniendo..."
		}
		if a.enumRunning && a.enumCancel != nil {
			a.enumCancel()
			a.enumPhase = "Deteniendo..."
		}
		if a.exploitRunning && a.exploitCancel != nil {
			a.exploitCancel()
			a.exploitNotice = "Deteniendo búsqueda SearchSploit..."
		}
		m.updateAutomationContent()
		return m, nil
	}
	var cmd tea.Cmd
	m.automation.view, cmd = m.automation.view.Update(msg)
	return m, cmd
}

func automationText(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
}

func (m *Model) updateAutomationContent() {
	a := &m.automation
	_, innerW, vpH := m.automationBoxDims()
	a.view.Width = innerW
	a.view.Height = vpH

	host := m.currentHostEnv()
	sepLine := stDim.Render("  " + strings.Repeat("-", max(20, min(innerW-4, 78))))

	var lines []string
	if !host.IsKali {
		lines = append(lines, stYellow.Render(Truncate("[!] Entorno "+automationText(host.PrettyName)+" · Para VPN + IP + Enumeración automática ([a]/[v]/[e]), ubícate en Kali Linux y ejecuta htb2md allí.", innerW)))
	} else if !a.pipelineRunning && !a.enumRunning && !a.exploitRunning && !a.enumInputActive {
		lines = append(lines, stHTB.Render("  [a] Auto"))
	}
	if a.vpnWarning != "" {
		lines = append(lines, stYellow.Render(Truncate("[~] VPN · "+automationText(a.vpnWarning), innerW)))
	}
	if a.vpnDownloadStatus != "" {
		lines = append(lines, stCyan.Render(Truncate("  VPN · "+automationText(a.vpnDownloadStatus), innerW)))
	}
	if a.issue != "" {
		lines = append(lines, stRed.Render(Truncate("[!] "+automationText(a.issue), innerW)))
	}
	if a.pipelineRunning {
		lines = append(lines, "", stHTB.Render(Truncate("[*] VPN / IP en progreso: "+automationText(a.pipelinePhase), innerW)))
	}
	if a.enumRunning {
		lines = append(lines, "", stHTB.Render(Truncate("[*] Enumeración en curso: "+automationText(a.enumPhase), innerW)))
	}
	if a.enumNotice != "" {
		lines = append(lines, "", stCyan.Render(Truncate("[+] "+automationText(a.enumNotice), innerW)))
	}
	if a.enumInputActive {
		lines = append(lines,
			"",
			stHTB.Render("IP objetivo (visible en el panel de HTB Labs):"),
			a.enumInput.View(),
			stDim.Render("[Enter] Iniciar enumeración   [Esc] Cancelar"),
		)
	}

	if a.prepLoaded && a.details {
		if len(lines) > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, stBold.Render("  PREPARACIÓN DEL ENTORNO"), sepLine)
		for _, it := range a.prep.Items {
			var iconStyled string
			switch it.Status {
			case labs.PrepOK:
				iconStyled = stGreen.Render("[+]")
			case labs.PrepMissing:
				iconStyled = stRed.Render("[!]")
			case labs.PrepWarn:
				iconStyled = stYellow.Render("[~]")
			default:
				iconStyled = stCyan.Render("[·]")
			}
			labelPad := fmt.Sprintf("%-14s", Truncate(automationText(it.Label), 14))
			detailMax := max(20, innerW-22)
			detailTxt := Truncate(automationText(it.Detail), detailMax)
			lines = append(lines, fmt.Sprintf("  %s %s %s",
				iconStyled, stBold.Render(labelPad), stText.Render(detailTxt)))
		}
	}

	if a.prepLoaded && !a.details {
		for _, it := range a.prep.Items {
			if it.Status == labs.PrepMissing || it.Status == labs.PrepWarn {
				lines = append(lines, stYellow.Render(Truncate("  ! "+it.Label+": "+automationText(it.Detail), innerW)))
			}
		}
	}
	if a.loaded {
		lines = append(lines,
			"",
			stBold.Render(fmt.Sprintf("  SERVICIOS OBSERVADOS (%d)", len(a.report.Services))),
			sepLine,
		)
		switch {
		case len(a.report.Evidence) == 0:
			lines = append(lines, stDim.Render("  Sin servicios escaneados aún. Pulsa [a] (VPN + IP + Enumerar) o [e] en Kali Linux."))
		case len(a.report.Services) == 0:
			lines = append(lines, stDim.Render("  Los informes XML disponibles no contienen puertos abiertos."))
		default:
			verW := max(20, innerW-44)
			hdr := fmt.Sprintf("  %-15s %-10s %-14s %s",
				"DIRECCIÓN", "PUERTO", "SERVICIO", "VERSIÓN")
			lines = append(lines, stDim.Render(Truncate(hdr, innerW)))
			for _, row := range a.report.Services {
				service := row.Name
				if service == "" {
					service = "sin-identificar"
				}
				addrPad := fmt.Sprintf("%-15s", Truncate(row.Address.String(), 15))
				portProto := fmt.Sprintf("%d/%s", row.Port, automationText(row.Protocol))
				portPad := fmt.Sprintf("%-10s", Truncate(portProto, 10))
				svcPad := fmt.Sprintf("%-14s", Truncate(automationText(service), 14))
				verTxt := Truncate(automationText(row.Version), verW)
				lines = append(lines, fmt.Sprintf("  %s %s %s %s",
					stText.Render(addrPad), stHTB.Render(portPad), stCyan.Render(svcPad), stText.Render(verTxt)))
			}
		}

		if len(a.report.Warnings) > 0 {
			lines = append(lines, "", stYellow.Render("  AVISOS DE LECTURA"), sepLine)
			for _, warning := range a.report.Warnings {
				lines = append(lines, "  "+stYellow.Render("! "+Truncate(automationText(warning), max(12, innerW-4))))
			}
		}
	}

	if a.exploitRunning || a.exploitNotice != "" || len(a.exploitResults) > 0 {
		lines = append(lines, "", stBold.Render("  EXPLOITS · SEARCHSPLOIT"), sepLine)
		if a.exploitRunning {
			lines = append(lines, stHTB.Render(Truncate("  "+m.spin.View()+" buscando en Exploit-DB por puerto/servicio...", innerW)))
		}
		if a.exploitNotice != "" {
			noticeStyle := stCyan
			if strings.HasPrefix(a.exploitNotice, "[!]") {
				noticeStyle = stRed
			}
			lines = append(lines, noticeStyle.Render(Truncate("  "+automationText(a.exploitNotice), innerW)))
		}
		for _, res := range a.exploitResults {
			portProto := fmt.Sprintf("%d/%s", res.Port, automationText(res.Protocol))
			name := res.Name
			if name == "" {
				name = "sin-identificar"
			}
			heading := fmt.Sprintf("  %-9s %s", portProto, automationText(name))
			if res.Version != "" {
				heading += " · " + automationText(res.Version)
			}
			countTxt := fmt.Sprintf("%d EDB", len(res.Hits))
			if res.Err != "" && len(res.Hits) == 0 {
				countTxt = "error"
			}
			heading = Truncate(heading, max(20, innerW-len(countTxt)-5))
			lines = append(lines, stHTB.Render(heading)+stDim.Render("  · "+countTxt))
			if res.Err != "" {
				lines = append(lines, stRed.Render(Truncate("    ! "+automationText(res.Err), max(20, innerW-4))))
			}
			if res.Note != "" {
				lines = append(lines, stDim.Render(Truncate("    "+automationText(res.Note), max(20, innerW-4))))
			}
			switch {
			case len(res.Hits) > 0:
				for i, hit := range res.Hits {
					if i >= maxSearchsploitRows {
						lines = append(lines, stDim.Render(fmt.Sprintf("    ... %d más", len(res.Hits)-maxSearchsploitRows)))
						break
					}
					meta := hit.Type
					if hit.Platform != "" {
						meta = strings.TrimSpace(meta + "/" + hit.Platform)
					}
					metaTxt := ""
					if meta != "" {
						metaTxt = " (" + automationText(meta) + ")"
					}
					marker := " "
					if hit.Port == fmt.Sprintf("%d", res.Port) {
						marker = "P"
					}
					plainPrefix := fmt.Sprintf("    %s EDB-%s%s ", marker, hit.EDBID, metaTxt)
					titleMax := max(12, innerW-len(plainPrefix)-1)
					titleTxt := Truncate(automationText(hit.Title), titleMax)
					if marker == "P" {
						lines = append(lines, stGreen.Render("    P")+
							stText.Render(plainPrefix[len("    P"):]+titleTxt))
					} else {
						lines = append(lines, stText.Render(Truncate(plainPrefix+titleTxt, innerW)))
					}
				}
				if res.Query != "" {
					lines = append(lines, stDim.Render(Truncate("    q: "+automationText(res.Query), innerW)))
				}
			case res.Err == "" && res.Note == "":
				lines = append(lines, stDim.Render(Truncate("    sin resultados en Exploit-DB", max(20, innerW-4))))
			}
		}
	}

	if intel, ok := m.intelForMachine(a.machine); ok && (len(intel.Modules) > 0 || intel.Source == "active-hidden") {
		lines = append(lines, "", stBold.Render("  MÓDULOS ACADEMY RELACIONADOS  [m] Ir / Descargar"), sepLine)
		if len(intel.Modules) > 0 {
			for _, ref := range intel.Modules {
				badge := m.academyModuleStatusBadge(ref.ID)
				row := fmt.Sprintf("  %s  %s", stCyan.Render(fmt.Sprintf("#%-3d", ref.ID)), stText.Render(Truncate(ref.Name, max(16, innerW-20))))
				if badge != "" {
					row += "  " + badge
				}
				lines = append(lines, row)
			}
		} else {
			lines = append(lines, stDim.Render("  Oculto por HTB (máquina activa · sin spoilers)."))
		}
		if len(intel.Tags) > 0 {
			lines = append(lines, "  "+stDim.Render("Tags: ")+stCyan.Render(Truncate(strings.Join(intel.Tags, ", "), max(16, innerW-10))))
		}
	}

	if wu, ok := labs.ResolveMachineWriteup(a.machine, m.creatorCatalog, m.writeups); ok && wu.BlogURL != "" {
		if wu.OfficialHTB {
			lines = append(lines, "", stBold.Render("  WRITEUP OFICIAL HTB  [b] Abrir PDF/Web"), sepLine)
			lines = append(lines, "  "+stCyan.Render(Truncate(wu.BlogURL, max(16, innerW-4))))
		} else {
			lines = append(lines, "", stBold.Render("  WRITEUP BLOG  [b] Abrir"), sepLine)
			lines = append(lines, "  "+stPurple.Render(Truncate(wu.BlogURL, max(16, innerW-4))))
		}
	}

	a.view.SetContent(strings.Join(lines, "\n"))
}

func (m Model) renderLabsAutomation() string {
	a := m.automation
	host := m.currentHostEnv()
	w := max(60, m.width-1)
	boxW, _, _ := m.automationBoxDims()

	statusBadge := stDim.Render("[XML / Local]")
	switch {
	case a.pipelineRunning:
		statusBadge = stHTB.Render("[" + m.spin.View() + " " + Truncate(automationText(a.pipelinePhase), 28) + "]")
	case a.enumRunning:
		statusBadge = stHTB.Render("[" + m.spin.View() + " " + Truncate(automationText(a.enumPhase), 28) + "]")
	case a.exploitRunning:
		statusBadge = stHTB.Render("[" + m.spin.View() + " SearchSploit]")
	case m.automationBusy[a.dir]:
		statusBadge = stDim.Render("[" + m.spin.View() + " preparando]")
	case a.loaded:
		statusBadge = stHTB.Render("[AUTOMATIZACIÓN]")
	}
	header := m.renderLabsSubnav(1, "  "+statusBadge)

	infoLine := m.renderAutomationObjective()

	box := stBox.Width(boxW).Padding(0, 1).Render(a.view.View())

	var footer string
	switch {
	case a.pipelineRunning || a.enumRunning || a.exploitRunning:
		footer = stHTB.Render("[x] Detener") + stDim.Render("  [r] Actualizar  [Up/Down] Scroll  [Esc] Máquinas")
	case host.IsKali:
		vpnLabel := "[v] VPN 2do plano"
		if a.vpnStatus.Connected && a.vpnStatus.Managed {
			vpnLabel = "[v] Desconectar VPN"
		}
		exploitLabel := ""
		if len(a.report.Services) > 0 {
			exploitLabel = "  [s] SearchSploit"
		}
		footer = stHTB.Render("[a] Auto (VPN+IP+Enum)") + stDim.Render("  "+vpnLabel+"  [e] Solo Enum"+exploitLabel+"  [r] Actualizar  [Esc] Máquinas")
	default:
		footer = stYellow.Render("[a/v/e] Solo en Kali") + stDim.Render("  [r] Actualizar  [Up/Down] Scroll  [1/2/3] Tabs  [Esc] Máquinas")
	}
	if a.sudoIntent != "" {
		body := stBold.Render("Conectar VPN") + "\n\n"
		if a.validatingSudo {
			body += m.spin.View() + " Autorizando OpenVPN…"
			footer = ""
		} else {
			body += "OpenVPN necesita permisos para abrir el túnel.\n\n" + a.installPassword.View()
			footer = stDim.Render("[Enter] Autorizar   [Esc] Cancelar")
		}
		box = stBox.Width(boxW).Padding(0, 1).Render(body)
	} else if a.enumInputActive {
		footer = ""
	} else if a.details {
		footer = stDim.Render("[?] Cerrar  ") + footer
	} else {
		footer = stDim.Render("[b] Writeup   [m] Modulos Academy   [?] Opciones y entorno   [Esc] Volver")
		if a.pipelineRunning || a.enumRunning || a.exploitRunning {
			footer = stHTB.Render("[x] Detener   ") + footer
		}
	}

	parts := []string{
		header,
		lipgloss.NewStyle().MaxWidth(w).Render(infoLine),
	}
	parts = append(parts,
		box,
		lipgloss.NewStyle().MaxWidth(w).Render(footer),
	)
	return lipgloss.JoinVertical(lipgloss.Left, parts...)
}
