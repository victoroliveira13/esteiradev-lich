package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	_ "image/jpeg" // decodes the sizes of the card's prints
	_ "image/png"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/lichdotdev/lich/extension"
	"github.com/lichdotdev/lich/extension/i18n"
)

const (
	onCardOpen                    = "card:"
	onCardClose extension.Handler = "cardClose"
	onCardStart extension.Handler = "cardStart"
	onCardWeb   extension.Handler = "cardWeb"
	onLink      extension.Handler = "link"

	// lich refuses a message over 3 MiB, and an image travels as base64, a
	// third bigger: the card's images together stay under this.
	tetoImagens = 2 << 20
	larguraMax  = 760
)

// detalheCard is what the flow's Detalhe command prints for a demand.
type detalheCard struct {
	Titulo      string                                `json:"titulo"`
	Descricao   string                                `json:"descricao"`
	URL         string                                `json:"url"`
	Campos      []struct{ Nome, Valor string }        `json:"campos"`
	Comentarios []struct{ Autor, Data, Texto string } `json:"comentarios"`
	Anexos      []anexo                               `json:"anexos"`
}

type anexo struct {
	Nome   string `json:"nome"`
	URL    string `json:"url"`
	Imagem string `json:"imagem"`
}

type figura struct {
	dados         []byte
	largura, alto float64
}

// visao is the card screen open in place of the board. With revisao it is
// instead the review of a draft a stage left for the person to approve.
type visao struct {
	id         string
	carregando bool
	erro       string
	card       *detalheCard
	figuras    map[string]figura
	revisao    *cartao
	ajustando  bool
	ajuste     string
}

// lerFiguras reads the images named, up to what one render can carry.
func lerFiguras(caminhos map[string]string) map[string]figura {
	nomes := make([]string, 0, len(caminhos))
	for n := range caminhos {
		nomes = append(nomes, n)
	}
	sort.Strings(nomes)
	figuras := map[string]figura{}
	total := 0
	for _, nome := range nomes {
		dados, err := os.ReadFile(caminhos[nome])
		if err != nil || total+len(dados) > tetoImagens {
			continue
		}
		cfg, _, err := image.DecodeConfig(bytes.NewReader(dados))
		if err != nil || cfg.Width == 0 {
			continue
		}
		largura := float64(min(cfg.Width, larguraMax))
		figuras[nome] = figura{dados: dados, largura: largura, alto: largura * float64(cfg.Height) / float64(cfg.Width)}
		total += len(dados)
	}
	return figuras
}

// abrirCard shows the card's screen at once and fills it when the Detalhe
// command answers, off the loop that reads lich's messages.
func (a *app) abrirCard(ctx context.Context, id string) {
	e := a.esteira()
	if e == nil {
		return
	}
	v := &visao{id: id, carregando: true}
	a.aberto = v
	if e.Detalhe == "" {
		v.carregando, v.erro = false, a.t("cardView.noCommand")
		return
	}
	cache := filepath.Join(a.dataDir, "cache")
	cmd := comando(ctx, a.ambiente(e), e.Detalhe+" "+shellQuote(id)+" "+shellQuote(cache))
	go func() {
		card, figuras, err := carregarCard(cmd)
		a.prontos <- func() {
			v.carregando, v.card, v.figuras = false, card, figuras
			if err != nil {
				v.erro = err.Error()
			}
		}
	}()
}

func carregarCard(cmd *exec.Cmd) (*detalheCard, map[string]figura, error) {
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, nil, err
	}
	var card detalheCard
	if err := json.Unmarshal(out, &card); err != nil {
		return nil, nil, err
	}
	caminhos := map[string]string{}
	for _, an := range card.Anexos {
		if an.Imagem != "" {
			caminhos[an.Nome] = an.Imagem
		}
	}
	figuras := lerFiguras(caminhos)
	return &card, figuras, nil
}

// onCard handles the card screen's events; it says whether e was one.
func (a *app) onCard(ctx context.Context, e extension.EventData) bool {
	h := string(e.Handler)
	switch {
	case strings.HasPrefix(h, onCardOpen):
		a.abrirCard(ctx, strings.TrimPrefix(h, onCardOpen))
	case a.aberto == nil:
		return false
	case e.Handler == onCardClose:
		a.aberto = nil
	case e.Handler == onCardStart:
		a.iniciar(ctx, a.aberto.id)
		a.aberto = nil
	case e.Handler == onCardWeb:
		if a.aberto.card != nil {
			a.send(extension.OpenExternal.New(extension.OpenExternalData{URL: a.aberto.card.URL}))
		}
	case e.Handler == onLink:
		if u, err := url.Parse(e.Text); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
			a.send(extension.OpenExternal.New(extension.OpenExternalData{URL: e.Text}))
		}
	default:
		return false
	}
	return true
}

// refImagem is a Markdown image, with YouTrack's {width=…} after it.
var refImagem = regexp.MustCompile(`!\[[^\]]*\]\(([^)\s]+)[^)]*\)(\{[^}]*\})?`)

// conteudo is Markdown with its images drawn where they are referenced; it
// marks in usadas the attachments it drew.
func (v *visao) conteudo(texto string, usadas map[string]bool) []extension.Node {
	var nos []extension.Node
	markdown := func(s string) {
		if strings.TrimSpace(s) != "" {
			nos = append(nos, extension.Markdown.New(extension.MarkdownProps{Text: s, OnOpen: onLink}))
		}
	}
	resto := 0
	for _, m := range refImagem.FindAllStringSubmatchIndex(texto, -1) {
		nome, _ := url.PathUnescape(texto[m[2]:m[3]])
		f, ok := v.figuras[nome]
		if !ok {
			continue
		}
		markdown(texto[resto:m[0]])
		nos = append(nos, extension.Image.New(extension.ImageProps{Data: f.dados, Width: f.largura, Height: f.alto, Fit: extension.ImageContain}))
		usadas[nome] = true
		resto = m[1]
	}
	markdown(texto[resto:])
	return nos
}

func (a *app) telaCard() extension.Node {
	v := a.aberto
	titulo := v.id
	if v.card != nil {
		titulo = v.card.Titulo
	}
	e := a.esteira()
	acoes := []extension.Node{}
	if e != nil && v.revisao == nil && a.cartao(e.Projeto+"|"+v.id) == nil {
		acoes = append(acoes, extension.Button.New(extension.ButtonProps{Text: a.t("sidebar.start"), Icon: "play", Size: extension.SizeSM, OnPress: onCardStart}))
	}
	if v.revisao != nil {
		acoes = a.acoesRevisao(v)
	} else if v.card != nil && v.card.URL != "" {
		origem := a.t("cardView.browser")
		if e != nil && e.Origem != "" {
			origem = e.Origem
		}
		acoes = append(acoes, extension.Button.New(extension.ButtonProps{Text: a.t("cardView.web", i18n.Args{"source": origem}), Icon: "external-link", Variant: extension.VariantOutline, Size: extension.SizeSM, OnPress: onCardWeb}))
	}
	topo := extension.Box.New(extension.BoxProps{Direction: extension.DirectionRow, Gap: 10, PaddingX: 16, Height: 48, Align: extension.AlignCenter},
		append([]extension.Node{
			extension.IconAction.New(extension.IconActionProps{Icon: "arrow-left", Label: a.t("cardView.back"), OnPress: onCardClose}),
			extension.Label.New(extension.LabelProps{Text: v.id, Mono: true, Size: 12, Color: corApagada}),
			extension.Box.New(extension.BoxProps{Grow: 1},
				// One line keeps the header's height; the whole title shows on hover.
				extension.Tooltip.New(extension.TooltipProps{Text: titulo, Side: extension.SideBottom},
					extension.Label.New(extension.LabelProps{Text: titulo, Weight: extension.FontSemibold, MaxLines: 1}))),
		}, acoes...)...)

	var corpo []extension.Node
	switch {
	case v.carregando:
		corpo = append(corpo, extension.SpinnerLine.New(extension.TextProps{Text: a.t("cardView.loading")}))
	case v.erro != "":
		corpo = append(corpo, extension.Notice.New(extension.TextProps{Text: v.erro}))
	default:
		if v.revisao != nil && v.ajustando {
			corpo = append(corpo, a.pedidoAjuste(v))
		}
		corpo = append(corpo, a.corpoCard(v)...)
	}
	conteudo := extension.Box.New(extension.BoxProps{Gap: 16, PaddingX: 24, PaddingY: 16}, corpo...)
	return extension.Box.New(extension.BoxProps{Grow: 1},
		topo, extension.Separator.New(extension.NoProps{}), extension.Scroll.New(extension.ScrollProps{}, conteudo))
}

func (a *app) corpoCard(v *visao) []extension.Node {
	c := v.card
	usadas := map[string]bool{}
	var campos []extension.Node
	for _, f := range c.Campos {
		campos = append(campos, extension.Box.New(extension.BoxProps{Direction: extension.DirectionRow, Gap: 4, PaddingX: 8, PaddingY: 3, Radius: 6, Background: "muted"},
			extension.Label.New(extension.LabelProps{Text: f.Nome, Size: 11, Color: corApagada}),
			extension.Label.New(extension.LabelProps{Text: f.Valor, Size: 11})))
	}
	nos := []extension.Node{extension.Wrap.New(extension.WrapProps{GapX: 6, GapY: 6}, campos...)}
	nos = append(nos, v.conteudo(c.Descricao, usadas)...)
	if len(c.Comentarios) > 0 {
		nos = append(nos, extension.SectionHeading.New(extension.SectionHeadingProps{Text: a.t("cardView.comments", i18n.Args{"count": len(c.Comentarios)})}))
		for _, cm := range c.Comentarios {
			nos = append(nos, extension.Label.New(extension.LabelProps{Text: fmt.Sprintf("%s · %s", cm.Autor, cm.Data), Size: 12, Color: corApagada}))
			nos = append(nos, v.conteudo(cm.Texto, usadas)...)
			nos = append(nos, extension.Separator.New(extension.NoProps{}))
		}
	}
	var soltas []extension.Node
	for _, an := range c.Anexos {
		if usadas[an.Nome] {
			continue
		}
		if f, ok := v.figuras[an.Nome]; ok {
			soltas = append(soltas, extension.Image.New(extension.ImageProps{Data: f.dados, Width: f.largura, Height: f.alto, Fit: extension.ImageContain}))
		}
		soltas = append(soltas, extension.Markdown.New(extension.MarkdownProps{Text: fmt.Sprintf("[%s](%s)", an.Nome, an.URL), OnOpen: onLink}))
	}
	if len(soltas) > 0 {
		nos = append(nos, extension.SectionHeading.New(extension.SectionHeadingProps{Text: a.t("cardView.attachments")}))
		nos = append(nos, soltas...)
	}
	return nos
}
