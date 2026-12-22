package main

import (
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/lichdotdev/lich/extension"
)

// The one-screen view draws every flow at once: the nodes a flow owns are the
// ones its tab draws, with their handlers and keys marked with the flow's
// index, so an event from one opens that flow first.

var prefixoFaixa = regexp.MustCompile(`^@(\d+)/`)

func marcaFaixa(i int) string { return "@" + strconv.Itoa(i) + "/" }

// escopo marks every handler, key and drag group in n with lane i.
func escopo(n extension.Node, i int) extension.Node {
	raw, err := json.Marshal(n)
	if err != nil {
		return n
	}
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return n
	}
	marcar(v, marcaFaixa(i))
	raw, _ = json.Marshal(v)
	var m extension.Node
	if json.Unmarshal(raw, &m) != nil {
		return n
	}
	return m
}

func marcar(v any, marca string) {
	switch x := v.(type) {
	case map[string]any:
		for k, val := range x {
			if s, ok := val.(string); ok && s != "" && (k == "key" || k == "group" || len(k) > 2 && strings.HasPrefix(k, "on") && k[2] >= 'A' && k[2] <= 'Z') {
				x[k] = marca + s
				continue
			}
			marcar(val, marca)
		}
	case []any:
		for _, val := range x {
			marcar(val, marca)
		}
	}
}

// daFaixa opens the flow of the lane an event came from and gives the event
// as the tabs would have sent it.
func (a *app) daFaixa(e extension.EventData) extension.EventData {
	m := prefixoFaixa.FindStringSubmatch(string(e.Handler))
	if m == nil {
		return e
	}
	if i, err := strconv.Atoi(m[1]); err == nil && i < len(a.cfg.Esteiras) {
		a.ativa = i
	}
	e.Handler = extension.Handler(strings.TrimPrefix(string(e.Handler), m[0]))
	return e
}

// semMarca takes the lane mark off a card's key, which a drag on the one
// board reports as it drew it.
func semMarca(e extension.EventData) extension.EventData {
	e.Key = prefixoFaixa.ReplaceAllString(e.Key, "")
	for i, k := range e.Order {
		e.Order[i] = prefixoFaixa.ReplaceAllString(k, "")
	}
	return e
}

// naEsteira runs f with projeto's flow open, then puts back the one that was.
func (a *app) naEsteira(projeto string, f func()) {
	antes := a.ativa
	for i, e := range a.cfg.Esteiras {
		if e.Projeto == projeto {
			a.ativa = i
		}
	}
	f()
	a.ativa = antes
}

// emCadaEsteira runs f once per flow with it open.
func (a *app) emCadaEsteira(f func(i int)) {
	antes := a.ativa
	for i := range a.cfg.Esteiras {
		a.ativa = i
		f(i)
	}
	a.ativa = antes
}

// lateralUnica is the sidebar with every flow's demands, one section each.
func (a *app) lateralUnica() extension.Node {
	total, ocultos := 0, 0
	var secoes []extension.Node
	a.emCadaEsteira(func(i int) {
		l := a.listaLateral()
		total += l.itens
		ocultos += l.ocultos
		if !a.mostrarSecao(l) {
			return
		}
		cab := extension.Box.New(extension.BoxProps{Direction: extension.DirectionRow, Gap: 8, PaddingX: 8, PaddingY: 6, Align: extension.AlignCenter},
			extension.Label.New(extension.LabelProps{Text: a.esteira().Projeto, Weight: extension.FontSemibold, MaxLines: 1}),
			extension.Label.New(extension.LabelProps{Text: strconv.Itoa(l.itens), Size: 12, Color: corApagada}))
		topo := []extension.Node{cab}
		if len(l.opcoes) > 0 {
			topo = append(topo, extension.Box.New(extension.BoxProps{PaddingX: 4, PaddingY: 4}, a.menuDeGrupo(l.opcoes, l.ativo)))
		}
		secoes = append(secoes, escopo(extension.Box.New(extension.BoxProps{Gap: 2}, append(topo, l.nos...)...), i).WithKey("lado-"+strconv.Itoa(i)))
	})
	cabecalho := extension.Box.New(extension.BoxProps{Direction: extension.DirectionRow, Gap: 8, PaddingX: 16, Height: 48, Align: extension.AlignCenter},
		extension.Label.New(extension.LabelProps{Text: a.t("sidebar.title"), Weight: extension.FontSemibold}),
		extension.Label.New(extension.LabelProps{Text: strconv.Itoa(total), Size: 12, Color: corApagada}),
		extension.Box.New(extension.BoxProps{Grow: 1}),
		a.botaoOcultos(ocultos),
	)
	return extension.Box.New(extension.BoxProps{Width: larguraLado},
		cabecalho, extension.Separator.New(extension.NoProps{}),
		extension.Box.New(extension.BoxProps{PaddingX: 12, PaddingY: 8}, a.campoFiltro()),
		extension.Scroll.New(extension.ScrollProps{}, extension.Box.New(extension.BoxProps{PaddingX: 8, PaddingY: 4, Gap: 12}, secoes...)),
	)
}

// quadroUnico is one board for every flow: column j holds each flow's stage j,
// under their names, and the last one every flow's done cards. A card answers
// for its own flow; the pencil asks which flow's stage to edit.
func (a *app) quadroUnico() extension.Node {
	n := 0
	for _, e := range a.cfg.Esteiras {
		n = max(n, len(e.Etapas))
	}
	cards := make([][]extension.Node, n+1)
	nomes := make([][]string, n)
	editar := make([][]extension.MenuEntry, n)
	var espera []extension.Node
	a.emCadaEsteira(func(i int) {
		e := a.esteira()
		for _, l := range a.linhasEspera() {
			espera = append(espera, escopo(l, i))
		}
		for j := 0; j <= len(e.Etapas); j++ {
			col := j
			if j == len(e.Etapas) {
				col = n
			} else {
				if !slices.Contains(nomes[j], e.Etapas[j].Papel) {
					nomes[j] = append(nomes[j], e.Etapas[j].Papel)
				}
				editar[j] = append(editar[j], extension.MenuEntry{Label: e.Projeto, OnSelect: extension.Handler(marcaFaixa(i) + onStageOpen + strconv.Itoa(j))})
			}
			coluna := daColuna(a.cartoes, e.Projeto, j)
			sort.SliceStable(coluna, func(x, y int) bool { return precisaVoce(coluna[x]) && !precisaVoce(coluna[y]) })
			for _, c := range coluna {
				cards[col] = append(cards[col], escopo(a.card(c, j == len(e.Etapas)), i))
			}
		}
	})
	var cols []extension.Node
	for j := 0; j <= n; j++ {
		nome := a.t("done")
		if j < n {
			nome = strings.Join(nomes[j], " / ")
		}
		cols = append(cols, a.colunaUnica(j, nome, cards[j], editar[min(j, n-1)], j < n))
		if j < n {
			cols = append(cols, divisoria())
		}
	}
	partes := []extension.Node{a.topo(), extension.Separator.New(extension.NoProps{})}
	if len(espera) > 0 {
		partes = append(partes, a.caixaEspera(espera))
	}
	return extension.Box.New(extension.BoxProps{Grow: 1}, append(partes,
		extension.Box.New(extension.BoxProps{Direction: extension.DirectionRow, Gap: 12, Padding: 12, Grow: 1}, cols...))...)
}

func (a *app) colunaUnica(j int, nome string, cards []extension.Node, editar []extension.MenuEntry, etapa bool) extension.Node {
	icone := extension.HollowDot.New(extension.ColorProps{Color: corApagada})
	if !etapa {
		icone = extension.StatusDot.New(extension.ColorProps{Color: corConcluida})
	}
	filhos := []extension.Node{
		icone,
		extension.Box.New(extension.BoxProps{Grow: 1},
			extension.Label.New(extension.LabelProps{Text: nome, Size: 13, Weight: extension.FontSemibold, MaxLines: 1})),
		extension.Label.New(extension.LabelProps{Text: strconv.Itoa(len(cards)), Size: 12, Color: corApagada}),
	}
	if etapa && len(editar) > 0 {
		filhos = append(filhos, extension.DropdownMenu.New(extension.DropdownMenuProps{Entries: editar},
			extension.IconAction.New(extension.IconActionProps{Icon: "pencil", Label: a.t("stage.edit")})))
	}
	cabecalho := extension.Box.New(extension.BoxProps{Direction: extension.DirectionRow, Gap: 8, PaddingX: 8, Height: 32, Align: extension.AlignCenter}, filhos...)
	lista := extension.SortableList.New(extension.SortableListProps{Group: boardGroup, Gap: 8, OnMove: extension.Handler(onMove + strconv.Itoa(j)), OnReorder: extension.Handler(onReorder + strconv.Itoa(j))}, cards...).WithKey("etapa-" + strconv.Itoa(j))
	return extension.Box.New(extension.BoxProps{Grow: 1, Gap: 8, Padding: 8, Align: extension.AlignStretch},
		cabecalho, extension.Scroll.New(extension.ScrollProps{}, lista))
}

// destinoUnico is the stage of c's own flow a drop on the one board's column j
// means: past its last stage, done.
func (a *app) destinoUnico(c *cartao, j int) int {
	if e := a.esteiraDe(c.Projeto); e != nil && j >= len(e.Etapas) {
		return len(e.Etapas)
	}
	return j
}

// buscarTodas fetches every flow's slow parts, each answering in its own flow.
func (a *app) buscarTodas(ctx context.Context) {
	a.emCadaEsteira(func(int) { a.buscarLento(ctx) })
}

func (a *app) mostrarSecao(l conteudoLateral) bool {
	return !a.cfg.OcultarVazios || l.itens > 0 || l.arquivados > 0
}

// grupoEscolhido is the group picked in the sidebar: on the one screen, the
// open flow's own, since each project has its sprints.
func (a *app) grupoEscolhido() string {
	if e := a.esteira(); a.cfg.UmaTela && e != nil {
		return a.grupoDe[e.Projeto]
	}
	return a.grupo
}

func (a *app) escolherGrupo(g string) {
	e := a.esteira()
	if !a.cfg.UmaTela || e == nil {
		a.grupo = g
		return
	}
	if a.grupoDe == nil {
		a.grupoDe = map[string]string{}
	}
	a.grupoDe[e.Projeto] = g
}
