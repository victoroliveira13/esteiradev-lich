package main

import (
	"sort"
	"strconv"
	"strings"

	"github.com/lichdotdev/lich/extension"
	"github.com/lichdotdev/lich/extension/i18n"
)

const (
	corAguardando = "#f59e0b"
	corOcupada    = "#3b82f6"
	corConcluida  = "#22c55e"
	corBug        = "#ef4444"
	corApagada    = "muted-foreground"
	larguraLado   = 320
)

func (a *app) render() {
	var atalhos []extension.Shortcut
	if a.aberto != nil {
		atalhos = append(atalhos, extension.Shortcut{Keys: "Escape", Handler: onCardClose})
	}
	a.send(extension.Render.New(extension.RenderData{Surface: surfaceID, Root: a.tela(), Shortcuts: atalhos}))
}

func (a *app) tela() extension.Node {
	lado, principal := a.lateral(), a.quadro()
	if a.cfg.UmaTela {
		lado = a.lateralUnica()
		principal = a.quadroUnico()
	}
	if a.aberto != nil {
		principal = a.telaCard()
	}
	filhos := []extension.Node{lado, extension.VerticalRule.New(extension.NoProps{}), principal}
	if a.edicao != nil {
		filhos = append(filhos, a.dialogoEtapa())
	}
	if a.fluxo != nil {
		filhos = append(filhos, a.dialogoFluxo())
	}
	if a.depara != nil {
		filhos = append(filhos, a.dialogoDePara())
	}
	if a.tomado != nil {
		filhos = append(filhos, a.dialogoTomado())
	}
	return extension.Box.New(extension.BoxProps{Direction: extension.DirectionRow, Grow: 1}, filhos...)
}

// quadro is the open flow's board, the tab's whole screen but the sidebar.
func (a *app) quadro() extension.Node {
	partes := []extension.Node{a.topo(), extension.Separator.New(extension.NoProps{})}
	if faixa, ok := a.faixaEspera(); ok {
		partes = append(partes, faixa)
	}
	return extension.Box.New(extension.BoxProps{Grow: 1}, append(partes, a.colunas())...)
}

func (a *app) topo() extension.Node {
	filhos := []extension.Node{
		extension.Glyph.New(extension.GlyphProps{Name: "kanban", Size: 16, Color: corApagada}),
		extension.Label.New(extension.LabelProps{Text: a.t("title"), Weight: extension.FontSemibold}),
	}
	switch {
	case a.cfg.UmaTela:
		filhos = append(filhos, extension.Label.New(extension.LabelProps{Text: a.t("oneScreen.all"), Color: corApagada}))
	case len(a.cfg.Esteiras) > 1:
		for i, e := range a.cfg.Esteiras {
			filhos = append(filhos, extension.Chip.New(extension.ChipProps{Label: e.Projeto, On: i == a.ativa, OnPress: extension.Handler(onProject + strconv.Itoa(i))}))
		}
	case a.esteira() != nil:
		filhos = append(filhos, extension.Label.New(extension.LabelProps{Text: a.esteira().Projeto, Color: corApagada}))
	}
	if !a.cfg.UmaTela {
		filhos = append(filhos, a.resumo()...)
	}
	filhos = append(filhos,
		extension.Box.New(extension.BoxProps{Grow: 1}),
		extension.IconAction.New(extension.IconActionProps{Icon: "settings", Label: a.t("depara.title"), OnPress: onDeParaOpen}),
		extension.IconAction.New(extension.IconActionProps{Icon: "archive-restore", Label: a.t("closeDone.label"), OnPress: onCloseDone}),
		extension.IconAction.New(extension.IconActionProps{Icon: "refresh-cw", Label: a.t("refresh"), OnPress: onRefresh}),
	)
	linha := extension.Box.New(extension.BoxProps{Direction: extension.DirectionRow, Gap: 8, PaddingX: 16, Height: 48, Align: extension.AlignCenter}, filhos...)
	if a.erro == "" {
		return linha
	}
	return extension.Box.New(extension.BoxProps{Gap: 4}, linha,
		extension.Box.New(extension.BoxProps{PaddingX: 16, PaddingY: 4}, extension.Notice.New(extension.TextProps{Text: a.erro})))
}

// lateral is the source's demands not started yet.
func (a *app) lateral() extension.Node {
	l := a.listaLateral()
	cabecalho := extension.Box.New(extension.BoxProps{Direction: extension.DirectionRow, Gap: 8, PaddingX: 16, Height: 48, Align: extension.AlignCenter},
		extension.Label.New(extension.LabelProps{Text: a.t("sidebar.title"), Weight: extension.FontSemibold}),
		extension.Label.New(extension.LabelProps{Text: strconv.Itoa(l.itens), Size: 12, Color: corApagada}),
		extension.Box.New(extension.BoxProps{Grow: 1}),
		a.botaoOcultos(l.ocultos),
	)
	campos := []extension.Node{a.campoFiltro()}
	// Built from every demand, so a hidden group stays in the menu to show again.
	if len(l.opcoes) > 0 {
		campos = append(campos, a.menuDeGrupo(l.opcoes, l.ativo))
	}
	filtro := extension.Box.New(extension.BoxProps{PaddingX: 12, PaddingY: 8, Gap: 8}, campos...)
	return extension.Box.New(extension.BoxProps{Width: larguraLado},
		cabecalho, extension.Separator.New(extension.NoProps{}), filtro,
		extension.Scroll.New(extension.ScrollProps{}, extension.Box.New(extension.BoxProps{PaddingX: 8, PaddingY: 4, Gap: 2}, l.nos...)),
	)
}

func (a *app) campoFiltro() extension.Node {
	return extension.Input.New(extension.InputProps{Value: a.filtro, Placeholder: a.t("sidebar.filter"), Leading: "search", Clearable: true, Height: 32, OnChange: onFilter})
}

// conteudoLateral is the open flow's part of the sidebar: its rows, how many
// demands they show and hide, and the groups its menu offers.
type conteudoLateral struct {
	nos                        []extension.Node
	itens, ocultos, arquivados int
	opcoes                     []grupo
	ativo                      string
}

func (a *app) listaLateral() conteudoLateral {
	var livres, comOcultas []item
	nOcultos := 0
	e := a.esteira()
	for _, it := range herdarGrupo(a.filaAtual()) {
		if e == nil || a.cartao(e.Projeto+"|"+it.ID) != nil || a.arquivado(e.Projeto+"|"+it.ID) {
			continue
		}
		oculto := a.demandaOculta(e.Projeto, it)
		if oculto {
			nOcultos++
		}
		comOcultas = append(comOcultas, it)
		if a.grupoOculto(it.Grupo) && !a.verOcultos {
			continue
		}
		if oculto == a.verOcultos {
			livres = append(livres, it)
		}
	}
	grupos := gruposDe(livres)
	var menu []grupo
	for _, g := range a.gruposAtuais() {
		if !a.grupoOculto(g.Nome) {
			menu = append(menu, g)
		}
	}
	ativo := grupoAtivo(a.grupoEscolhido(), menu, grupos)
	var bugs []extension.Node
	var demais []item
	for _, it := range livres {
		if ativo != todosGrupos && it.Grupo != ativo && !it.Destaque {
			continue
		}
		if f := strings.ToLower(a.filtro); f != "" && !strings.Contains(strings.ToLower(it.ID+" "+it.Titulo), f) {
			continue
		}
		if it.Destaque {
			bugs = append(bugs, a.itemFila(it))
		} else {
			demais = append(demais, it)
		}
	}
	itens := len(bugs) + len(demais)
	lista := []extension.Node{extension.InlineEmptyState.New(extension.EmptyStateProps{Icon: "inbox", Title: a.t("sidebar.empty")})}
	if itens > 0 {
		rotulo := ativo
		if ativo == todosGrupos {
			rotulo = a.t("sidebar.allGroups")
		}
		lista = nil
		if len(bugs) > 0 {
			lista = append(append(lista, secaoLateral(a.nomeDestaque(), len(bugs), corBug)), bugs...)
		}
		if len(demais) > 0 {
			lista = append(lista, secaoLateral(rotulo, len(demais), ""))
			for _, b := range agruparPorEpico(demais) {
				lista = append(lista, a.blocoFila(b))
			}
		}
	}
	arq := a.listaArquivados(ativo)
	if len(arq) > 0 {
		lista = append(append(lista, secaoLateral(a.t("sidebar.archived"), len(arq), "")), arq...)
	}
	return conteudoLateral{nos: lista, itens: itens, ocultos: nOcultos, arquivados: len(arq), opcoes: opcoesDeGrupo(a.gruposAtuais(), gruposDe(comOcultas)), ativo: ativo}
}

// menuDeGrupo is the group picker: each group a row with an eye that hides
// it and its name that picks it. A menu row takes one action, so this is a
// panel of plain rows rather than a menu.
func (a *app) menuDeGrupo(opcoes []grupo, ativo string) extension.Node {
	rotulo := ativo
	if ativo == todosGrupos {
		rotulo = a.t("sidebar.allGroups")
	}
	linhas := []extension.Node{a.linhaGrupo(nil, a.t("sidebar.allGroups"), "", ativo == todosGrupos, false, extension.Handler(onGroup+todosGrupos))}
	var ocultas []extension.Node
	for _, g := range opcoes {
		if a.grupoOculto(g.Nome) {
			olho := extension.IconAction.New(extension.IconActionProps{Icon: "eye-off", Label: a.t("sidebar.showGroup", i18n.Args{"group": a.nomeGrupo()}), OnPress: extension.Handler(onShowGroup + g.Nome)})
			ocultas = append(ocultas, a.linhaGrupo(&olho, g.Nome, g.Periodo, false, true, extension.Handler(onShowGroup+g.Nome)))
			continue
		}
		olho := extension.IconAction.New(extension.IconActionProps{Icon: "eye", Label: a.t("sidebar.hideGroup", i18n.Args{"group": a.nomeGrupo()}), OnPress: extension.Handler(onHideGroup + g.Nome)})
		linhas = append(linhas, a.linhaGrupo(&olho, g.Nome, g.Periodo, g.Nome == ativo, false, extension.Handler(onGroup+g.Nome)))
	}
	// The hidden groups gather under one row at the foot, opened on demand;
	// an eye there brings a group back to the list above.
	if len(ocultas) > 0 {
		seta := "chevron-right"
		if a.verGruposOcultos {
			seta = "chevron-down"
		}
		linhas = append(linhas, extension.Separator.New(extension.NoProps{}),
			extension.PopoverRow.New(extension.PopoverRowProps{OnPress: onToggleHiddenGroups},
				extension.Box.New(extension.BoxProps{Direction: extension.DirectionRow, Gap: 8, PaddingX: 6, Align: extension.AlignCenter},
					extension.Glyph.New(extension.GlyphProps{Name: "eye-off", Size: 14, Color: corApagada}),
					extension.Box.New(extension.BoxProps{Grow: 1}, extension.Label.New(extension.LabelProps{Text: a.t("sidebar.hiddenGroups", i18n.Args{"count": len(ocultas)}), Size: 13, Color: corApagada})),
					extension.Glyph.New(extension.GlyphProps{Name: extension.Icon(seta), Size: 14, Color: corApagada}),
				)),
			extension.Collapse.New(extension.CollapseProps{Open: a.verGruposOcultos}, extension.Box.New(extension.BoxProps{Gap: 2}, ocultas...)))
	}
	return extension.DropdownPanel.New(extension.DropdownPanelProps{
		Trigger: extension.SelectTrigger.New(extension.SelectTriggerProps{Value: rotulo}),
		Width:   larguraLado - 24,
	}, extension.Box.New(extension.BoxProps{Gap: 2, Padding: 4}, linhas...))
}

// linhaGrupo is one row of the group picker; olho is nil for "all groups".
func (a *app) linhaGrupo(olho *extension.Node, nome, periodo string, marcado, apagado bool, escolher extension.Handler) extension.Node {
	marca := extension.Box.New(extension.BoxProps{Width: 14})
	if marcado {
		marca = extension.Glyph.New(extension.GlyphProps{Name: "check", Size: 14})
	}
	cor := ""
	if apagado {
		cor = corApagada
	}
	inicio := extension.Box.New(extension.BoxProps{Width: 28})
	if olho != nil {
		inicio = *olho
	}
	return extension.Box.New(extension.BoxProps{Direction: extension.DirectionRow, Gap: 2, Align: extension.AlignCenter},
		inicio,
		extension.Box.New(extension.BoxProps{Grow: 1},
			extension.PopoverRow.New(extension.PopoverRowProps{OnPress: escolher},
				extension.Box.New(extension.BoxProps{Direction: extension.DirectionRow, Gap: 8, Align: extension.AlignCenter},
					marca,
					extension.Box.New(extension.BoxProps{Grow: 1}, extension.Label.New(extension.LabelProps{Text: nome, Size: 13, Color: cor, MaxLines: 1})),
					extension.Label.New(extension.LabelProps{Text: periodo, Size: 11, Color: corApagada}),
				))))
}

// herdarGrupo gives a demand with no group its epic's, so the children of an
// epic planned in a sprint show under it there.
func herdarGrupo(fila []item) []item {
	grupos := map[string]string{}
	for _, it := range fila {
		grupos[it.ID] = it.Grupo
	}
	com := make([]item, len(fila))
	for i, it := range fila {
		if it.Grupo == "" && it.Pai != nil {
			it.Grupo = grupos[it.Pai.ID]
		}
		com[i] = it
	}
	return com
}

// bloco is one entry of the sidebar's queue: a demand on its own, or an epic
// with its children, the epic itself in Item when the queue lists it too.
type bloco struct {
	Item   *item
	Epico  *pai
	Filhos []item
}

// agruparPorEpico gathers the demands under their epics, each group where
// its first demand was, and the rest in their order.
func agruparPorEpico(itens []item) []bloco {
	temFilhos := map[string]bool{}
	for _, it := range itens {
		if it.Pai != nil {
			temFilhos[it.Pai.ID] = true
		}
	}
	var blocos []bloco
	posicao := map[string]int{}
	grupo := func(p pai) *bloco {
		i, ok := posicao[p.ID]
		if !ok {
			i = len(blocos)
			posicao[p.ID] = i
			blocos = append(blocos, bloco{Epico: &p})
		}
		return &blocos[i]
	}
	for _, it := range itens {
		switch {
		case it.Pai != nil:
			b := grupo(*it.Pai)
			b.Filhos = append(b.Filhos, it)
		case temFilhos[it.ID]:
			b := grupo(pai{ID: it.ID, Titulo: it.Titulo})
			b.Item, b.Epico.Titulo = &it, it.Titulo
		default:
			blocos = append(blocos, bloco{Item: &it})
		}
	}
	return blocos
}

// blocoFila draws an entry of the queue: an epic is a heading that folds its
// children, and takes the demand's actions when the queue lists it.
func (a *app) blocoFila(b bloco) extension.Node {
	if b.Epico == nil {
		return a.itemFila(*b.Item)
	}
	aberto := !a.epicosFechados[b.Epico.ID]
	seta := "chevron-down"
	if !aberto {
		seta = "chevron-right"
	}
	dobrar := extension.Handler(onToggleEpic + b.Epico.ID)
	cabeca := []extension.Node{extension.Box.New(extension.BoxProps{Grow: 1},
		extension.PopoverRow.New(extension.PopoverRowProps{OnPress: dobrar},
			extension.Box.New(extension.BoxProps{Direction: extension.DirectionRow, Gap: 8, Align: extension.AlignCenter},
				extension.Glyph.New(extension.GlyphProps{Name: extension.Icon(seta), Size: 12, Color: corApagada}),
				extension.Glyph.New(extension.GlyphProps{Name: "layers", Size: 12, Color: corApagada}),
				extension.Box.New(extension.BoxProps{Grow: 1}, extension.Label.New(extension.LabelProps{Text: b.Epico.Titulo, Size: 13, Weight: extension.FontSemibold, MaxLines: 1})),
				extension.Label.New(extension.LabelProps{Text: strconv.Itoa(len(b.Filhos)), Size: 11, Color: corApagada}),
			)))}
	entradas := []extension.MenuEntry{{Label: a.t("cardView.open"), Icon: "file-text", OnSelect: extension.Handler(onCardOpen + b.Epico.ID)}}
	if b.Item != nil {
		acao, menu := a.acoesFila(*b.Item)
		cabeca = append(cabeca, acao)
		entradas = append(entradas, menu...)
	}
	filhos := make([]extension.Node, 0, len(b.Filhos))
	for _, it := range b.Filhos {
		filhos = append(filhos, a.itemFila(it))
	}
	return extension.Box.New(extension.BoxProps{Gap: 2},
		extension.ContextMenu.New(extension.ContextMenuProps{Entries: entradas},
			extension.Box.New(extension.BoxProps{Direction: extension.DirectionRow, Gap: 4, PaddingX: 4, Align: extension.AlignCenter}, cabeca...)).WithKey("epico:"+b.Epico.ID),
		extension.Collapse.New(extension.CollapseProps{Open: aberto},
			extension.Box.New(extension.BoxProps{Direction: extension.DirectionRow},
				extension.Box.New(extension.BoxProps{Width: 12}),
				extension.Box.New(extension.BoxProps{Grow: 1, Gap: 2}, filhos...))),
	).WithKey("bloco:" + b.Epico.ID)
}

func (a *app) itemFila(it item) extension.Node {
	marca := extension.Glyph.New(extension.GlyphProps{Name: "circle-dashed", Size: 12, Color: corApagada})
	if it.Destaque {
		marca = extension.Glyph.New(extension.GlyphProps{Name: "bug", Size: 12, Color: corBug})
	}
	texto := extension.Box.New(extension.BoxProps{Grow: 1},
		extension.PopoverRow.New(extension.PopoverRowProps{OnPress: extension.Handler(onCardOpen + it.ID)},
			extension.Box.New(extension.BoxProps{Direction: extension.DirectionRow, Gap: 8, Align: extension.AlignCenter},
				marca,
				extension.Box.New(extension.BoxProps{Grow: 1}, extension.Label.New(extension.LabelProps{Text: it.Titulo, Size: 13, MaxLines: 1})),
				extension.Label.New(extension.LabelProps{Text: it.ID, Mono: true, Size: 11, Color: corApagada}),
			)))
	acao, menu := a.acoesFila(it)
	linha := extension.Box.New(extension.BoxProps{Direction: extension.DirectionRow, Gap: 4, PaddingX: 4, Align: extension.AlignCenter}, texto, acao)
	entradas := append([]extension.MenuEntry{{Label: a.t("cardView.open"), Icon: "file-text", OnSelect: extension.Handler(onCardOpen + it.ID)}}, menu...)
	return extension.ContextMenu.New(extension.ContextMenuProps{Entries: entradas}, linha).WithKey(it.ID)
}

// acoesFila is a queued demand's button and menu entries past "see card":
// start it, or hide it; in the hidden view, bring it back.
func (a *app) acoesFila(it item) (extension.Node, []extension.MenuEntry) {
	acao := extension.IconAction.New(extension.IconActionProps{Icon: "play", Label: a.t("sidebar.start"), OnPress: extension.Handler(onStart + it.ID)})
	ocultar := extension.MenuEntry{Label: a.t("sidebar.hide"), Icon: "eye-off", OnSelect: extension.Handler(onHide + it.ID)}
	if a.verOcultos {
		acao = extension.IconAction.New(extension.IconActionProps{Icon: "eye", Label: a.t("sidebar.unhide"), OnPress: extension.Handler(onUnhide + it.ID)})
		ocultar = extension.MenuEntry{Label: a.t("sidebar.unhide"), Icon: "eye", OnSelect: extension.Handler(onUnhide + it.ID)}
	}
	return acao, []extension.MenuEntry{
		{Label: a.t("sidebar.start"), Icon: "play", OnSelect: extension.Handler(onStart + it.ID)},
		{Kind: extension.MenuSeparator},
		ocultar,
	}
}

// arquivadosVisiveis is the active flow's archived cards in the group the
// sidebar shows and matching its filter. A card's group is the source's
// while it lists the demand, else the one it had when it started.
func (a *app) arquivadosVisiveis(ativo string) []*cartao {
	e := a.esteira()
	if e == nil {
		return nil
	}
	f := strings.ToLower(a.filtro)
	var visiveis []*cartao
	fila := herdarGrupo(a.filaAtual())
	for _, c := range a.arquivados {
		grupo := c.Grupo
		for _, it := range fila {
			if it.ID == c.ID {
				grupo = it.Grupo
			}
		}
		if c.Projeto != e.Projeto || (ativo != todosGrupos && grupo != ativo) ||
			(f != "" && !strings.Contains(strings.ToLower(c.ID+" "+c.Titulo), f)) {
			continue
		}
		visiveis = append(visiveis, c)
	}
	return visiveis
}

// listaArquivados draws the archived cards the sidebar shows.
func (a *app) listaArquivados(ativo string) []extension.Node {
	var linhas []extension.Node
	for _, c := range a.arquivadosVisiveis(ativo) {
		texto := extension.Box.New(extension.BoxProps{Grow: 1},
			extension.PopoverRow.New(extension.PopoverRowProps{OnPress: extension.Handler(onCardOpen + c.ID)},
				extension.Box.New(extension.BoxProps{Direction: extension.DirectionRow, Gap: 8, Align: extension.AlignCenter},
					extension.Glyph.New(extension.GlyphProps{Name: "archive", Size: 12, Color: corApagada}),
					extension.Box.New(extension.BoxProps{Grow: 1}, extension.Label.New(extension.LabelProps{Text: c.Titulo, Size: 13, MaxLines: 1})),
					extension.Label.New(extension.LabelProps{Text: c.ID, Mono: true, Size: 11, Color: corApagada}),
				)))
		voltar := extension.Handler(onUnshelve + c.key())
		// A card archived on a question to the source carries a bar: red while
		// it waits for the answer, green once someone answered.
		marca := extension.Box.New(extension.BoxProps{Width: 3})
		if !c.Perguntado.IsZero() {
			cor := corBug
			if c.Respondido {
				cor = corConcluida
			}
			marca = extension.Box.New(extension.BoxProps{Width: 3, Height: 18, Radius: 2, Background: cor})
		}
		linha := extension.Box.New(extension.BoxProps{Direction: extension.DirectionRow, Gap: 4, PaddingX: 4, Align: extension.AlignCenter}, marca, texto,
			extension.IconAction.New(extension.IconActionProps{Icon: "archive-restore", Label: a.t("sidebar.unshelve"), OnPress: voltar}))
		linhas = append(linhas, extension.ContextMenu.New(extension.ContextMenuProps{Entries: []extension.MenuEntry{
			{Label: a.t("cardView.open"), Icon: "file-text", OnSelect: extension.Handler(onCardOpen + c.ID)},
			{Label: a.t("sidebar.unshelve"), Icon: "archive-restore", OnSelect: voltar},
		}}, linha).WithKey("arquivado:"+c.ID))
	}
	return linhas
}

// dialogoTomado tells the person an archived card can't go on and offers to
// delete its worktree.
func (a *app) dialogoTomado() extension.Node {
	c := a.tomado
	origem := ""
	if e := a.esteiraDe(c.Projeto); e != nil {
		origem = e.Origem
	}
	return extension.Dialog.New(extension.DialogProps{
		Open: true, Title: a.t("taken.title", i18n.Args{"id": c.ID}), Description: a.t("taken.description", i18n.Args{"source": origem}),
		MaxWidth: 520, OnClose: onTakenClose,
		Actions: []extension.Node{
			extension.Button.New(extension.ButtonProps{Text: a.t("taken.keep"), Variant: extension.VariantGhost, OnPress: onTakenClose}),
			extension.Button.New(extension.ButtonProps{Text: a.t("taken.remove"), Variant: extension.VariantDestructive, OnPress: onTakenRemove}),
		},
	}, extension.Box.New(extension.BoxProps{Gap: 8}, a.avisoErro(), extension.Label.New(extension.LabelProps{Text: c.Titulo, Size: 13})))
}

// secaoLateral heads a block of the sidebar with its name and count.
func secaoLateral(nome string, n int, cor string) extension.Node {
	if cor == "" {
		cor = corApagada
	}
	return extension.Box.New(extension.BoxProps{Direction: extension.DirectionRow, Gap: 6, PaddingX: 8, PaddingY: 6, Align: extension.AlignCenter},
		extension.Label.New(extension.LabelProps{Text: strings.ToUpper(nome), Size: 11, Weight: extension.FontSemibold, Color: cor, MaxLines: 1}),
		extension.Label.New(extension.LabelProps{Text: strconv.Itoa(n), Size: 11, Color: corApagada}))
}

// botaoOcultos switches the sidebar between the queue and the hidden demands.
func (a *app) botaoOcultos(n int) extension.Node {
	if !a.verOcultos && n == 0 {
		return extension.Box.New(extension.BoxProps{})
	}
	rotulo := a.t("sidebar.showHidden", i18n.Args{"n": n})
	if a.verOcultos {
		rotulo = a.t("sidebar.backToQueue")
	}
	return extension.Chip.New(extension.ChipProps{Label: rotulo, On: a.verOcultos, OnPress: onShowHidden})
}

func (a *app) colunas() extension.Node {
	e := a.esteira()
	if e == nil {
		if !a.carregou {
			return extension.EmptyState.New(extension.EmptyStateProps{Icon: "loader", Title: a.t("loading")})
		}
		return extension.EmptyState.New(extension.EmptyStateProps{Icon: "kanban", Title: a.t("noFlow"), Description: a.t("flow.start")},
			extension.Button.New(extension.ButtonProps{Text: a.t("depara.title"), Icon: "settings", OnPress: onDeParaOpen}))
	}
	cols := make([]extension.Node, 0, len(e.Etapas)+1)
	for i, et := range e.Etapas {
		cols = append(cols, a.coluna(e, i, et.Papel), divisoria())
	}
	cols = append(cols,
		extension.IconAction.New(extension.IconActionProps{Icon: "plus", Label: a.t("stage.add"), OnPress: onStageNew}),
		divisoria(),
		a.coluna(e, len(e.Etapas), a.t("done")))
	return extension.Box.New(extension.BoxProps{Direction: extension.DirectionRow, Gap: 12, Padding: 12, Grow: 1}, cols...)
}

// divisoria is the hairline between two columns.
func divisoria() extension.Node {
	return extension.Box.New(extension.BoxProps{Width: 1, Background: "border"})
}

func (a *app) coluna(e *esteira, i int, nome string) extension.Node {
	var cards []extension.Node
	coluna := daColuna(a.cartoes, e.Projeto, i)
	// A card the reviewer sent back goes to the top: it is waiting on you.
	sort.SliceStable(coluna, func(x, y int) bool { return precisaVoce(coluna[x]) && !precisaVoce(coluna[y]) })
	for _, c := range coluna {
		cards = append(cards, a.card(c, i == len(e.Etapas)))
	}
	icone := extension.HollowDot.New(extension.ColorProps{Color: corApagada})
	if i == len(e.Etapas) {
		icone = extension.StatusDot.New(extension.ColorProps{Color: corConcluida})
	}
	if nome == "" {
		nome = a.t("role.none")
	}
	// The name takes what room is left and cuts short, so the count and the
	// pencil always fit.
	filhos := []extension.Node{
		icone,
		extension.Box.New(extension.BoxProps{Grow: 1},
			extension.Label.New(extension.LabelProps{Text: nome, Size: 13, Weight: extension.FontSemibold, MaxLines: 1})),
		extension.Label.New(extension.LabelProps{Text: a.contagem(e, i, len(cards)), Size: 12, Color: corApagada}),
	}
	if i < len(e.Etapas) {
		filhos = append(filhos,
			extension.IconAction.New(extension.IconActionProps{Icon: "pencil", Label: a.t("stage.edit"), OnPress: extension.Handler(onStageOpen + strconv.Itoa(i))}))
	}
	cabecalho := extension.Box.New(extension.BoxProps{Direction: extension.DirectionRow, Gap: 8, PaddingX: 8, Height: 32, Align: extension.AlignCenter}, filhos...)
	lista := extension.SortableList.New(extension.SortableListProps{Group: boardGroup, Gap: 8, OnMove: extension.Handler(onMove + strconv.Itoa(i)), OnReorder: extension.Handler(onReorder + strconv.Itoa(i))}, cards...).WithKey("etapa-" + strconv.Itoa(i))
	return extension.Box.New(extension.BoxProps{Grow: 1, Gap: 8, Padding: 8, Align: extension.AlignStretch},
		cabecalho, extension.Scroll.New(extension.ScrollProps{}, lista))
}

func (a *app) card(c *cartao, concluida bool) extension.Node {
	marca, situacao := a.situacao(c, concluida)
	var canto extension.Node
	switch {
	case c.diff.Added+c.diff.Deleted > 0:
		canto = extension.DiffStat.New(extension.DiffStatProps{Added: c.diff.Added, Deleted: c.diff.Deleted})
	case c.pr != nil:
		canto = extension.Label.New(extension.LabelProps{Text: "PR #" + strconv.Itoa(c.pr.Number), Mono: true, Size: 11, Color: corApagada})
	}
	topo := []extension.Node{
		extension.HoverLink.New(extension.LinkProps{Text: c.ID, OnPress: extension.Handler(onCardOpen + c.ID)}),
		extension.Box.New(extension.BoxProps{Grow: 1}),
	}
	if canto.Type != "" {
		topo = append(topo, canto)
	}
	topo = append(topo, extension.IconAction.New(extension.IconActionProps{Icon: "square-terminal", Label: a.t("card.open"), OnPress: extension.Handler(onFocus + c.key())}))
	cor := a.corDoCard(c, concluida)
	corTitulo := ""
	if concluida {
		corTitulo = corApagada
	}
	corSituacao := corApagada
	if cor == corAguardando || cor == corBug {
		corSituacao = cor
	}
	linhas := []extension.Node{
		extension.Box.New(extension.BoxProps{Direction: extension.DirectionRow, Gap: 6, Align: extension.AlignCenter}, topo...),
		extension.Label.New(extension.LabelProps{Text: c.Titulo, Size: 13, MaxLines: 2, Color: corTitulo}),
		a.voltaDoCard(c),
		extension.Box.New(extension.BoxProps{Direction: extension.DirectionRow, Gap: 6, Align: extension.AlignCenter},
			marca, extension.Box.New(extension.BoxProps{Grow: 1},
				extension.Label.New(extension.LabelProps{Text: situacao, Size: 12, Color: corSituacao, MaxLines: 1}))),
	}
	// Only an opaque background here: lich's window panics drawing a button
	// over a translucent one.
	corpo := extension.Box.New(extension.BoxProps{Gap: 6, Padding: 12, Radius: 8, Background: "background"}, linhas...)
	if cor != "" {
		// A box takes no border color: a box in the state's color one pixel
		// bigger draws it.
		corpo = extension.Box.New(extension.BoxProps{Padding: 1, Radius: 9, Background: cor}, corpo)
	}
	entradas := []extension.MenuEntry{
		{Label: a.t("card.open"), Icon: "square-terminal", OnSelect: extension.Handler(onFocus + c.key())},
		{Label: a.t("cardView.open"), Icon: "file-text", OnSelect: extension.Handler(onCardOpen + c.ID)},
		{Label: a.t("review.open"), Icon: "file-search", Disabled: c.Revisao == "", OnSelect: extension.Handler(onReviewOpen + c.key())},
	}
	if a.precisaLiberar(c) {
		entradas = append(entradas, extension.MenuEntry{Label: a.t("gate.releaseButton"), Icon: "play", OnSelect: extension.Handler(onRelease + c.key())})
	}
	if len(c.threads) > 0 {
		entradas = append(entradas, extension.MenuEntry{Label: a.t("reviewPR.handle"), Icon: "message-square-warning", OnSelect: extension.Handler(onReviewPR + c.key())})
	}
	if c.bloqueado {
		entradas = append(entradas, extension.MenuEntry{Label: a.t("blocked.handle"), Icon: "message-square-warning", OnSelect: extension.Handler(onHandleBlocked + c.key())})
	}
	entradas = append(entradas,
		extension.MenuEntry{Kind: extension.MenuSeparator},
		extension.MenuEntry{Label: a.t("card.shelve"), Icon: "archive", OnSelect: extension.Handler(onShelve + c.key())},
		extension.MenuEntry{Label: a.t("card.remove"), Icon: "trash-2", Variant: extension.VariantDestructive, OnSelect: extension.Handler(onArchive + c.key())})
	return extension.ContextMenu.New(extension.ContextMenuProps{Entries: entradas}, corpo).WithKey(c.key())
}

// corDoCard is the color of the card's frame: red for a pull request review
// to handle, amber when it waits on you, blue while it runs, none otherwise.
func (a *app) corDoCard(c *cartao, concluida bool) string {
	switch {
	case precisaVoce(c):
		return corBug
	case concluida:
		return ""
	case c.Revisao != "", c.Pendente && c.Aguardando:
		return corAguardando
	case c.Pendente:
		return ""
	case !c.viva, c.Aguardando:
		return corAguardando
	case c.ocupada:
		return corOcupada
	}
	return ""
}

// situacao is the card's mark and one line saying where it stands.
func (a *app) situacao(c *cartao, concluida bool) (extension.Node, string) {
	switch {
	case len(c.threads) > 0:
		return extension.StatusDot.New(extension.ColorProps{Color: corBug}), a.t("reviewPR.button", i18n.Args{"count": len(c.threads)})
	case c.bloqueado:
		return extension.StatusDot.New(extension.ColorProps{Color: corBug}), a.t("card.blocked", i18n.Args{"source": a.origemDe(c)})
	case concluida:
		return extension.StatusDot.New(extension.ColorProps{Color: corConcluida}), a.t("card.done")
	case c.Pendente && c.Aguardando:
		return extension.StatusDot.New(extension.ColorProps{Color: corAguardando}), c.Motivo
	case c.Pendente:
		return extension.HollowDot.New(extension.ColorProps{Color: corApagada}), a.t("card.queued")
	case c.abrindo:
		return extension.HollowDot.New(extension.ColorProps{Color: corOcupada}), a.t("card.starting")
	case c.foraDoAr():
		return extension.StatusDot.New(extension.ColorProps{Color: corAguardando}), a.t("card.asleep")
	case !c.viva:
		return extension.StatusDot.New(extension.ColorProps{Color: corAguardando}), a.t("card.parked")
	case c.Aguardando:
		motivo := c.Motivo
		if motivo == "" {
			motivo = a.t("card.yourTurn")
		}
		return extension.StatusDot.New(extension.ColorProps{Color: corAguardando}), motivo
	case c.parado:
		return extension.HollowDot.New(extension.ColorProps{Color: corApagada}), a.t("card.idle")
	case c.ocupada:
		detalhe := c.detalhe
		if detalhe == "" {
			detalhe = a.t("card.working")
		}
		return extension.BeatingDot.New(extension.ColorProps{Color: corOcupada}), detalhe
	default:
		return extension.HollowDot.New(extension.ColorProps{Color: corOcupada}), a.t("card.starting")
	}
}

// contagem is the column's count, with the places held for cards sent back
// to an earlier stage: those hold the queue behind them.
func (a *app) contagem(e *esteira, i, n int) string {
	reservas := 0
	for _, c := range a.cartoes {
		if c.Projeto == e.Projeto && c.Volta == i+1 {
			reservas++
		}
	}
	if reservas == 0 {
		if i < len(e.Etapas) && e.Etapas[i].Limite > 0 {
			return strconv.Itoa(n) + " / " + strconv.Itoa(e.Etapas[i].Limite)
		}
		return strconv.Itoa(n)
	}
	return a.t("held", i18n.Args{"count": n, "held": reservas})
}

// voltaDoCard says, on a card sent back for a fix, which stage it returns to
// and what it is fixing.
func (a *app) voltaDoCard(c *cartao) extension.Node {
	e := a.esteiraDe(c.Projeto)
	if c.Volta == 0 || e == nil || c.Volta-1 >= len(e.Etapas) {
		return extension.Box.New(extension.BoxProps{Height: 0})
	}
	texto := a.t("goesBack", i18n.Args{"role": e.Etapas[c.Volta-1].Papel})
	if c.Ajuste != "" {
		texto += ": " + c.Ajuste
	}
	return extension.Box.New(extension.BoxProps{Direction: extension.DirectionRow, Gap: 6, Align: extension.AlignCenter},
		extension.Glyph.New(extension.GlyphProps{Name: "undo-2", Size: 12, Color: corAguardando}),
		extension.Box.New(extension.BoxProps{Grow: 1}, extension.Label.New(extension.LabelProps{Text: texto, Size: 12, Color: corAguardando, MaxLines: 2})))
}

// pedido is what a card waits on from you: the line that says it and the
// button that does it.
type pedido struct {
	cor, texto, botao string
	variante          extension.Variant
	acao              extension.Handler
}

// espera is what the card needs from you now, nil when it needs nothing.
func (a *app) espera(c *cartao) *pedido {
	switch {
	case len(c.threads) > 0:
		return &pedido{corBug, a.t("reviewPR.button", i18n.Args{"count": len(c.threads)}), a.t("reviewPR.handle"), extension.VariantDestructive, extension.Handler(onReviewPR + c.key())}
	case c.bloqueado:
		return &pedido{corBug, a.t("card.blocked", i18n.Args{"source": a.origemDe(c)}), a.t("blocked.handle"), extension.VariantDestructive, extension.Handler(onHandleBlocked + c.key())}
	case c.Revisao != "":
		return &pedido{corAguardando, a.t("inbox.review"), a.t("review.open"), extension.VariantDefault, extension.Handler(onReviewOpen + c.key())}
	case a.precisaLiberar(c):
		e := a.esteiraDe(c.Projeto)
		if !temVaga(a.cartoes, e, c.Etapa) {
			return nil
		}
		return &pedido{corAguardando, a.t("inbox.release", i18n.Args{"role": e.Etapas[c.Etapa].Papel}), a.t("gate.releaseButton"), extension.VariantDefault, extension.Handler(onRelease + c.key())}
	case c.Pendente:
		return nil
	case c.foraDoAr():
		return &pedido{corAguardando, a.t("card.asleep"), a.t("card.redo"), extension.VariantOutline, extension.Handler(onRedo + c.key())}
	case !c.viva:
		return &pedido{corAguardando, a.t("card.parked"), a.t("card.open"), extension.VariantOutline, extension.Handler(onFocus + c.key())}
	case c.Aguardando:
		motivo := c.Motivo
		if motivo == "" {
			motivo = a.t("card.yourTurn")
		}
		return &pedido{corAguardando, motivo, a.t("card.open"), extension.VariantOutline, extension.Handler(onFocus + c.key())}
	}
	return nil
}

func (a *app) precisaLiberar(c *cartao) bool {
	e := a.esteiraDe(c.Projeto)
	return e != nil && c.Pendente && c.Etapa < len(e.Etapas) && e.Etapas[c.Etapa].Liberar && !c.Liberado
}

// esperas are the cards of the shown flow that wait on you, in column order;
// the Concluído column waits on nobody but for a pull request review to
// handle.
func (a *app) esperas() []*cartao {
	e := a.esteira()
	if e == nil {
		return nil
	}
	var fila []*cartao
	for i := range e.Etapas {
		for _, c := range daColuna(a.cartoes, e.Projeto, i) {
			if a.espera(c) != nil {
				fila = append(fila, c)
			}
		}
	}
	for _, c := range daColuna(a.cartoes, e.Projeto, len(e.Etapas)) {
		if precisaVoce(c) {
			fila = append(fila, c)
		}
	}
	return fila
}

// precisaVoce says a concluded card came back to you: a pull request review
// to handle, or the source blocked it.
func precisaVoce(c *cartao) bool { return len(c.threads) > 0 || c.bloqueado }

func (a *app) origemDe(c *cartao) string {
	if e := a.esteiraDe(c.Projeto); e != nil {
		return e.Origem
	}
	return ""
}

// faixaEspera lists, above the board, every card that waits on a click of
// yours, one row each with the button that answers it.
func (a *app) faixaEspera() (extension.Node, bool) {
	linhas := a.linhasEspera()
	if len(linhas) == 0 {
		return extension.Node{}, false
	}
	return a.caixaEspera(linhas), true
}

func (a *app) caixaEspera(linhas []extension.Node) extension.Node {
	titulo := extension.Label.New(extension.LabelProps{Text: strings.ToUpper(a.t("inbox.title")), Size: 11, Weight: extension.FontSemibold, Color: corAguardando})
	return extension.Box.New(extension.BoxProps{Gap: 6, PaddingX: 20, PaddingY: 8}, append([]extension.Node{titulo}, linhas...)...)
}

// linhasEspera is a row for each of the open flow's cards that waits on you.
func (a *app) linhasEspera() []extension.Node {
	e := a.esteira()
	var linhas []extension.Node
	for _, c := range a.esperas() {
		p := a.espera(c)
		papel := ""
		if c.Etapa < len(e.Etapas) {
			papel = e.Etapas[c.Etapa].Papel
		}
		linha := extension.Box.New(extension.BoxProps{Direction: extension.DirectionRow, Gap: 10, PaddingX: 12, PaddingY: 6, Radius: 7, Align: extension.AlignCenter, Background: "background"},
			extension.StatusDot.New(extension.ColorProps{Color: p.cor}),
			extension.HoverLink.New(extension.LinkProps{Text: c.ID, OnPress: extension.Handler(onCardOpen + c.ID)}),
			extension.Label.New(extension.LabelProps{Text: papel, Size: 12, Color: corApagada, MaxLines: 1}),
			extension.Box.New(extension.BoxProps{Grow: 1}, extension.Label.New(extension.LabelProps{Text: p.texto, Size: 12, MaxLines: 1})),
			extension.Button.New(extension.ButtonProps{Text: p.botao, Size: extension.SizeXS, Variant: p.variante, OnPress: p.acao}),
		)
		// A box takes no border color: a box in the state's color one pixel
		// bigger draws it, around the opaque row the button sits on.
		linhas = append(linhas, extension.Box.New(extension.BoxProps{Padding: 1, Radius: 8, Background: p.cor}, linha).WithKey("espera-"+c.key()))
	}
	return linhas
}

// resumo says, in the header, how many cards are running and how many wait
// on you.
func (a *app) resumo() []extension.Node {
	e := a.esteira()
	if e == nil {
		return nil
	}
	rodando := 0
	for _, c := range a.cartoes {
		if c.Projeto == e.Projeto && c.ocupada && !c.Pendente && c.Etapa < len(e.Etapas) {
			rodando++
		}
	}
	var filhos []extension.Node
	if rodando > 0 {
		filhos = append(filhos, extension.BeatingDot.New(extension.ColorProps{Color: corOcupada}),
			extension.Label.New(extension.LabelProps{Text: a.t("summary.running", i18n.Args{"count": rodando}), Size: 12, Color: corApagada}))
	}
	if n := len(a.esperas()); n > 0 {
		filhos = append(filhos, extension.StatusDot.New(extension.ColorProps{Color: corAguardando}),
			extension.Label.New(extension.LabelProps{Text: a.t("summary.waiting", i18n.Args{"count": n}), Size: 12, Color: corAguardando}))
	}
	return filhos
}
