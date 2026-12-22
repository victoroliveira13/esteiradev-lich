package main

import (
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/lichdotdev/lich/extension"
	"github.com/lichdotdev/lich/extension/i18n"
)

// A papel (role) is how a stage's sessions work: instructions the person
// writes and a memory those sessions add to, kept in the extension's data dir.
const (
	arquivoInstrucoes = "instrucoes.md"
	arquivoMemoria    = "memoria.md"

	onStageOpen                     = "stage:"
	onStageNew    extension.Handler = "stageNew"
	onStagePrompt extension.Handler = "stagePrompt"
	onStageLimit  extension.Handler = "stageLimit"
	onStageLeft   extension.Handler = "stageLeft"
	onStageRight  extension.Handler = "stageRight"
	onStageDelete extension.Handler = "stageDelete"
	onStageSave   extension.Handler = "stageSave"
	onStageClose  extension.Handler = "stageClose"
	onRoleName    extension.Handler = "roleName"
	onRolePick                      = "rolePick:"
	onRoleText    extension.Handler = "roleText"
)

// edicao is the stage dialog's draft; nova means Salvar appends the stage.
type edicao struct {
	etapa      int
	nova       bool
	prompt     string
	limite     string
	papel      string
	instrucoes string
	memoria    string
}

// casaDoPapel is the role's folder in the open flow's project: each project
// keeps its own instructions and memory for a role of the same name.
func (a *app) casaDoPapel(papel string) string {
	projeto := ""
	if e := a.esteira(); e != nil {
		projeto = e.Projeto
	}
	return a.casaDoPapelDe(projeto, papel)
}

func (a *app) casaDoPapelDe(projeto, papel string) string {
	return filepath.Join(a.dirPapeis(projeto), slug(papel))
}

func (a *app) dirPapeis(projeto string) string {
	return filepath.Join(a.dataDir, "papeis", slug(projeto))
}

// migrarPapeis gives each project without a roles folder a copy of the roles
// saved before they were per project, straight under papeis/.
func (a *app) migrarPapeis() {
	raiz := filepath.Join(a.dataDir, "papeis")
	entradas, _ := os.ReadDir(raiz)
	var antigos []string
	for _, e := range entradas {
		if _, err := os.Stat(filepath.Join(raiz, e.Name(), arquivoInstrucoes)); e.IsDir() && err == nil {
			antigos = append(antigos, e.Name())
		}
	}
	if len(antigos) == 0 {
		return
	}
	for _, e := range a.cfg.Esteiras {
		if _, err := os.Stat(a.dirPapeis(e.Projeto)); !errors.Is(err, fs.ErrNotExist) {
			continue
		}
		for _, papel := range antigos {
			if err := copiarPapel(filepath.Join(raiz, papel), filepath.Join(a.dirPapeis(e.Projeto), papel)); err != nil {
				log.Printf("papeis %s: %v", e.Projeto, err)
			}
		}
	}
}

// copiarPapeis gives projeto the roles of modelo it has not got yet.
func (a *app) copiarPapeis(modelo, projeto string) error {
	entradas, _ := os.ReadDir(a.dirPapeis(modelo))
	for _, e := range entradas {
		destino := filepath.Join(a.dirPapeis(projeto), e.Name())
		if _, err := os.Stat(destino); !e.IsDir() || !errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err := copiarPapel(filepath.Join(a.dirPapeis(modelo), e.Name()), destino); err != nil {
			return err
		}
	}
	return nil
}

func copiarPapel(de, para string) error {
	if err := os.MkdirAll(para, 0o755); err != nil {
		return err
	}
	for _, nome := range []string{arquivoInstrucoes, arquivoMemoria} {
		raw, err := os.ReadFile(filepath.Join(de, nome))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(para, nome), raw, 0o644); err != nil {
			return err
		}
	}
	return nil
}

func (a *app) lerPapel(papel string) (instrucoes, memoria string) {
	casa := a.casaDoPapel(papel)
	i, _ := os.ReadFile(filepath.Join(casa, arquivoInstrucoes))
	m, _ := os.ReadFile(filepath.Join(casa, arquivoMemoria))
	return string(i), string(m)
}

// papeis lists the open project's roles saved so far, by the name of their
// folder.
func (a *app) papeis() []string {
	projeto := ""
	if e := a.esteira(); e != nil {
		projeto = e.Projeto
	}
	entradas, _ := os.ReadDir(a.dirPapeis(projeto))
	var nomes []string
	for _, e := range entradas {
		if e.IsDir() {
			nomes = append(nomes, e.Name())
		}
	}
	sort.Strings(nomes)
	return nomes
}

// prepararPapel is the role's folder, with its memory file in place for the
// session to add to; a role with no instructions is refused.
func (a *app) prepararPapel(papel string) (string, error) {
	projeto := ""
	if e := a.esteira(); e != nil {
		projeto = e.Projeto
	}
	return a.prepararPapelDe(projeto, papel)
}

func (a *app) prepararPapelDe(projeto, papel string) (string, error) {
	casa := a.casaDoPapelDe(projeto, papel)
	instrucoes, err := os.ReadFile(filepath.Join(casa, arquivoInstrucoes))
	if err != nil || strings.TrimSpace(string(instrucoes)) == "" {
		return "", errors.New(a.t("card.noRole", i18n.Args{"role": papel}))
	}
	memoria := filepath.Join(casa, arquivoMemoria)
	if _, err := os.Stat(memoria); errors.Is(err, fs.ErrNotExist) {
		if err := os.WriteFile(memoria, nil, 0o644); err != nil {
			return "", err
		}
	}
	return casa, nil
}

// onEtapa handles the stage dialog's events; it says whether e was one.
func (a *app) onEtapa(e extension.EventData) bool {
	h := string(e.Handler)
	est := a.esteira()
	switch {
	case strings.HasPrefix(h, onStageOpen):
		i, _ := strconv.Atoi(strings.TrimPrefix(h, onStageOpen))
		if est == nil || i >= len(est.Etapas) {
			return true
		}
		et := est.Etapas[i]
		a.edicao = &edicao{etapa: i, prompt: et.Prompt, limite: strconv.Itoa(et.Limite), papel: et.Papel}
		a.edicao.instrucoes, a.edicao.memoria = a.lerPapel(et.Papel)
	case e.Handler == onStageNew:
		if est == nil {
			return true
		}
		a.edicao = &edicao{etapa: len(est.Etapas), nova: true, limite: "0"}
	case a.edicao == nil:
		return false
	case e.Handler == onStagePrompt:
		a.edicao.prompt = e.Text
	case e.Handler == onStageLimit:
		a.edicao.limite = e.Text
	case e.Handler == onRoleName:
		a.edicao.papel = e.Text
	case strings.HasPrefix(h, onRolePick):
		a.edicao.papel = strings.TrimPrefix(h, onRolePick)
		a.edicao.instrucoes, a.edicao.memoria = a.lerPapel(a.edicao.papel)
	case e.Handler == onRoleText:
		a.edicao.instrucoes = e.Text
	case e.Handler == onStageLeft, e.Handler == onStageRight:
		j := a.edicao.etapa - 1
		if e.Handler == onStageRight {
			j = a.edicao.etapa + 1
		}
		if !a.edicao.nova && j >= 0 && j < len(est.Etapas) {
			trocarEtapas(est, a.cartoes, a.edicao.etapa, j)
			a.edicao.etapa = j
			a.gravar()
		}
	case e.Handler == onStageDelete:
		if err := excluirEtapa(est, a.cartoes, a.edicao.etapa); err != nil {
			a.erro = a.t("stage.notEmpty")
			return true
		}
		a.edicao = nil
		a.gravar()
	case e.Handler == onStageSave:
		if err := a.salvarEtapa(); err != nil {
			a.erro = err.Error()
			return true
		}
		a.edicao, a.erro = nil, ""
	case e.Handler == onStageClose:
		a.edicao = nil
	default:
		return false
	}
	return true
}

// salvarEtapa writes the role's instructions under the role's name, creating
// it when new, and the stage itself into config.json.
func (a *app) salvarEtapa() error {
	ed := a.edicao
	ed.papel = strings.TrimSpace(ed.papel)
	if slug(ed.papel) == "" {
		return errors.New(a.t("role.noName"))
	}
	limite, err := strconv.Atoi(strings.TrimSpace(ed.limite))
	if err != nil || limite < 0 {
		return errors.New(a.t("stage.badLimit"))
	}
	casa := a.casaDoPapel(ed.papel)
	if err := os.MkdirAll(casa, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(casa, arquivoInstrucoes), []byte(ed.instrucoes), 0o644); err != nil {
		return err
	}
	et := etapa{Papel: ed.papel, Prompt: ed.prompt, Limite: limite}
	est := a.esteira()
	if ed.nova {
		incluirEtapa(est, a.cartoes, et)
	} else {
		// The gates are set in config.json, not in this dialog: keep them.
		et.Revisao, et.Liberar = est.Etapas[ed.etapa].Revisao, est.Etapas[ed.etapa].Liberar
		est.Etapas[ed.etapa] = et
	}
	return a.gravar()
}

// gravar saves config.json and the cards, whose stage numbers follow the
// stages around.
func (a *app) gravar() error {
	a.salvarEstado()
	raw, err := json.MarshalIndent(a.cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(a.dataDir, "config.json"), raw, 0o600)
}

// incluirEtapa appends a stage; cards that went through every stage stay done.
func incluirEtapa(e *esteira, cartoes []*cartao, et etapa) {
	fim := len(e.Etapas)
	e.Etapas = append(e.Etapas, et)
	for _, c := range cartoes {
		if c.Projeto == e.Projeto && c.Etapa == fim {
			c.Etapa++
		}
	}
}

func trocarEtapas(e *esteira, cartoes []*cartao, i, j int) {
	e.Etapas[i], e.Etapas[j] = e.Etapas[j], e.Etapas[i]
	for _, c := range cartoes {
		switch {
		case c.Projeto != e.Projeto:
		case c.Etapa == i:
			c.Etapa = j
		case c.Etapa == j:
			c.Etapa = i
		}
	}
}

var errEtapaComCards = errors.New("stage has cards")

// excluirEtapa removes a stage no card is in.
func excluirEtapa(e *esteira, cartoes []*cartao, i int) error {
	for _, c := range cartoes {
		if c.Projeto == e.Projeto && c.Etapa == i {
			return errEtapaComCards
		}
	}
	e.Etapas = append(e.Etapas[:i], e.Etapas[i+1:]...)
	for _, c := range cartoes {
		if c.Projeto == e.Projeto && c.Etapa > i {
			c.Etapa--
		}
	}
	return nil
}

func (a *app) dialogoEtapa() extension.Node {
	ed := a.edicao
	memoria := ed.memoria
	if strings.TrimSpace(memoria) == "" {
		memoria = a.t("role.noMemory")
	}
	var chips []extension.Node
	for _, p := range a.papeis() {
		chips = append(chips, extension.Chip.New(extension.ChipProps{Label: p, On: slug(ed.papel) == p, OnPress: extension.Handler(onRolePick + p)}))
	}
	campo := func(rotulo string, no extension.Node) extension.Node {
		return extension.Box.New(extension.BoxProps{Gap: 6}, extension.FormLabel.New(extension.FormLabelProps{Text: rotulo}), no)
	}
	acoes := []extension.Node{}
	titulo := a.t("stage.new")
	if !ed.nova {
		titulo = a.t("stage.title", i18n.Args{"stage": ed.papel})
		acoes = append(acoes,
			extension.Button.New(extension.ButtonProps{Text: a.t("stage.delete"), Variant: extension.VariantDestructive, OnPress: onStageDelete}),
			extension.Button.New(extension.ButtonProps{Icon: "arrow-left", Variant: extension.VariantGhost, Size: extension.SizeIcon, OnPress: onStageLeft}),
			extension.Button.New(extension.ButtonProps{Icon: "arrow-right", Variant: extension.VariantGhost, Size: extension.SizeIcon, OnPress: onStageRight}),
		)
	}
	acoes = append(acoes,
		extension.Button.New(extension.ButtonProps{Text: a.t("role.cancel"), Variant: extension.VariantGhost, OnPress: onStageClose}),
		extension.Button.New(extension.ButtonProps{Text: a.t("role.save"), OnPress: onStageSave}),
	)
	agente := extension.Box.New(extension.BoxProps{Direction: extension.DirectionRow, Gap: 12},
		extension.Box.New(extension.BoxProps{Grow: 1}, campo(a.t("role.name"), extension.Input.New(extension.InputProps{Value: ed.papel, Placeholder: a.t("role.nameHint"), OnChange: onRoleName}))),
		extension.Box.New(extension.BoxProps{Width: 180}, campo(a.t("stage.limit"), extension.Input.New(extension.InputProps{Value: ed.limite, OnChange: onStageLimit}))),
	)
	return extension.Dialog.New(extension.DialogProps{
		Open: true, Title: titulo, Description: a.t("role.description"), MaxWidth: 760, OnClose: onStageClose, Actions: acoes,
	},
		extension.Box.New(extension.BoxProps{Gap: 14},
			a.avisoErro(),
			agente,
			extension.Wrap.New(extension.WrapProps{GapX: 6, GapY: 6}, chips...),
			campo(a.t("stage.prompt"), extension.Textarea.New(extension.TextareaProps{Value: ed.prompt, Placeholder: a.t("stage.promptHint"), MaxHeight: 120, OnChange: onStagePrompt})),
			campo(a.t("role.instructions"), extension.Textarea.New(extension.TextareaProps{Value: ed.instrucoes, MaxHeight: 240, OnChange: onRoleText})),
			campo(a.t("role.memory"), extension.Box.New(extension.BoxProps{Height: 120},
				extension.Scroll.New(extension.ScrollProps{}, extension.Label.New(extension.LabelProps{Text: memoria, Size: 12, Color: corApagada})))),
		),
	)
}

func (a *app) avisoErro() extension.Node {
	if a.erro == "" {
		return extension.Box.New(extension.BoxProps{Height: 0})
	}
	return extension.Notice.New(extension.TextProps{Text: a.erro})
}
