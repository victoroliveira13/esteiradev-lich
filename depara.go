package main

import (
	"context"
	"errors"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/lichdotdev/lich/extension"
	"github.com/lichdotdev/lich/extension/i18n"
)

const (
	onDeParaOpen    extension.Handler = "deParaOpen"
	onDeParaClose   extension.Handler = "deParaClose"
	onDeParaSave    extension.Handler = "deParaSave"
	onDeParaConn    extension.Handler = "deParaConnect"
	onDeParaURL     extension.Handler = "deParaURL"
	onDeParaToken   extension.Handler = "deParaToken"
	onDeParaRe      extension.Handler = "deParaReconnect"
	onDeParaUmaTela extension.Handler = "deParaOneScreen"
	onDeParaVazios  extension.Handler = "deParaHideEmpty"
	onDeParaYT                        = "deParaYT:"
	onDeParaCopy                      = "deParaCopy:"
	onDeParaMore                      = "deParaMore:"
)

// dePara is the settings screen: every lich project beside the YouTrack
// project its flow reads, one row each.
type dePara struct {
	linhas     []*linhaPar
	url, token string
	conectado  string
	conectando bool
	ytProjetos []projetoYT
	umaTela    bool
	vazios     bool
}

// linhaPar is a lich project and its flow; indice -1 is a project with no
// flow yet, which a YouTrack project picked gives one on save.
type linhaPar struct {
	projeto    string
	indice     int
	yt         youtrack
	copiarDe   string
	carregando bool
}

func (a *app) abrirDePara(ctx context.Context) {
	d := &dePara{umaTela: a.cfg.UmaTela, vazios: a.cfg.OcultarVazios}
	for u, t := range a.lerSegredos() {
		d.url, d.token = u, t
	}
	if d.url == "" {
		for _, e := range a.cfg.Esteiras {
			if e.YouTrack != nil {
				d.url = e.YouTrack.URL
			}
		}
	}
	if d.token == "" {
		d.token = os.Getenv("YOUTRACK_TOKEN")
	}
	vistos := map[string]bool{}
	for i, e := range a.cfg.Esteiras {
		l := &linhaPar{projeto: e.Projeto, indice: i}
		if e.YouTrack != nil {
			l.yt = *e.YouTrack
		}
		d.linhas = append(d.linhas, l)
		vistos[e.Projeto] = true
	}
	if projetos, err := a.conn.Projects(ctx); err == nil {
		for _, p := range projetos {
			if !vistos[p.Name] {
				d.linhas = append(d.linhas, &linhaPar{projeto: p.Name, indice: -1})
			}
		}
	}
	a.depara, a.erro = d, ""
	if d.url != "" && d.token != "" {
		a.conectarDePara(ctx)
	}
}

func (a *app) conectarDePara(ctx context.Context) {
	d := a.depara
	d.url, d.token = strings.TrimRight(strings.TrimSpace(d.url), "/"), strings.TrimSpace(d.token)
	if !strings.HasPrefix(d.url, "https://") && !strings.HasPrefix(d.url, "http://") {
		a.erro = a.t("flow.badURL")
		return
	}
	if d.token == "" {
		a.erro = a.t("flow.noToken")
		return
	}
	d.conectando, a.erro = true, ""
	cli := novoClienteYT(d.url, d.token)
	go func() {
		nome, err := cli.eu(ctx)
		var projetos []projetoYT
		if err == nil {
			projetos, err = cli.projetos(ctx)
		}
		a.prontos <- func() {
			if a.depara != d {
				return
			}
			d.conectando = false
			if err != nil {
				a.erro = err.Error()
				return
			}
			d.conectado, d.ytProjetos = nome, projetos
		}
	}()
}

// escolherYT pairs row i with the YouTrack project shortName, or with none,
// and brings the project's fields to fill the flow's queue with.
func (a *app) escolherYT(ctx context.Context, i int, shortName string) {
	d := a.depara
	l := d.linhas[i]
	if shortName == "" {
		l.yt, l.carregando = youtrack{}, false
		return
	}
	for _, p := range d.ytProjetos {
		if p.ShortName == shortName {
			l.yt.Projeto, l.yt.ProjetoID = p.ShortName, p.ID
		}
	}
	l.yt.URL, l.carregando = d.url, true
	if l.copiarDe == "" && (l.indice < 0 || len(a.cfg.Esteiras[l.indice].Etapas) == 0) {
		l.copiarDe = a.modeloDeEtapas()
	}
	cli, id := novoClienteYT(d.url, d.token), l.yt.ProjetoID
	go func() {
		campos, err := cli.campos(ctx, id, shortName)
		a.prontos <- func() {
			if a.depara != d || l.yt.ProjetoID != id {
				return
			}
			l.carregando = false
			if err != nil {
				a.erro = err.Error()
				return
			}
			l.yt.completar(campos)
		}
	}()
}

// modeloDeEtapas is the first flow with stages, which a new one copies.
func (a *app) modeloDeEtapas() string {
	for _, e := range a.cfg.Esteiras {
		if len(e.Etapas) > 0 {
			return e.Projeto
		}
	}
	return ""
}

func (a *app) onDePara(ctx context.Context, ev extension.EventData) bool {
	h := string(ev.Handler)
	if ev.Handler == onDeParaOpen || ev.Handler == onFlowEdit {
		a.abrirDePara(ctx)
		return true
	}
	d := a.depara
	if d == nil {
		return false
	}
	indice := func(prefixo string) (int, string) {
		resto := strings.TrimPrefix(h, prefixo)
		n, valor, _ := strings.Cut(resto, ":")
		i, _ := strconv.Atoi(n)
		return i, valor
	}
	switch {
	case ev.Handler == onDeParaClose:
		a.depara, a.erro = nil, ""
	case ev.Handler == onDeParaURL:
		d.url = ev.Text
	case ev.Handler == onDeParaToken:
		d.token = ev.Text
	case ev.Handler == onDeParaConn:
		a.conectarDePara(ctx)
	case ev.Handler == onDeParaRe:
		d.conectado = ""
	case ev.Handler == onFlowFind:
		a.selFiltro = ev.Text
	case strings.HasPrefix(h, onDeParaYT):
		a.selEpoca++
		a.selFiltro = ""
		if i, v := indice(onDeParaYT); i < len(d.linhas) {
			a.escolherYT(ctx, i, v)
		}
	case strings.HasPrefix(h, onDeParaCopy):
		if i, v := indice(onDeParaCopy); i < len(d.linhas) {
			d.linhas[i].copiarDe = v
		}
	case strings.HasPrefix(h, onDeParaMore):
		if i, _ := indice(onDeParaMore); i < len(d.linhas) && d.linhas[i].indice >= 0 {
			a.depara = nil
			a.abrirFluxo(ctx, d.linhas[i].indice)
		}
	case ev.Handler == onDeParaUmaTela:
		d.umaTela = ev.Checked
	case ev.Handler == onDeParaVazios:
		d.vazios = ev.Checked
	case ev.Handler == onDeParaSave:
		if err := a.salvarDePara(); err != nil {
			a.erro = err.Error()
			return true
		}
		a.depara, a.erro = nil, ""
		a.atualizar(ctx)
	default:
		return false
	}
	return true
}

// salvarDePara writes each row's pairing: a new flow for a project paired
// now, the queue rewritten for a flow paired with another YouTrack project,
// and a flow unpaired removed when it has no cards.
func (a *app) salvarDePara() error {
	d := a.depara
	var remover []int
	for _, l := range d.linhas {
		if l.carregando {
			return errors.New(a.t("depara.loading"))
		}
		var e *esteira
		if l.indice >= 0 {
			e = &a.cfg.Esteiras[l.indice]
		}
		switch {
		case l.yt.Projeto == "" && e != nil && e.YouTrack == nil:
			// A flow written by hand in config.json is left as it is.
			continue
		case l.yt.Projeto == "" && e != nil:
			remover = append(remover, l.indice)
			continue
		case l.yt.Projeto == "":
			continue
		case e == nil:
			nova := esteira{Projeto: l.projeto, Worktree: "{tipo}/{id}"}
			if o := a.esteiraDe(l.copiarDe); o != nil {
				nova.Worktree, nova.Base, nova.Remoto, nova.IniciarDestaque = o.Worktree, o.Base, o.Remoto, o.IniciarDestaque
				nova.TratarRevisao, nova.GhUsuario = o.TratarRevisao, o.GhUsuario
			}
			a.cfg.Esteiras = append(a.cfg.Esteiras, nova)
			e = &a.cfg.Esteiras[len(a.cfg.Esteiras)-1]
		}
		if e.YouTrack == nil || e.YouTrack.ProjetoID != l.yt.ProjetoID || e.YouTrack.Projeto != l.yt.Projeto {
			yt := l.yt
			yt.aplicar(e, dirScripts())
			e.YouTrack = &yt
		}
		if len(e.Etapas) == 0 {
			if o := a.esteiraDe(l.copiarDe); o != nil {
				e.Etapas = slices.Clone(o.Etapas)
				if err := a.copiarPapeis(o.Projeto, e.Projeto); err != nil {
					return err
				}
			}
		}
	}
	slices.Reverse(remover)
	for _, i := range remover {
		projeto := a.cfg.Esteiras[i].Projeto
		if a.temCards(projeto) {
			return errors.New(a.t("depara.hasCards", i18n.Args{"project": projeto}))
		}
		a.cfg.Esteiras = append(a.cfg.Esteiras[:i], a.cfg.Esteiras[i+1:]...)
	}
	if d.token != "" && d.conectado != "" {
		if err := a.gravarToken(d.url, d.token); err != nil {
			return err
		}
	}
	if a.ativa >= len(a.cfg.Esteiras) {
		a.ativa = 0
	}
	a.cfg.UmaTela, a.cfg.OcultarVazios = d.umaTela, d.vazios
	return a.gravar()
}

func (a *app) temCards(projeto string) bool {
	for _, lista := range [][]*cartao{a.cartoes, a.arquivados} {
		for _, c := range lista {
			if c.Projeto == projeto {
				return true
			}
		}
	}
	return false
}

// sugeridos puts first the YouTrack projects whose key the lich project's
// name holds, as AGRO in sop_receita-agro.
func sugeridos(projeto string, ps []projetoYT) []string {
	nome := strings.ToLower(projeto)
	var antes, depois []string
	for _, p := range ps {
		if strings.Contains(nome, strings.ToLower(p.ShortName)) {
			antes = append(antes, p.ShortName)
		} else {
			depois = append(depois, p.ShortName)
		}
	}
	return append(antes, depois...)
}

func (a *app) dialogoDePara() extension.Node {
	d := a.depara
	nota := func(t string) extension.Node {
		return extension.Label.New(extension.LabelProps{Text: t, Size: 12, Color: corApagada})
	}
	corpo := []extension.Node{a.avisoErro()}
	if d.conectado == "" {
		botao := a.t("flow.connect")
		if d.conectando {
			botao = a.t("flow.connecting")
		}
		campo := func(rotulo, valor string, h extension.Handler, senha bool, dica string) extension.Node {
			return extension.Box.New(extension.BoxProps{Gap: 6}, extension.FormLabel.New(extension.FormLabelProps{Text: rotulo}),
				extension.Input.New(extension.InputProps{Value: valor, Password: senha, Placeholder: dica, OnChange: h}))
		}
		corpo = append(corpo,
			linhaDeCampos(campo(a.t("flow.url"), d.url, onDeParaURL, false, "https://youtrack.exemplo.com"), campo(a.t("flow.token"), d.token, onDeParaToken, true, "")),
			nota(a.t("flow.tokenHint")),
			extension.Box.New(extension.BoxProps{Direction: extension.DirectionRow},
				extension.Button.New(extension.ButtonProps{Text: botao, Disabled: d.conectando, OnPress: onDeParaConn})))
	} else {
		corpo = append(corpo, extension.Box.New(extension.BoxProps{Direction: extension.DirectionRow, Gap: 8, Align: extension.AlignCenter},
			extension.Box.New(extension.BoxProps{Grow: 1}, nota(a.t("flow.connected", i18n.Args{"user": d.conectado, "url": d.url}))),
			extension.Button.New(extension.ButtonProps{Text: a.t("flow.change"), Variant: extension.VariantGhost, Size: extension.SizeSM, OnPress: onDeParaRe})))
	}
	cab := func(t string) extension.Node {
		return extension.Label.New(extension.LabelProps{Text: t, Size: 12, Weight: extension.FontSemibold, Color: corApagada})
	}
	corpo = append(corpo, extension.Box.New(extension.BoxProps{Direction: extension.DirectionRow, Gap: 12},
		extension.Box.New(extension.BoxProps{Grow: 1}, cab(a.t("depara.lich"))),
		extension.Box.New(extension.BoxProps{Grow: 1}, cab(a.t("depara.youtrack"))),
		extension.Box.New(extension.BoxProps{Grow: 1}, cab(a.t("depara.stages"))),
		extension.Box.New(extension.BoxProps{Width: 28})))
	var modelos []string
	for _, e := range a.cfg.Esteiras {
		if len(e.Etapas) > 0 {
			modelos = append(modelos, e.Projeto)
		}
	}
	for i, l := range d.linhas {
		n := strconv.Itoa(i)
		var yt extension.Node
		switch {
		case d.conectado == "":
			yt = nota(l.yt.Projeto)
		default:
			yt = a.seletorEm(onDeParaYT, n, l.yt.Projeto, sugeridos(l.projeto, d.ytProjetos), a.t("flow.none"))
		}
		etapas := nota("")
		switch {
		case l.carregando:
			etapas = nota(a.t("flow.loadingFields"))
		case l.indice >= 0 && len(a.cfg.Esteiras[l.indice].Etapas) > 0:
			etapas = nota(a.t("depara.stageCount", i18n.Args{"count": len(a.cfg.Esteiras[l.indice].Etapas)}))
		case l.yt.Projeto != "" && len(modelos) > 0:
			etapas = a.seletorEm(onDeParaCopy, n, l.copiarDe, modelos, a.t("flow.noStages"))
		}
		mais := extension.Box.New(extension.BoxProps{Width: 28})
		if l.indice >= 0 && a.cfg.Esteiras[l.indice].YouTrack != nil {
			mais = extension.Box.New(extension.BoxProps{Width: 28},
				extension.IconAction.New(extension.IconActionProps{Icon: "sliders-horizontal", Label: a.t("flow.advanced"), OnPress: extension.Handler(onDeParaMore + n)}))
		}
		corpo = append(corpo, extension.Box.New(extension.BoxProps{Direction: extension.DirectionRow, Gap: 12, Align: extension.AlignCenter},
			extension.Box.New(extension.BoxProps{Grow: 1}, extension.Label.New(extension.LabelProps{Text: l.projeto, MaxLines: 1})),
			extension.Box.New(extension.BoxProps{Grow: 1}, yt),
			extension.Box.New(extension.BoxProps{Grow: 1}, etapas),
			mais))
	}
	corpo = append(corpo, extension.CheckRow.New(extension.CheckRowProps{Checked: d.umaTela, Label: a.t("oneScreen.option"), Note: a.t("oneScreen.note"), OnChange: onDeParaUmaTela}))
	if d.umaTela {
		corpo = append(corpo, extension.CheckRow.New(extension.CheckRowProps{Checked: d.vazios, Label: a.t("oneScreen.hideEmpty"), Note: a.t("oneScreen.hideEmptyNote"), OnChange: onDeParaVazios}))
	}
	return extension.Dialog.New(extension.DialogProps{
		Open: true, Title: a.t("depara.title"), Description: a.t("depara.description"), MaxWidth: 760, Top: 24, OnClose: onDeParaClose,
		Actions: []extension.Node{
			extension.Button.New(extension.ButtonProps{Text: a.t("role.cancel"), Variant: extension.VariantGhost, OnPress: onDeParaClose}),
			extension.Button.New(extension.ButtonProps{Text: a.t("role.save"), OnPress: onDeParaSave}),
		},
	}, extension.Box.New(extension.BoxProps{Gap: 12}, corpo...))
}
