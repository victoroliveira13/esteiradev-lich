package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/lichdotdev/lich/extension"
	"github.com/lichdotdev/lich/extension/i18n"
)

const (
	onFlowNew    extension.Handler = "flowNew"
	onFlowEdit   extension.Handler = "flowEdit"
	onFlowClose  extension.Handler = "flowClose"
	onFlowSave   extension.Handler = "flowSave"
	onFlowDelete extension.Handler = "flowDelete"
	onFlowTest   extension.Handler = "flowTest"
	onFlowKind                     = "flowKind:"
	onFlowField                    = "flowField:"
	onFlowMine   extension.Handler = "flowMine"
	onFlowSel                      = "flowSel:"
	onFlowFind   extension.Handler = "flowFind"
	onFlowConn   extension.Handler = "flowConnect"
	onFlowReconn extension.Handler = "flowReconnect"
	onFlowAdv    extension.Handler = "flowAdvanced"
	// A list longer than this opens as a panel with a filter, not a menu.
	maxMenu = 15

	arquivoSegredos = "segredos.json"
	fonteYouTrack = "youtrack"
	fonteComandos = "comandos"
)

// youtrack is a flow fed by a YouTrack project, from which the settings
// screen writes the flow's commands over the scripts in exemplos/.
type youtrack struct {
	URL     string `json:"url"`
	Projeto string `json:"projeto"`
	// ProjetoID is the project's database id, which the admin API takes.
	ProjetoID string `json:"projetoId,omitempty"`
	// Campo holds the demand's state; AFazer, Concluido and Bloqueado are
	// its values for a free demand, a done one and one blocked after done.
	Campo     string `json:"campo"`
	AFazer    string `json:"aFazer"`
	Concluido string `json:"concluido"`
	Bloqueado string `json:"bloqueado,omitempty"`
	// Atribuido is the assignee field: the queue takes demands with no one
	// in it, and with Meus also those assigned to the token's user.
	Atribuido string `json:"atribuido"`
	Meus      bool   `json:"meus,omitempty"`
	Grupo     string `json:"grupo,omitempty"`
	// Board is the agile board whose sprints the sidebar's menu lists.
	Board         string `json:"board,omitempty"`
	CampoDestaque string `json:"campoDestaque,omitempty"`
	ValorDestaque string `json:"valorDestaque,omitempty"`
}

// rascunhoFluxo is the settings dialog's draft of a flow; indice -1 is new.
type rascunhoFluxo struct {
	indice   int
	tipo     string
	e        esteira
	yt       youtrack
	token    string
	avancado bool
	// projs are lich's open projects, to pick the flow's from.
	projs []string
	// conectado names the token's user once YouTrack accepted it; what that
	// YouTrack offers to pick from comes with it.
	conectado  string
	conectando bool
	ytProjetos []projetoYT
	campos     []campoYT
	boards     []boardYT
	filtro     string
	epoca      int
	teste      string
	testErr    bool
}

// busca is the query for the free demands in YouTrack's syntax.
func (y youtrack) busca() string {
	atribuido := "has: -" + chaves(y.Atribuido)
	if y.Meus {
		atribuido = "(" + chaves(y.Atribuido) + ": me or " + atribuido + ")"
	}
	return "project: " + chaves(y.Projeto) + " and " + chaves(y.Campo) + ": " + chaves(y.AFazer) + " and " + atribuido
}

// chaves wraps a name or value with spaces in braces, as YouTrack's query wants.
func chaves(s string) string {
	if strings.ContainsAny(s, " :-()") {
		return "{" + s + "}"
	}
	return s
}

// aplicar writes the flow's commands for the YouTrack project, calling the
// scripts in dir.
func (y youtrack) aplicar(e *esteira, dir string) {
	script := func(nome string, args ...string) string {
		partes := []string{"sh", shellQuote(filepath.Join(dir, nome)), shellQuote(strings.TrimRight(y.URL, "/"))}
		for _, a := range args {
			partes = append(partes, shellQuote(a))
		}
		return strings.Join(partes, " ")
	}
	tipo, valor := y.CampoDestaque, y.ValorDestaque
	if tipo == "" {
		tipo, valor = "-", "-"
	}
	e.Fonte = script("youtrack.sh", y.busca(), y.Grupo, tipo, valor)
	e.Detalhe = script("youtrack-detalhe.sh")
	e.Encerrados = script("youtrack-encerrados.sh", y.Campo, y.Concluido)
	e.Respostas = script("youtrack-respostas.sh")
	e.Grupos, e.Bloqueados = "", ""
	if y.Board != "" {
		e.Grupos = script("youtrack-sprints.sh", y.Board)
	}
	if y.Bloqueado != "" {
		e.Bloqueados = script("youtrack-encerrados.sh", y.Campo, y.Bloqueado)
	}
	e.Origem = "YouTrack"
}

// dirScripts is where the YouTrack scripts sit: exemplos/ beside the
// executable, which lich runs from the extension's folder.
func dirScripts() string {
	exe, err := os.Executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err != nil {
		return "exemplos"
	}
	return filepath.Join(filepath.Dir(exe), "exemplos")
}

// segredos maps a YouTrack URL to its token, kept apart from config.json so
// the config can be shared.
func (a *app) lerSegredos() map[string]string {
	s := map[string]string{}
	raw, err := os.ReadFile(filepath.Join(a.dataDir, arquivoSegredos))
	if err == nil {
		_ = json.Unmarshal(raw, &s)
	}
	return s
}

func (a *app) gravarToken(url, token string) error {
	s := a.lerSegredos()
	if token == "" {
		delete(s, url)
	} else {
		s[url] = token
	}
	raw, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(a.dataDir, arquivoSegredos), raw, 0o600)
}

// ambiente is the environment the flow's commands run with: the token saved
// for its YouTrack, else the one lich runs with.
func (a *app) ambiente(e *esteira) []string {
	if e == nil || e.YouTrack == nil {
		return nil
	}
	if t := a.lerSegredos()[strings.TrimRight(e.YouTrack.URL, "/")]; t != "" {
		return append(os.Environ(), "YOUTRACK_TOKEN="+t)
	}
	return nil
}

func comando(ctx context.Context, env []string, s string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "sh", "-c", s)
	cmd.Env = env
	return cmd
}

// abrirFluxo opens the settings dialog on flow i, or on a new one for i < 0.
func (a *app) abrirFluxo(ctx context.Context, i int) {
	r := &rascunhoFluxo{indice: i, tipo: fonteYouTrack, e: esteira{Worktree: "feat/{id}"}}
	if i >= 0 && i < len(a.cfg.Esteiras) {
		r.e = a.cfg.Esteiras[i]
		r.e.Etapas = nil
		r.tipo = fonteComandos
		if r.e.YouTrack != nil {
			r.tipo, r.yt = fonteYouTrack, *r.e.YouTrack
		}
	}
	// A new flow takes the connection another flow already made.
	if r.yt.URL == "" {
		for u := range a.lerSegredos() {
			r.yt.URL = u
		}
	}
	r.token = a.lerSegredos()[r.yt.URL]
	// The scripts read the token from lich's environment; a flow set up that
	// way connects with it.
	if r.token == "" {
		r.token = os.Getenv("YOUTRACK_TOKEN")
	}
	if projetos, err := a.conn.Projects(ctx); err == nil {
		for _, p := range projetos {
			r.projs = append(r.projs, p.Name)
		}
	}
	a.fluxo = r
	if r.yt.URL != "" && r.token != "" {
		a.conectar(ctx)
	}
}

// conectar checks the draft's URL and token with YouTrack and brings what
// it offers to pick from: the projects, the boards and the chosen project's
// fields.
func (a *app) conectar(ctx context.Context) {
	r := a.fluxo
	r.yt.URL = strings.TrimRight(strings.TrimSpace(r.yt.URL), "/")
	r.token = strings.TrimSpace(r.token)
	if !strings.HasPrefix(r.yt.URL, "https://") && !strings.HasPrefix(r.yt.URL, "http://") {
		a.erro = a.t("flow.badURL")
		return
	}
	if r.token == "" {
		a.erro = a.t("flow.noToken")
		return
	}
	r.conectando, a.erro = true, ""
	cli, projetoID, shortName := novoClienteYT(r.yt.URL, r.token), r.yt.ProjetoID, r.yt.Projeto
	go func() {
		nome, err := cli.eu(ctx)
		var projetos []projetoYT
		var boards []boardYT
		var campos []campoYT
		if err == nil {
			projetos, err = cli.projetos(ctx)
		}
		if err == nil {
			boards, err = cli.boards(ctx)
		}
		if err == nil && projetoID != "" {
			campos, err = cli.campos(ctx, projetoID, shortName)
		}
		a.prontos <- func() {
			if a.fluxo != r {
				return
			}
			r.conectando = false
			if err != nil {
				a.erro = err.Error()
				return
			}
			r.conectado, r.ytProjetos, r.boards, r.campos = nome, projetos, boards, campos
			if campos != nil {
				r.yt.completar(campos)
			}
		}
	}()
}

// escolherProjetoYT picks the YouTrack project and brings its fields.
func (a *app) escolherProjetoYT(ctx context.Context, shortName string) {
	r := a.fluxo
	for _, p := range r.ytProjetos {
		if p.ShortName == shortName {
			r.yt.Projeto, r.yt.ProjetoID = p.ShortName, p.ID
		}
	}
	r.campos = nil
	cli, id, shortName := novoClienteYT(r.yt.URL, r.token), r.yt.ProjetoID, r.yt.Projeto
	go func() {
		campos, err := cli.campos(ctx, id, shortName)
		a.prontos <- func() {
			if a.fluxo != r || r.yt.ProjetoID != id {
				return
			}
			if err != nil {
				a.erro = err.Error()
				return
			}
			r.campos = campos
			r.yt.completar(campos)
		}
	}()
}

// completar fills what the draft lacks with the project's likely choices, and
// drops a choice the project does not have.
func (y *youtrack) completar(campos []campoYT) {
	acha := func(nome string) *campoYT {
		for i := range campos {
			if campos[i].Nome == nome {
				return &campos[i]
			}
		}
		return nil
	}
	primeiro := func(tipos ...string) string {
		for _, t := range tipos {
			for _, c := range campos {
				if c.Tipo == t {
					return c.Nome
				}
			}
		}
		return ""
	}
	if acha(y.Campo) == nil {
		y.Campo = primeiro("state", "enum")
	}
	if c := acha(y.Campo); c != nil {
		if !slices.Contains(c.Valores, y.AFazer) {
			y.AFazer = ""
			for _, v := range c.Valores {
				if !c.Resolvidos[v] {
					y.AFazer = v
					break
				}
			}
		}
		if !slices.Contains(c.Valores, y.Concluido) {
			y.Concluido = ""
			for _, v := range c.Valores {
				if c.Resolvidos[v] {
					y.Concluido = v
					break
				}
			}
		}
		if !slices.Contains(c.Valores, y.Bloqueado) {
			y.Bloqueado = ""
		}
	}
	if c := acha(y.Atribuido); c == nil || c.Tipo != "user" {
		y.Atribuido = primeiro("user")
	}
	if y.Grupo != "" && acha(y.Grupo) == nil {
		y.Grupo = ""
	}
	if c := acha(y.CampoDestaque); c == nil || !slices.Contains(c.Valores, y.ValorDestaque) {
		y.CampoDestaque, y.ValorDestaque = "", ""
		// Bugs go ahead of the queue, in whichever field the project types them.
		for _, c := range campos {
			if slices.Contains(c.Valores, "Bug") {
				y.CampoDestaque, y.ValorDestaque = c.Nome, "Bug"
				break
			}
		}
	}
}

// onFluxo handles the settings dialog's events; it says whether e was one.
func (a *app) onFluxo(ctx context.Context, ev extension.EventData) bool {
	h := string(ev.Handler)
	switch {
	case ev.Handler == onFlowNew:
		a.abrirFluxo(ctx, -1)
		return true
	case ev.Handler == onFlowEdit:
		a.abrirFluxo(ctx, a.ativa)
		return true
	case a.fluxo == nil:
		return false
	}
	r := a.fluxo
	switch {
	case ev.Handler == onFlowClose:
		a.fluxo, a.erro = nil, ""
	case strings.HasPrefix(h, onFlowKind):
		r.tipo = strings.TrimPrefix(h, onFlowKind)
	case ev.Handler == onFlowMine:
		r.yt.Meus = ev.Checked
	case ev.Handler == onFlowAdv:
		r.avancado = ev.Checked
	case ev.Handler == onFlowFind:
		r.filtro = ev.Text
	case ev.Handler == onFlowConn:
		a.conectar(ctx)
	case ev.Handler == onFlowReconn:
		r.conectado = ""
	case strings.HasPrefix(h, onFlowSel):
		nome, valor, _ := strings.Cut(strings.TrimPrefix(h, onFlowSel), ":")
		// A new panel key starts it shut: the pick closes it.
		r.epoca++
		r.filtro = ""
		if nome == "ytProjeto" {
			a.escolherProjetoYT(ctx, valor)
			return true
		}
		if nome == "board" {
			valor, _, _ = strings.Cut(valor, " ")
		}
		if p := r.campo(nome); p != nil {
			*p = valor
		}
		if nome == "campo" || nome == "campoDestaque" {
			r.yt.completar(r.campos)
		}
	case strings.HasPrefix(h, onFlowField):
		if p := r.campo(strings.TrimPrefix(h, onFlowField)); p != nil {
			*p = ev.Text
		}
	case ev.Handler == onFlowTest:
		a.testarFluxo(ctx)
	case ev.Handler == onFlowSave:
		if err := a.salvarFluxo(); err != nil {
			a.erro = err.Error()
			return true
		}
		a.fluxo, a.erro = nil, ""
		a.atualizar(ctx)
	case ev.Handler == onFlowDelete:
		if err := a.excluirFluxo(); err != nil {
			a.erro = err.Error()
			return true
		}
		a.fluxo, a.erro = nil, ""
		a.atualizar(ctx)
	default:
		return false
	}
	return true
}

// campo is the draft's text field by its name in the dialog.
func (r *rascunhoFluxo) campo(nome string) *string {
	return map[string]*string{
		"projeto": &r.e.Projeto, "worktree": &r.e.Worktree, "base": &r.e.Base, "remoto": &r.e.Remoto,
		"nomeGrupo": &r.e.NomeGrupo, "nomeDestaque": &r.e.NomeDestaque,
		"url": &r.yt.URL, "token": &r.token, "campo": &r.yt.Campo,
		"aFazer": &r.yt.AFazer, "concluido": &r.yt.Concluido, "bloqueado": &r.yt.Bloqueado,
		"atribuido": &r.yt.Atribuido, "grupo": &r.yt.Grupo, "board": &r.yt.Board,
		"campoDestaque": &r.yt.CampoDestaque, "valorDestaque": &r.yt.ValorDestaque,
		"fonte": &r.e.Fonte, "grupos": &r.e.Grupos, "detalhe": &r.e.Detalhe, "encerrados": &r.e.Encerrados,
		"bloqueados": &r.e.Bloqueados, "respostas": &r.e.Respostas, "origem": &r.e.Origem,
	}[nome]
}

// montar is the flow the draft describes, its commands written for YouTrack.
func (r *rascunhoFluxo) montar() esteira {
	e := r.e
	e.Projeto = strings.TrimSpace(e.Projeto)
	e.YouTrack = nil
	if r.tipo == fonteYouTrack {
		yt := r.yt
		yt.URL = strings.TrimRight(strings.TrimSpace(yt.URL), "/")
		yt.aplicar(&e, dirScripts())
		e.YouTrack = &yt
	}
	return e
}

func (a *app) validarFluxo(e esteira) error {
	if e.Projeto == "" {
		return errors.New(a.t("flow.noProject"))
	}
	for i, o := range a.cfg.Esteiras {
		if o.Projeto == e.Projeto && i != a.fluxo.indice {
			return errors.New(a.t("flow.duplicate", i18n.Args{"project": e.Projeto}))
		}
	}
	if y := e.YouTrack; y != nil && (y.URL == "" || y.Projeto == "" || y.Campo == "" || y.AFazer == "" || y.Atribuido == "") {
		return errors.New(a.t("flow.youtrackMissing"))
	}
	if e.YouTrack == nil && strings.TrimSpace(e.Fonte) == "" {
		return errors.New(a.t("flow.noSource"))
	}
	return nil
}

// testarFluxo runs the draft's source and says how many demands it lists.
func (a *app) testarFluxo(ctx context.Context) {
	r := a.fluxo
	e := r.montar()
	if err := a.validarFluxo(e); err != nil {
		r.teste, r.testErr = err.Error(), true
		return
	}
	env := os.Environ()
	if e.YouTrack != nil && r.token != "" {
		env = append(env, "YOUTRACK_TOKEN="+r.token)
	}
	r.teste, r.testErr = a.t("flow.testing"), false
	go func() {
		lista, err := rodarJSON[item](comando(ctx, env, e.Fonte))
		a.prontos <- func() {
			if a.fluxo != r {
				return
			}
			if err != nil {
				r.teste, r.testErr = err.Error(), true
				return
			}
			r.teste = a.t("flow.found", i18n.Args{"count": len(lista)})
		}
	}()
}

func (a *app) salvarFluxo() error {
	r := a.fluxo
	e := r.montar()
	if err := a.validarFluxo(e); err != nil {
		return err
	}
	if e.YouTrack != nil {
		if err := a.gravarToken(e.YouTrack.URL, strings.TrimSpace(r.token)); err != nil {
			return err
		}
	}
	if r.indice < 0 {
		a.cfg.Esteiras = append(a.cfg.Esteiras, e)
		a.ativa = len(a.cfg.Esteiras) - 1
		return a.gravar()
	}
	antigo := a.cfg.Esteiras[r.indice].Projeto
	e.Etapas = a.cfg.Esteiras[r.indice].Etapas
	a.cfg.Esteiras[r.indice] = e
	// The cards belong to the flow by its project's name.
	for _, lista := range [][]*cartao{a.cartoes, a.arquivados} {
		for _, c := range lista {
			if c.Projeto == antigo {
				c.Projeto = e.Projeto
			}
		}
	}
	return a.gravar()
}

// excluirFluxo removes a flow with no card on its board or archived.
func (a *app) excluirFluxo() error {
	i := a.fluxo.indice
	if i < 0 || i >= len(a.cfg.Esteiras) {
		return nil
	}
	projeto := a.cfg.Esteiras[i].Projeto
	for _, lista := range [][]*cartao{a.cartoes, a.arquivados} {
		for _, c := range lista {
			if c.Projeto == projeto {
				return errors.New(a.t("flow.notEmpty"))
			}
		}
	}
	a.cfg.Esteiras = append(a.cfg.Esteiras[:i], a.cfg.Esteiras[i+1:]...)
	a.ativa = 0
	return a.gravar()
}

// seletor is a pick among opcoes for the draft's field nome; vazio, when set,
// is the choice of none. A long list opens as a panel with a filter.
func (a *app) seletor(nome, atual string, opcoes []string, vazio string) extension.Node {
	r := a.fluxo
	mostra := atual
	if mostra == "" {
		mostra = vazio
	}
	if mostra == "" {
		mostra = a.t("flow.pick")
	}
	gatilho := extension.SelectTrigger.New(extension.SelectTriggerProps{Value: mostra})
	if vazio != "" {
		opcoes = append([]string{""}, opcoes...)
	}
	rotulo := func(o string) string {
		if o == "" {
			return vazio
		}
		return o
	}
	if len(opcoes) <= maxMenu {
		entradas := make([]extension.MenuEntry, len(opcoes))
		for i, o := range opcoes {
			entradas[i] = extension.MenuEntry{Kind: extension.MenuRadioItem, Label: rotulo(o), Checked: o == atual, OnSelect: extension.Handler(onFlowSel + nome + ":" + o)}
		}
		return extension.DropdownMenu.New(extension.DropdownMenuProps{Entries: entradas}, gatilho)
	}
	filtro := strings.ToLower(r.filtro)
	var linhas []extension.Node
	for _, o := range opcoes {
		if filtro != "" && !strings.Contains(strings.ToLower(rotulo(o)), filtro) {
			continue
		}
		linhas = append(linhas, extension.NavRow.New(extension.NavRowProps{On: o == atual, Height: 30, OnPress: extension.Handler(onFlowSel + nome + ":" + o)},
			extension.Box.New(extension.BoxProps{Height: 30, Justify: extension.JustifyCenter}, extension.Label.New(extension.LabelProps{Text: rotulo(o), MaxLines: 1}))))
	}
	return extension.DropdownPanel.New(extension.DropdownPanelProps{Trigger: gatilho, Width: 320},
		extension.Box.New(extension.BoxProps{Gap: 6},
			extension.Input.New(extension.InputProps{Value: r.filtro, Placeholder: a.t("sidebar.filter"), Leading: "search", Clearable: true, OnChange: onFlowFind}),
			extension.Box.New(extension.BoxProps{Height: float64(min(len(linhas), 10)*30 + 2)},
				extension.Scroll.New(extension.ScrollProps{}, extension.Box.New(extension.BoxProps{}, linhas...)))),
	).WithKey(fmt.Sprintf("flow:%s:%d", nome, r.epoca))
}

func (a *app) dialogoFluxo() extension.Node {
	r := a.fluxo
	rotulado := func(rotulo string, no extension.Node) extension.Node {
		return extension.Box.New(extension.BoxProps{Gap: 6}, extension.FormLabel.New(extension.FormLabelProps{Text: rotulo}), no)
	}
	texto := func(nome, rotulo, valor, dica string) extension.Node {
		return rotulado(rotulo, extension.Input.New(extension.InputProps{Value: valor, Placeholder: dica, Password: nome == "token", OnChange: extension.Handler(onFlowField + nome)}))
	}
	linha := func(nos ...extension.Node) extension.Node {
		return linhaDeCampos(nos...)
	}
	secao := func(t string) extension.Node {
		return extension.Label.New(extension.LabelProps{Text: t, Weight: extension.FontSemibold, Size: 13})
	}
	nota := func(t, cor string) extension.Node {
		return extension.Label.New(extension.LabelProps{Text: t, Size: 12, Color: cor})
	}

	projeto := texto("projeto", a.t("flow.project"), r.e.Projeto, a.t("flow.projectHint"))
	if len(r.projs) > 0 {
		projeto = rotulado(a.t("flow.project"), a.seletor("projeto", r.e.Projeto, r.projs, ""))
	}
	corpo := []extension.Node{
		a.avisoErro(),
		linha(projeto, rotulado(a.t("flow.source"), extension.DropdownMenu.New(extension.DropdownMenuProps{Entries: []extension.MenuEntry{
			{Kind: extension.MenuRadioItem, Label: "YouTrack", Checked: r.tipo == fonteYouTrack, OnSelect: extension.Handler(onFlowKind + fonteYouTrack)},
			{Kind: extension.MenuRadioItem, Label: a.t("flow.commands"), Checked: r.tipo == fonteComandos, OnSelect: extension.Handler(onFlowKind + fonteComandos)},
		}}, extension.SelectTrigger.New(extension.SelectTriggerProps{Value: map[string]string{fonteYouTrack: "YouTrack", fonteComandos: a.t("flow.commands")}[r.tipo]})))),
	}
	switch {
	case r.tipo == fonteComandos:
		for _, c := range []struct{ nome, valor string }{
			{"fonte", r.e.Fonte}, {"grupos", r.e.Grupos}, {"detalhe", r.e.Detalhe}, {"encerrados", r.e.Encerrados},
			{"bloqueados", r.e.Bloqueados}, {"respostas", r.e.Respostas}, {"origem", r.e.Origem},
		} {
			corpo = append(corpo, texto(c.nome, a.t("flow.cmd."+c.nome), c.valor, ""))
		}
	case r.conectado == "":
		botao := a.t("flow.connect")
		if r.conectando {
			botao = a.t("flow.connecting")
		}
		corpo = append(corpo, secao(a.t("flow.connection")),
			texto("url", a.t("flow.url"), r.yt.URL, "https://youtrack.exemplo.com"),
			texto("token", a.t("flow.token"), r.token, ""),
			nota(a.t("flow.tokenHint"), corApagada),
			extension.Box.New(extension.BoxProps{Direction: extension.DirectionRow},
				extension.Button.New(extension.ButtonProps{Text: botao, Disabled: r.conectando, OnPress: onFlowConn})))
	default:
		var projetos []string
		for _, p := range r.ytProjetos {
			projetos = append(projetos, p.ShortName)
		}
		corpo = append(corpo,
			extension.Box.New(extension.BoxProps{Direction: extension.DirectionRow, Gap: 8, Align: extension.AlignCenter},
				extension.Glyph.New(extension.GlyphProps{Name: "circle-check", Size: 14, Color: corConcluida}),
				extension.Box.New(extension.BoxProps{Grow: 1}, nota(a.t("flow.connected", i18n.Args{"user": r.conectado, "url": r.yt.URL}), "")),
				extension.Button.New(extension.ButtonProps{Text: a.t("flow.change"), Variant: extension.VariantGhost, Size: extension.SizeSM, OnPress: onFlowReconn})),
			rotulado(a.t("flow.ytProject"), a.seletor("ytProjeto", r.yt.Projeto, projetos, "")))
		corpo = append(corpo, a.camposYouTrack()...)
	}
	corpo = append(corpo, extension.CheckRow.New(extension.CheckRowProps{Checked: r.avancado, Label: a.t("flow.advanced"), OnChange: onFlowAdv}))
	if r.avancado {
		corpo = append(corpo,
			linha(texto("worktree", a.t("flow.worktree"), r.e.Worktree, "feat/{id}"),
				texto("base", a.t("flow.base"), r.e.Base, "main"),
				texto("remoto", a.t("flow.remote"), r.e.Remoto, "origin")),
			linha(texto("nomeGrupo", a.t("flow.groupName"), r.e.NomeGrupo, a.t("sidebar.group")),
				texto("nomeDestaque", a.t("flow.highlightName"), r.e.NomeDestaque, a.t("sidebar.highlights"))))
	}
	if r.teste != "" {
		cor := corConcluida
		if r.testErr {
			cor = corBug
		}
		corpo = append(corpo, nota(r.teste, cor))
	}
	var acoes []extension.Node
	titulo := a.t("flow.new")
	if r.indice >= 0 {
		titulo = a.t("flow.title", i18n.Args{"project": a.cfg.Esteiras[r.indice].Projeto})
		acoes = append(acoes, extension.Button.New(extension.ButtonProps{Text: a.t("flow.delete"), Variant: extension.VariantGhost, OnPress: onFlowDelete}))
	}
	acoes = append(acoes,
		extension.Button.New(extension.ButtonProps{Text: a.t("flow.test"), Variant: extension.VariantOutline, OnPress: onFlowTest}),
		extension.Button.New(extension.ButtonProps{Text: a.t("role.cancel"), Variant: extension.VariantGhost, OnPress: onFlowClose}),
		extension.Button.New(extension.ButtonProps{Text: a.t("role.save"), OnPress: onFlowSave}),
	)
	return extension.Dialog.New(extension.DialogProps{
		Open: true, Title: titulo, Description: a.t("flow.description"), MaxWidth: 640, Top: 24, OnClose: onFlowClose, Actions: acoes,
	}, extension.Box.New(extension.BoxProps{Gap: 12}, corpo...))
}

// camposYouTrack are the picks over the chosen project's fields.
func (a *app) camposYouTrack() []extension.Node {
	r := a.fluxo
	if r.yt.ProjetoID == "" {
		return nil
	}
	if r.campos == nil {
		return []extension.Node{extension.Label.New(extension.LabelProps{Text: a.t("flow.loadingFields"), Size: 12, Color: corApagada})}
	}
	nomes := func(filtro func(campoYT) bool) []string {
		var ns []string
		for _, c := range r.campos {
			if filtro(c) {
				ns = append(ns, c.Nome)
			}
		}
		return ns
	}
	valores := func(campo string) []string {
		for _, c := range r.campos {
			if c.Nome == campo {
				return c.Valores
			}
		}
		return nil
	}
	comValores := func(c campoYT) bool { return len(c.Valores) > 0 }
	sel := func(rotulo, nome, atual string, opcoes []string, vazio string) extension.Node {
		return extension.Box.New(extension.BoxProps{Gap: 6},
			extension.FormLabel.New(extension.FormLabelProps{Text: rotulo}), a.seletor(nome, atual, opcoes, vazio))
	}
	linha := func(nos ...extension.Node) extension.Node {
		return linhaDeCampos(nos...)
	}
	var boards []string
	for _, b := range r.boards {
		boards = append(boards, b.ID+" "+b.Nome)
	}
	boardAtual := ""
	for _, b := range r.boards {
		if b.ID == r.yt.Board {
			boardAtual = b.ID + " " + b.Nome
		}
	}
	nenhum := a.t("flow.none")
	return []extension.Node{
		extension.Label.New(extension.LabelProps{Text: a.t("flow.queue"), Weight: extension.FontSemibold, Size: 13}),
		linha(sel(a.t("flow.stateField"), "campo", r.yt.Campo, nomes(comValores), ""),
			sel(a.t("flow.todo"), "aFazer", r.yt.AFazer, valores(r.yt.Campo), "")),
		linha(sel(a.t("flow.done"), "concluido", r.yt.Concluido, valores(r.yt.Campo), ""),
			sel(a.t("flow.blocked"), "bloqueado", r.yt.Bloqueado, valores(r.yt.Campo), nenhum)),
		linha(sel(a.t("flow.assigneeField"), "atribuido", r.yt.Atribuido, nomes(func(c campoYT) bool { return c.Tipo == "user" }), ""),
			extension.Box.New(extension.BoxProps{Justify: extension.JustifyEnd},
				extension.CheckRow.New(extension.CheckRowProps{Checked: r.yt.Meus, Label: a.t("flow.mine"), OnChange: onFlowMine}))),
		linha(sel(a.t("flow.groupField"), "grupo", r.yt.Grupo, nomes(comValores), nenhum),
			sel(a.t("flow.board"), "board", boardAtual, boards, nenhum)),
		linha(sel(a.t("flow.highlightField"), "campoDestaque", r.yt.CampoDestaque, nomes(comValores), nenhum),
			sel(a.t("flow.highlightValue"), "valorDestaque", r.yt.ValorDestaque, valores(r.yt.CampoDestaque), nenhum)),
	}
}

// linhaDeCampos lays fields side by side, sharing the width. The grow sits on
// a box of the row: on a field in the dialog's column it would stretch the
// field down instead.
func linhaDeCampos(nos ...extension.Node) extension.Node {
	for i, n := range nos {
		nos[i] = extension.Box.New(extension.BoxProps{Grow: 1}, n)
	}
	return extension.Box.New(extension.BoxProps{Direction: extension.DirectionRow, Gap: 12}, nos...)
}
