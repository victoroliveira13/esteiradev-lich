// Command esteira is a lich extension that orchestrates demands through a
// project's stages: each demand gets one session in its own worktree, and the
// board sends that session each stage's prompt in turn.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lichdotdev/lich/extension"
	"github.com/lichdotdev/lich/extension/i18n"
)

const (
	surfaceID                              = "main"
	onRefresh            extension.Handler = "refresh"
	onStart                                = "start:"
	onMove                                 = "move:"
	onReorder                              = "reorder:"
	onRelease                              = "release:"
	onFocus                                = "focus:"
	onRedo                                 = "redo:"
	onArchive                              = "archive:"
	onShelve                               = "shelve:"
	onUnshelve                             = "unshelve:"
	onTakenRemove        extension.Handler = "takenRemove"
	onTakenClose         extension.Handler = "takenClose"
	onProject                              = "project:"
	onFilter             extension.Handler = "filter"
	onGroup                                = "group:"
	onHide                                 = "hide:"
	onUnhide                               = "unhide:"
	onHideGroup                            = "hideGroup:"
	onShowGroup                            = "showGroup:"
	onToggleHiddenGroups extension.Handler = "toggleHiddenGroups"
	onToggleEpic                           = "toggleEpic:"
	onShowHidden         extension.Handler = "showHidden"
	todosGrupos                            = "*"
	boardGroup                             = "esteira"
	// statusFile is where a session writes how its stage ended, at the
	// worktree's root: "concluido" moves the card on, any other line is why
	// it stopped on the person.
	statusFile = ".esteira"
	concluido  = "concluido"
)

type etapa struct {
	Prompt string `json:"prompt"`
	// Papel names the role a stage's sessions work by; each card gets a
	// session of its own in its worktree.
	Papel string `json:"papel"`
	// Limite caps the cards a stage runs at once; 0 means no cap.
	Limite int `json:"limite"`
	// Revisao makes the stage finish only after the person approved its draft
	// on the board: a "concluido" without that approval is refused.
	Revisao bool `json:"revisao,omitempty"`
	// Liberar makes the stage start only when the person releases the card on
	// the board, for a stage that acts outside the machine (commit, push, PR).
	Liberar bool `json:"liberar,omitempty"`
}

// esteira is one project's flow, as the person writes it in config.json.
type esteira struct {
	Projeto string `json:"projeto"`
	Fonte   string `json:"fonte"`
	// Encerrados is a command that gets the board's card ids as arguments and
	// prints, one per line, those done at the source.
	Encerrados string `json:"encerrados"`
	// Bloqueados is a command like Encerrados that prints the ids blocked at
	// the source, by the QA say: a concluded card blocked waits on the person.
	Bloqueados string `json:"bloqueados,omitempty"`
	// Respostas is a command that gets id@ms arguments, each a card archived
	// on a question published at the source at that time, and prints, one
	// per line, those someone else commented on since.
	Respostas string `json:"respostas"`
	// Detalhe is a command that gets a card id and a cache folder and prints
	// the card for its screen (see detalheCard), images saved in the cache.
	Detalhe string `json:"detalhe"`
	// Origem names the source on the card screen's button, "YouTrack" say.
	Origem string `json:"origem"`
	// TratarRevisao names the role that gets the pull request's open review
	// threads when the person sends them from the card.
	TratarRevisao string `json:"tratarRevisao"`
	// GhUsuario is the GitHub account gh calls run as, for a machine with
	// more than one logged in.
	GhUsuario string `json:"ghUsuario"`
	// Grupos is a command that prints [{"nome","periodo"}], the groups the
	// sidebar offers in its own order; without it, the demands' groups.
	Grupos   string  `json:"grupos"`
	Worktree string  `json:"worktree"`
	Etapas   []etapa `json:"etapas"`
	// IniciarDestaque starts the source's highlighted demands, the bugs in the
	// YouTrack source, as they arrive, without the person's click.
	IniciarDestaque bool `json:"iniciarDestaque,omitempty"`
	// Base is the remote branch a card's new worktree starts from, fetched
	// first; without it, lich starts it from the project's checked out branch.
	Base string `json:"base,omitempty"`
	// Remoto is the remote Base is fetched from; without it, origin.
	Remoto string `json:"remoto,omitempty"`
	// NomeGrupo and NomeDestaque are what the sidebar calls a group and the
	// highlighted demands, "sprint" and "Bugs" say; without them, neutral words.
	NomeGrupo    string `json:"nomeGrupo,omitempty"`
	NomeDestaque string `json:"nomeDestaque,omitempty"`
	// YouTrack is set when the settings screen wrote the commands above
	// from a YouTrack project; it keeps what to write them from again.
	YouTrack *youtrack `json:"youtrack,omitempty"`
}

func (e *esteira) remoto() string {
	if e.Remoto != "" {
		return e.Remoto
	}
	return "origin"
}

type config struct {
	Esteiras []esteira `json:"esteiras"`
	// UmaTela draws every flow on one screen, a lane each, instead of a tab
	// each.
	UmaTela bool `json:"umaTela,omitempty"`
	// OcultarVazios leaves out of the one screen's sidebar a project with no
	// demand to start and none archived.
	OcultarVazios bool `json:"ocultarVazios,omitempty"`
}

type item struct {
	ID     string `json:"id"`
	Titulo string `json:"titulo"`
	// Grupo is what the sidebar filters by, the sprint in the YouTrack source.
	Grupo string `json:"grupo"`
	// Destaque puts the demand at the top of the sidebar in every group: the
	// bugs, in the YouTrack source.
	Destaque bool `json:"destaque"`
	// Pai is the demand's epic, which the sidebar gathers its children under.
	Pai *pai `json:"pai,omitempty"`
}

type pai struct {
	ID     string `json:"id"`
	Titulo string `json:"titulo"`
}

// grupo is one choice of the sidebar's group menu.
type grupo struct {
	Nome    string `json:"nome"`
	Periodo string `json:"periodo"`
}

// cartao is a started demand. Etapa == len(Etapas) means it went through all.
type cartao struct {
	Projeto string `json:"projeto"`
	ID      string `json:"id"`
	Titulo  string `json:"titulo"`
	// Perguntado is when the stage archived the card on a question it
	// published at the source; Respondido, that someone answered it since.
	Perguntado time.Time `json:"perguntado,omitzero"`
	Respondido bool      `json:"respondido,omitempty"`
	// Grupo is the demand's group when it started, for the sidebar's filter
	// once the source stops listing it.
	Grupo string `json:"grupo,omitempty"`
	// Destaque is a bug: it goes ahead of the queue in every stage.
	Destaque bool `json:"destaque,omitempty"`
	Etapa    int  `json:"etapa"`
	// Revisao is the draft the stage left for the person to approve, set
	// while the card waits on that.
	Revisao string `json:"revisao,omitempty"`
	// Volta is the stage, plus one, the card goes back to once an earlier
	// stage fixes what that one found; the card keeps its place there
	// meanwhile, so the queue behind it waits. 0 for none.
	Volta int `json:"volta,omitempty"`
	// Ajuste is what the later stage asked the earlier one to fix.
	Ajuste string `json:"ajuste,omitempty"`
	// Sessoes is the card's session in each stage, so a stage it comes back
	// to goes on in the same conversation.
	Sessoes map[int]string `json:"sessoes,omitempty"`
	// Pedido, when set, is what the next stage's session gets in place of the
	// stage's usual prompt: the review threads of the pull request.
	Pedido string `json:"pedido,omitempty"`
	// Aprovado and Liberado are the person's clicks on the board for the
	// stage the card is in; entering a stage clears them.
	Aprovado bool `json:"aprovado,omitempty"`
	Liberado bool `json:"liberado,omitempty"`
	// ExecutorID is the session running the card's current stage.
	ExecutorID string    `json:"executorId"`
	Path       string    `json:"path"`
	Pendente   bool      `json:"pendente"`
	Aguardando bool      `json:"aguardando"`
	Motivo     string    `json:"motivo"`
	Entrada    time.Time `json:"entrada"`

	ocupada bool
	viva    bool
	// abrindo is set while lich opens the stage's session, off the message
	// loop: the board keeps answering meanwhile.
	abrindo bool
	// parado is a session that stopped without writing why: by the stage's
	// contract it is not on the person, so it waits on background work.
	parado  bool
	detalhe string
	diff    extension.GitStatusResult
	pr      *extension.PullRequest
	threads []threadPR
	// bloqueado says the source blocked the concluded card.
	bloqueado bool
}

func (c *cartao) key() string { return c.Projeto + "|" + c.ID }

type app struct {
	conn    *extension.Conn
	cat     *i18n.Bundle
	lang    *i18n.Language
	dataDir string

	cfg     config
	ativa   int
	cartoes []*cartao
	// arquivados are the cards taken off the board with their stage,
	// sessions and worktree kept, to pick up again later.
	arquivados []*cartao
	// tomado is the archived card the source stopped listing when the person
	// tried to bring it back: someone took it or it left the queue.
	tomado *cartao
	// filas is each flow's last answer from its source, by project: a fetch
	// for one tab can land after the person opened another. fila and grupos
	// are a queue saved before that, which names no flow.
	filas  map[string]filaDaFonte
	fila   []item
	grupos []grupo
	// ocultos are the demands the person took off the sidebar, by projeto|id.
	ocultos          map[string]bool
	verOcultos       bool
	verGruposOcultos bool
	// epicosFechados are the epics folded in the sidebar, by id.
	epicosFechados map[string]bool
	filtro         string
	grupo          string
	// grupoDe is each project's group on the one screen.
	grupoDe map[string]string
	erro    string
	edicao  *edicao
	fluxo   *rascunhoFluxo
	depara  *dePara
	// selFiltro and selEpoca serve the settings' long pickers: the filter
	// typed, and a count that gives a picked panel a new key, so it shuts.
	selFiltro string
	selEpoca  int
	// carregou is set once config.json was read, so the first frame says
	// loading instead of "no flow".
	carregou bool
	aberto   *visao
	// prontos carries work finished off the message loop back onto it.
	prontos chan func()
}

func main() {
	// lich starts an extension in its own directory, where locales/ is.
	cat, err := i18n.OpenDir(".")
	if err != nil {
		log.Fatal(err)
	}
	a := &app{
		conn:    extension.NewConn(os.Stdin, os.Stdout),
		cat:     cat,
		lang:    i18n.FromEnv(),
		dataDir: os.Getenv(extension.DataDirEnv),
	}
	a.carregarEstado()
	a.carregarFila()
	a.carregarOcultos()
	a.carregarArquivados()
	ctx := context.Background()
	if err := a.conn.Subscribe(ctx, extension.SessionStatus.Name); err != nil {
		log.Printf("subscribe: %v", err)
	}

	// The loop ends when lich closes stdin, which is how it stops an extension.
	a.prontos = make(chan func())
	mensagens := a.conn.Messages()
	for {
		var msg extension.Message
		select {
		case pronto := <-a.prontos:
			pronto()
			a.render()
			continue
		case m, ok := <-mensagens:
			if !ok {
				return
			}
			msg = m
		}
		switch d := msg.Data.(type) {
		case extension.SurfaceData:
			a.lang.Set(d.Language)
			if msg.Kind == extension.SurfaceOpened.Name {
				a.atualizar(ctx)
				a.salvarEstado()
				a.render()
			}
		case extension.LanguageData:
			a.lang.Set(d.Tag)
			a.render()
		case extension.EventData:
			a.onEvent(ctx, d)
			a.salvarEstado()
			a.render()
		case extension.LichEventData:
			if st, err := extension.SessionStatus.Decode(d); err == nil && a.onStatus(ctx, st) {
				a.salvarEstado()
				a.render()
			}
		}
	}
}

func (a *app) t(key string, args ...i18n.Args) string {
	return a.cat.In(a.lang.Tag(), "board."+key, args...)
}

// nomeGrupo is what the sidebar calls a group.
func (a *app) nomeGrupo() string {
	if e := a.esteira(); e != nil && e.NomeGrupo != "" {
		return e.NomeGrupo
	}
	return a.t("sidebar.group")
}

// nomeDestaque heads the highlighted demands in the sidebar.
func (a *app) nomeDestaque() string {
	if e := a.esteira(); e != nil && e.NomeDestaque != "" {
		return e.NomeDestaque
	}
	return a.t("sidebar.highlights")
}

func (a *app) send(msg extension.Message) {
	if err := a.conn.Send(msg); err != nil {
		log.Printf("send: %v", err)
	}
}

func (a *app) esteira() *esteira {
	if a.ativa < len(a.cfg.Esteiras) {
		return &a.cfg.Esteiras[a.ativa]
	}
	return nil
}

func (a *app) esteiraDe(projeto string) *esteira {
	for i := range a.cfg.Esteiras {
		if a.cfg.Esteiras[i].Projeto == projeto {
			return &a.cfg.Esteiras[i]
		}
	}
	return nil
}

func (a *app) onEvent(ctx context.Context, e extension.EventData) {
	e = a.daFaixa(e)
	if a.cfg.UmaTela {
		e = semMarca(e)
	}
	if a.onRevisao(ctx, e) || a.onCard(ctx, e) || a.onEtapa(e) || a.onFluxo(ctx, e) || a.onDePara(ctx, e) {
		return
	}
	h := string(e.Handler)
	switch {
	case e.Handler == onRefresh:
		a.atualizar(ctx)
	case e.Handler == onCloseDone:
		if a.cfg.UmaTela {
			a.emCadaEsteira(func(int) { a.encerrarConcluidos(ctx) })
		} else {
			a.encerrarConcluidos(ctx)
		}
		a.atualizar(ctx)
	case e.Handler == onFilter:
		a.filtro = e.Text
	case e.Handler == onShowHidden:
		a.verOcultos = !a.verOcultos
	case strings.HasPrefix(h, onHide):
		a.ocultar(strings.TrimPrefix(h, onHide), true)
	case strings.HasPrefix(h, onUnhide):
		a.ocultar(strings.TrimPrefix(h, onUnhide), false)
	case strings.HasPrefix(h, onHideGroup):
		if est := a.esteira(); est != nil {
			a.marcarOculto(chaveGrupo(est.Projeto, strings.TrimPrefix(h, onHideGroup)), true)
		}
	case strings.HasPrefix(h, onToggleEpic):
		id := strings.TrimPrefix(h, onToggleEpic)
		if a.epicosFechados == nil {
			a.epicosFechados = map[string]bool{}
		}
		a.epicosFechados[id] = !a.epicosFechados[id]
	case e.Handler == onToggleHiddenGroups:
		a.verGruposOcultos = !a.verGruposOcultos
	case strings.HasPrefix(h, onShowGroup):
		if est := a.esteira(); est != nil {
			a.marcarOculto(chaveGrupo(est.Projeto, strings.TrimPrefix(h, onShowGroup)), false)
		}
	case strings.HasPrefix(h, onGroup):
		a.escolherGrupo(strings.TrimPrefix(h, onGroup))
	case strings.HasPrefix(h, onProject):
		a.ativa, _ = strconv.Atoi(strings.TrimPrefix(h, onProject))
		a.atualizar(ctx)
	case strings.HasPrefix(h, onStart):
		a.iniciar(ctx, strings.TrimPrefix(h, onStart))
	case strings.HasPrefix(h, onMove):
		destino, _ := strconv.Atoi(strings.TrimPrefix(h, onMove))
		if c := a.cartao(e.Key); c != nil {
			if a.cfg.UmaTela {
				destino = a.destinoUnico(c, destino)
			}
			a.mover(ctx, c, destino)
			// Dropped at a place in the column's queue: it waits there.
			if c.Pendente {
				var ordem []string
				for _, x := range daColuna(a.cartoes, c.Projeto, destino) {
					if x != c {
						ordem = append(ordem, x.key())
					}
				}
				at := min(max(e.Index, 0), len(ordem))
				ordem = append(ordem[:at], append([]string{c.key()}, ordem[at:]...)...)
				reordenar(a.cartoes, ordem)
			}
		}
	case strings.HasPrefix(h, onHandleBlocked):
		if c := a.cartao(strings.TrimPrefix(h, onHandleBlocked)); c != nil {
			a.tratarBloqueio(ctx, c)
			if c.ExecutorID != "" && !c.Pendente {
				a.focar(ctx, c)
			}
		}
	case strings.HasPrefix(h, onReviewPR):
		if c := a.cartao(strings.TrimPrefix(h, onReviewPR)); c != nil {
			a.tratarRevisao(ctx, c)
			if c.ExecutorID != "" && !c.Pendente {
				a.focar(ctx, c)
			}
		}
	case strings.HasPrefix(h, onRelease):
		if c := a.cartao(strings.TrimPrefix(h, onRelease)); c != nil && c.Pendente {
			c.Liberado, c.Aguardando, c.Motivo = true, false, ""
			a.liberar(ctx, c.Projeto, c.Etapa)
		}
	case strings.HasPrefix(h, onReorder):
		reordenar(a.cartoes, e.Order)
	case strings.HasPrefix(h, onRedo):
		if c := a.cartao(strings.TrimPrefix(h, onRedo)); c != nil {
			if e := a.esteiraDe(c.Projeto); !c.viva && e != nil && c.Etapa < len(e.Etapas) {
				a.despachar(ctx, c, e)
			}
		}
	case strings.HasPrefix(h, onFocus):
		if c := a.cartao(strings.TrimPrefix(h, onFocus)); c != nil {
			a.focar(ctx, c)
		}
	case strings.HasPrefix(h, onArchive):
		c := a.cartao(strings.TrimPrefix(h, onArchive))
		if c == nil {
			break
		}
		sessoes, err := a.conn.Sessions(ctx)
		if err != nil {
			a.erro = err.Error()
			break
		}
		if motivo := a.apagarWorktree(ctx, c, sessoes); motivo != "" {
			c.Aguardando, c.Motivo = true, motivo
			break
		}
		a.marcarTirado(c.Projeto + "|" + c.ID)
		a.remover(ctx, c)
	case strings.HasPrefix(h, onShelve):
		if c := a.cartao(strings.TrimPrefix(h, onShelve)); c != nil {
			sessoes, err := a.conn.Sessions(ctx)
			if err != nil {
				a.erro = err.Error()
				break
			}
			a.arquivar(ctx, c, sessoes)
		}
	case strings.HasPrefix(h, onUnshelve):
		a.voltarArquivado(ctx, strings.TrimPrefix(h, onUnshelve))
	case e.Handler == onTakenClose:
		a.tomado = nil
	case e.Handler == onTakenRemove:
		a.descartarTomado(ctx)
	}
}

// arquivar takes the card off the board into the sidebar's archived ones,
// keeping its stage and worktree for when the person picks it up again. Its
// sessions close with the checkout kept, which parks them in lich: a session
// opened on that branch again goes on with the conversation.
func (a *app) arquivar(ctx context.Context, c *cartao, sessoes []extension.Session) {
	if _, motivo := fecharSessoes(ctx, c, sessoes, "keep"); motivo != "" {
		a.erro = fmt.Sprintf("%s: %s", c.ID, motivo)
	}
	a.remover(ctx, c)
	a.arquivados = append(a.arquivados, c)
	a.salvarArquivados()
}

// voltarArquivado asks the source again before an archived card goes back on
// the board: one it no longer lists was taken by someone or left the queue,
// and the person decides about its worktree instead.
func (a *app) voltarArquivado(ctx context.Context, key string) {
	var c *cartao
	for _, x := range a.arquivados {
		if x.key() == key {
			c = x
		}
	}
	if c == nil {
		return
	}
	e := a.esteiraDe(c.Projeto)
	if e == nil {
		return
	}
	cmd := comando(ctx, a.ambiente(e), e.Fonte)
	go func() {
		fila, err := rodarJSON[item](cmd)
		a.prontos <- func() {
			if err != nil {
				a.erro = fmt.Sprintf("%s: %v", e.Projeto, err)
				return
			}
			for _, it := range fila {
				if it.ID == c.ID {
					a.desarquivar(ctx, key)
					a.salvarEstado()
					return
				}
			}
			a.tomado = c
		}
	}()
}

// descartarTomado deletes the taken card's worktree and drops it from the
// archived ones, unless that would lose work.
func (a *app) descartarTomado(ctx context.Context) {
	c := a.tomado
	if c == nil {
		return
	}
	sessoes, err := a.conn.Sessions(ctx)
	if err != nil {
		a.erro = err.Error()
		return
	}
	if motivo := a.apagarWorktree(ctx, c, sessoes); motivo != "" {
		a.erro = fmt.Sprintf("%s: %s", c.ID, motivo)
		return
	}
	for i, x := range a.arquivados {
		if x == c {
			a.arquivados = append(a.arquivados[:i], a.arquivados[i+1:]...)
			break
		}
	}
	a.salvarArquivados()
	a.tomado = nil
}

// desarquivar puts an archived card back on the board in the stage it left,
// where it goes on in that stage's session or waits its turn.
func (a *app) desarquivar(ctx context.Context, key string) {
	for i, c := range a.arquivados {
		if c.key() == key {
			a.arquivados = append(a.arquivados[:i], a.arquivados[i+1:]...)
			a.salvarArquivados()
			if c.Respondido {
				c.Pedido = a.t("answered", i18n.Args{"id": c.ID, "source": a.esteiraDe(c.Projeto).Origem, "done": concluido, "file": statusFile})
			}
			c.Perguntado, c.Respondido = time.Time{}, false
			a.cartoes = append(a.cartoes, c)
			a.entrar(ctx, c, c.Etapa)
			return
		}
	}
}

func (a *app) arquivado(key string) bool {
	for _, c := range a.arquivados {
		if c.key() == key {
			return true
		}
	}
	return false
}

func (a *app) carregarArquivados() {
	raw, err := os.ReadFile(filepath.Join(a.dataDir, "arquivados.json"))
	if err == nil {
		err = json.Unmarshal(raw, &a.arquivados)
	}
	if err != nil && !os.IsNotExist(err) {
		log.Printf("arquivados: %v", err)
	}
}

func (a *app) salvarArquivados() {
	raw, _ := json.MarshalIndent(a.arquivados, "", "  ")
	if err := os.WriteFile(filepath.Join(a.dataDir, "arquivados.json"), raw, 0o600); err != nil {
		log.Printf("arquivados: %v", err)
	}
}

func (a *app) cartao(key string) *cartao {
	for _, c := range a.cartoes {
		if c.key() == key {
			return c
		}
	}
	return nil
}

func (a *app) cartaoDaSessao(id string) *cartao {
	for _, c := range a.cartoes {
		if c.ExecutorID == id && !c.Pendente {
			return c
		}
	}
	return nil
}

// atualizar rereads the config, the active flow's source, each card's session
// and its checkout's diff.
func (a *app) atualizar(ctx context.Context) {
	a.erro = ""
	raw, err := os.ReadFile(filepath.Join(a.dataDir, "config.json"))
	a.carregou = true
	if errors.Is(err, fs.ErrNotExist) {
		// A fresh install: the board offers the settings screen instead.
		return
	}
	if err == nil {
		err = json.Unmarshal(raw, &a.cfg)
	}
	if err != nil {
		a.erro = a.t("noConfig", i18n.Args{"path": filepath.Join(a.dataDir, "config.json"), "error": err.Error()})
		return
	}
	a.migrarPapeis()
	sessoes, err := a.conn.Sessions(ctx)
	if err != nil {
		a.erro = err.Error()
	}
	vivas := map[string]extension.Session{}
	for _, s := range sessoes {
		vivas[s.ID] = s
	}
	a.cartoes = semWorktreeApagada(a.cartoes)
	a.arquivados = semWorktreeApagada(a.arquivados)
	for _, c := range a.cartoes {
		s, ok := vivas[c.ExecutorID]
		c.viva = ok || c.abrindo
		c.ocupada = ok && s.State == "busy" && !c.Pendente
		if sub := subagenteOcupado(sessoes, c); ok && !c.ocupada && !c.Pendente && sub != nil {
			c.ocupada, c.Aguardando, c.Motivo = true, false, ""
			c.detalhe = a.t("card.subagent", i18n.Args{"label": sub.Label})
		}
		// A card waiting in a stage still points at the last stage's session:
		// renaming that one after the new stage would pass it off as it.
		if ok && !c.Pendente && s.Label != a.nomeDaSessao(c) {
			a.nomear(ctx, c)
		}
		c.detalhe = s.Detail
		if c.Path != "" {
			c.diff, _ = a.conn.GitStatus(ctx, c.Path)
		}
		// A stage that ended while the extension was down or restarting sent
		// its "done" to no one: the card would sit there starting forever.
		if ok && s.State == "done" && !c.Pendente && !c.Aguardando && !c.ocupada && !c.parado {
			a.onStatus(ctx, extension.SessionStatusData{ID: s.ID, State: s.State, Detail: s.Detail})
		}
	}
	if a.cfg.UmaTela {
		a.buscarTodas(ctx)
	} else {
		a.buscarLento(ctx)
	}
	// A bot that was missing or busy before may be free now.
	if e := a.esteira(); e != nil {
		for i := range e.Etapas {
			a.liberar(ctx, e.Projeto, i)
		}
	}
}

func rodarJSON[T any](cmd *exec.Cmd) ([]T, error) {
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	var lista []T
	return lista, json.Unmarshal(out, &lista)
}

func (a *app) iniciar(ctx context.Context, id string) {
	e := a.esteira()
	if e == nil || a.cartao(e.Projeto+"|"+id) != nil {
		return
	}
	// The card screen starts an archived card too: it comes back with its
	// stage and worktree, not as a second card.
	if a.arquivado(e.Projeto + "|" + id) {
		a.voltarArquivado(ctx, e.Projeto+"|"+id)
		return
	}
	c := &cartao{Projeto: e.Projeto, ID: id}
	for _, it := range herdarGrupo(a.filaAtual()) {
		if it.ID == id {
			c.Titulo, c.Destaque, c.Grupo = it.Titulo, it.Destaque, it.Grupo
		}
	}
	a.cartoes = append(a.cartoes, c)
	a.entrar(ctx, c, 0)
}

// destaquesLivres is the highlighted demands to start on their own: none on
// the board, archived, hidden or once taken off the board, in a group the
// person didn't hide.
func (a *app) destaquesLivres() []string {
	e := a.esteira()
	if e == nil || !e.IniciarDestaque {
		return nil
	}
	var ids []string
	for _, it := range herdarGrupo(a.filaAtual()) {
		key := e.Projeto + "|" + it.ID
		if it.Destaque && !a.ocultos["tirado:"+key] && a.cartao(key) == nil && !a.arquivado(key) && !a.demandaOculta(e.Projeto, it) && !a.grupoOculto(it.Grupo) {
			ids = append(ids, it.ID)
		}
	}
	return ids
}

// prepararBranch makes a card's branch, before lich opens its worktree, from
// the base as the remote has it now.
func (a *app) prepararBranch(ctx context.Context, projeto, branch, remoto, base string) error {
	if base == "" || branch == "" {
		return nil
	}
	projetos, err := a.conn.Projects(ctx)
	if err != nil {
		// lich reads the manifest's permissions only when it starts; until
		// then a session of the project tells where it is.
		sessoes, errSessoes := a.conn.Sessions(ctx)
		if errSessoes != nil {
			return err
		}
		for _, s := range sessoes {
			if s.Project == projeto && s.ProjectPath != "" {
				return criarBranch(ctx, s.ProjectPath, branch, remoto, base)
			}
		}
		return err
	}
	for _, p := range projetos {
		if p.Name == projeto {
			return criarBranch(ctx, p.Path, branch, remoto, base)
		}
	}
	return fmt.Errorf("projeto %s não está aberto no lich", projeto)
}

// criarBranch creates branch at the remote's base, fetched now. A branch that
// exists already is left as it is: it holds the card's work.
func criarBranch(ctx context.Context, dir, branch, remoto, base string) error {
	if exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch).Run() == nil {
		return nil
	}
	if out, err := exec.CommandContext(ctx, "git", "-C", dir, "fetch", remoto, base).CombinedOutput(); err != nil {
		return fmt.Errorf("git fetch %s %s: %v: %s", remoto, base, err, strings.TrimSpace(string(out)))
	}
	if out, err := exec.CommandContext(ctx, "git", "-C", dir, "branch", "--no-track", branch, remoto+"/"+base).CombinedOutput(); err != nil {
		return fmt.Errorf("git branch %s: %v: %s", branch, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// semSessao is the cards whose stage session never opened, an error at
// opening say: each refresh tries again, with no click on the card.
func (a *app) semSessao() []*cartao {
	var cs []*cartao
	for _, c := range a.cartoes {
		e := a.esteiraDe(c.Projeto)
		if e != nil && c.Etapa < len(e.Etapas) && c.ExecutorID == "" && !c.abrindo && !c.Pendente && liberado(e, c) {
			cs = append(cs, c)
		}
	}
	return cs
}

// ignorarStatusFile keeps the status file, and the stages' notes beside it
// (.esteira-plano.md), out of the demand's commits.
func ignorarStatusFile(ctx context.Context, path string) {
	out, err := exec.CommandContext(ctx, "git", "-C", path, "rev-parse", "--path-format=absolute", "--git-common-dir").Output()
	if err != nil {
		log.Printf("git common dir: %v", err)
		return
	}
	exclude := filepath.Join(strings.TrimSpace(string(out)), "info", "exclude")
	atual, _ := os.ReadFile(exclude)
	for _, l := range strings.Split(string(atual), "\n") {
		if l == statusFile+"*" {
			return
		}
	}
	f, err := os.OpenFile(exclude, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		log.Printf("exclude: %v", err)
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "\n%s*\n", statusFile)
}

// worktreeDoCartao is the branch the card's stages work in: the one its
// worktree is on, else the flow's pattern for it.
func worktreeDoCartao(ctx context.Context, e *esteira, c *cartao) string {
	if c.Path != "" {
		out, err := exec.CommandContext(ctx, "git", "-C", c.Path, "branch", "--show-current").Output()
		if b := strings.TrimSpace(string(out)); err == nil && b != "" {
			return b
		}
	}
	return expandir(e.Worktree, c)
}

// expandir fills {id}, {titulo} and {tipo}: fix for a highlighted demand,
// which is a bug, feat for any other.
func expandir(tpl string, c *cartao) string {
	tipo := "feat"
	if c.Destaque {
		tipo = "fix"
	}
	return strings.NewReplacer("{id}", c.ID, "{titulo}", c.Titulo, "{tipo}", tipo).Replace(tpl)
}

// entrar puts a card in a stage: it runs right away if the stage has room,
// else it waits its turn there.
func (a *app) entrar(ctx context.Context, c *cartao, i int) {
	e := a.esteiraDe(c.Projeto)
	if e == nil {
		return
	}
	if c.Volta == i+1 {
		c.Volta = 0
	}
	c.Etapa, c.Entrada, c.Pendente, c.Aguardando, c.Motivo, c.Revisao = i, time.Now(), true, false, "", ""
	// A review or a block the card goes to handle waits on no one any more;
	// the next refresh brings back what is still open once it is concluded.
	c.Aprovado, c.Liberado, c.parado, c.bloqueado, c.threads = false, false, false, false, nil
	if i >= len(e.Etapas) {
		c.Pendente, c.ExecutorID = false, ""
		a.estacionar(ctx, *c)
		return
	}
	if temVaga(a.cartoes, e, i) {
		a.despachar(ctx, c, e)
	}
}

// estacionar closes the sessions of a card that went through every stage,
// its worktree kept, off the message loop: a session opened on that branch
// again goes on with its conversation.
func (a *app) estacionar(ctx context.Context, c cartao) {
	go func() {
		sessoes, err := a.conn.Sessions(ctx)
		if err != nil {
			log.Printf("estacionar %s: %v", c.ID, err)
			return
		}
		if _, motivo := fecharSessoes(ctx, &c, sessoes, "keep"); motivo != "" {
			log.Printf("estacionar %s: %s", c.ID, motivo)
		}
	}()
}

func temVaga(cartoes []*cartao, e *esteira, i int) bool {
	limite := e.Etapas[i].Limite
	if limite == 0 {
		return true
	}
	n := 0
	for _, c := range cartoes {
		if c.Projeto == e.Projeto && (c.Etapa == i && !c.Pendente || c.Volta == i+1) {
			n++
		}
	}
	return n < limite
}

// despachar opens the stage's session in the card's worktree, working by the
// stage bot's instructions and memory.
func (a *app) despachar(ctx context.Context, c *cartao, e *esteira) {
	et := e.Etapas[c.Etapa]
	if !liberado(e, c) {
		c.Aguardando, c.Motivo = true, a.t("gate.release")
		return
	}
	casa, err := a.prepararPapelDe(e.Projeto, et.Papel)
	if err != nil {
		c.Aguardando, c.Motivo = true, err.Error()
		return
	}
	c.Pendente = false
	if c.Path != "" {
		os.Remove(filepath.Join(c.Path, statusFile))
	}
	ajuste := ""
	if c.Ajuste != "" {
		ajuste = a.t("returned", i18n.Args{"text": c.Ajuste}) + "\n\n"
	}
	// Back in a stage it went through: that stage's session goes on. A card
	// from before the board kept its sessions finds it by name.
	if sessoes, err := a.conn.Sessions(ctx); err == nil {
		id := c.Sessoes[c.Etapa]
		if id == "" {
			id = sessaoPorNome(sessoes, c, a.nomeDaSessao(c))
		}
		if id != "" && sessaoViva(sessoes, id) {
			prompt := ajuste + a.t("resume", i18n.Args{"file": statusFile, "done": concluido})
			if c.Pedido != "" {
				prompt = c.Pedido
			}
			if _, err := a.conn.SendToSession(ctx, extension.SendParams{Session: id, Project: c.Projeto, Prompt: prompt, WaitSeconds: 1}); err == nil {
				c.ExecutorID, c.ocupada, c.viva, c.Ajuste, c.Pedido = id, true, true, "", ""
				if c.Sessoes == nil {
					c.Sessoes = map[int]string{}
				}
				c.Sessoes[c.Etapa] = id
				return
			}
		}
	}
	papel := a.t("handoff", i18n.Args{"id": c.ID, "titulo": c.Titulo, "role": et.Papel, "home": casa})
	prompt := ajuste + papel + "\n\n" +
		expandir(et.Prompt, c) + "\n\n" +
		a.t("contract", i18n.Args{"file": statusFile, "done": concluido, "review": revisar, "back": devolver, "asked": perguntar})
	if c.Pedido != "" {
		prompt = papel + "\n\n" + c.Pedido
	}
	// The last stage's session would otherwise stand for this one until the
	// new one opens, and its "done" would end this stage.
	c.ExecutorID, c.abrindo, c.viva = "", true, true
	params := extension.OpenSessionParams{Project: c.Projeto, Worktree: worktreeDoCartao(ctx, e, c), Provider: "claude", Prompt: prompt}
	etapa, temWorktree := c.Etapa, c.Path != ""
	go func() {
		var aberta extension.OpenedSession
		var err error
		// A card with a worktree already keeps its branch.
		if !temWorktree {
			err = a.prepararBranch(ctx, c.Projeto, params.Worktree, e.remoto(), e.Base)
		}
		if err == nil {
			aberta, err = a.conn.OpenSession(ctx, params)
		}
		if err == nil {
			ignorarStatusFile(ctx, aberta.Path)
		}
		a.prontos <- func() {
			c.abrindo = false
			if err != nil {
				log.Printf("abrir %s: %v", c.ID, err)
				c.Aguardando, c.Motivo = true, err.Error()
				return
			}
			c.ExecutorID, c.Path, c.ocupada, c.Ajuste, c.Pedido = aberta.ID, aberta.Path, true, "", ""
			if c.Sessoes == nil {
				c.Sessoes = map[int]string{}
			}
			c.Sessoes[etapa] = aberta.ID
			if aberta.TaskError != "" {
				c.Aguardando, c.Motivo = true, aberta.TaskError
			}
			a.nomear(ctx, c)
			a.salvarEstado()
		}
	}()
}

// foraDoAr is a stage whose session lich no longer lists. It may be asleep in
// lich's sidebar, which the extension API cannot see or wake, so a new one
// opens only when asked: it would start the stage from nothing.
func (c *cartao) foraDoAr() bool {
	return !c.viva && c.Sessoes[c.Etapa] != ""
}

func (a *app) nomeDaSessao(c *cartao) string {
	if e := a.esteiraDe(c.Projeto); e != nil && c.Etapa < len(e.Etapas) {
		return c.ID + " · " + e.Etapas[c.Etapa].Papel
	}
	return c.ID
}

// nomear names the stage's session after the card and files it in the card's
// folder. A session just opened may not take it yet; atualizar tries again.
func (a *app) nomear(ctx context.Context, c *cartao) {
	// The extension API cannot name or file a session; lich's own CLI can.
	for _, args := range [][]string{{"rename", "--project", c.Projeto, c.ExecutorID, a.nomeDaSessao(c)}, {"file", "--project", c.Projeto, c.ExecutorID, c.ID}} {
		if out, err := exec.CommandContext(ctx, "lich", args...).CombinedOutput(); err != nil {
			log.Printf("lich %s: %v %s", args[0], err, out)
		}
	}
}

// focar brings the card's session up. A closed session cannot come back with
// its conversation, so the card's stage starts over in a new one.
func (a *app) focar(ctx context.Context, c *cartao) {
	if c.foraDoAr() {
		return
	}
	if e := a.esteiraDe(c.Projeto); !c.viva && e != nil && c.Etapa < len(e.Etapas) {
		a.despachar(ctx, c, e)
	}
	// A session still opening has no id to focus yet.
	if c.abrindo {
		return
	}
	// The extension API has no focus method; lich's own CLI does.
	if out, err := exec.CommandContext(ctx, "lich", "focus", "--project", c.Projeto, c.ExecutorID).CombinedOutput(); err != nil {
		c.Aguardando, c.Motivo = true, strings.TrimSpace(string(out))
	}
}

func slug(nome string) string {
	var b strings.Builder
	traco := false
	for _, r := range strings.ToLower(nome) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			traco = false
		} else if !traco && b.Len() > 0 {
			b.WriteByte('-')
			traco = true
		}
	}
	return strings.TrimSuffix(b.String(), "-")
}

// liberar runs the cards waiting in stage i, oldest first, while it has room.
func (a *app) liberar(ctx context.Context, projeto string, i int) {
	e := a.esteiraDe(projeto)
	if e == nil || i >= len(e.Etapas) {
		return
	}
	var espera []*cartao
	for _, c := range a.cartoes {
		if c.Projeto == projeto && c.Etapa == i && c.Pendente {
			espera = append(espera, c)
		}
	}
	sort.Slice(espera, func(x, y int) bool { return naFrente(espera[x], espera[y]) })
	for _, c := range espera {
		if !temVaga(a.cartoes, e, i) {
			return
		}
		a.despachar(ctx, c, e)
	}
}

func (a *app) mover(ctx context.Context, c *cartao, destino int) {
	origem := c.Etapa
	if e := a.esteiraDe(c.Projeto); e != nil && destino < origem && origem < len(e.Etapas) {
		c.Volta = max(c.Volta, origem+1)
	}
	a.entrar(ctx, c, destino)
	a.liberar(ctx, c.Projeto, origem)
}

// onStatus follows a card's session: when its turn ends, the status file says
// whether the stage is done or the session stopped on the person.
func (a *app) onStatus(ctx context.Context, st extension.SessionStatusData) bool {
	c := a.cartaoDaSessao(st.ID)
	if c == nil || c.Pendente {
		return false
	}
	c.ocupada, c.detalhe = st.State == "busy", st.Detail
	switch st.State {
	case "busy":
		// The person answered the reason the stage stopped on: that line is
		// stale now, and the session writes a new one when it stops again.
		if c.Aguardando && c.Motivo != "" && lerStatus(c.Path) == c.Motivo {
			os.Remove(filepath.Join(c.Path, statusFile))
		}
		c.Aguardando, c.Motivo, c.parado = false, "", false
	case "waiting":
		c.Aguardando, c.Motivo = true, st.Reason
	case "done":
		linha := lerStatus(c.Path)
		if linha == concluido {
			if !podeConcluir(a.esteiraDe(c.Projeto), c) {
				c.Aguardando, c.Motivo = true, a.t("gate.noReview")
				a.conn.Notify(ctx, c.ID, c.Motivo)
				break
			}
			a.mover(ctx, c, proxima(c))
			break
		}
		if motivo, ok := strings.CutPrefix(linha, devolver); ok && c.Etapa > 0 {
			c.Ajuste = strings.TrimSpace(motivo)
			a.mover(ctx, c, c.Etapa-1)
			break
		}
		if motivo, ok := strings.CutPrefix(linha, perguntar); ok {
			sessoes, err := a.conn.Sessions(ctx)
			if err != nil {
				c.Aguardando, c.Motivo = true, err.Error()
				break
			}
			c.Motivo, c.Perguntado = strings.TrimSpace(motivo), time.Now()
			a.arquivar(ctx, c, sessoes)
			break
		}
		if arq, ok := arquivoRevisao(linha); ok {
			c.Revisao, c.Aguardando, c.Motivo = arq, true, a.t("review.waiting")
			a.conn.Notify(ctx, c.ID, c.Motivo)
			break
		}
		if sessoes, err := a.conn.Sessions(ctx); err == nil {
			if sub := subagenteOcupado(sessoes, c); sub != nil {
				c.ocupada, c.detalhe = true, a.t("card.subagent", i18n.Args{"label": sub.Label})
				break
			}
		}
		if linha == "" {
			c.parado = true
			break
		}
		c.Aguardando, c.Motivo = true, linha
		a.conn.Notify(ctx, c.ID, c.Motivo)
	}
	return true
}

func lerStatus(path string) string {
	raw, err := os.ReadFile(filepath.Join(path, statusFile))
	if err != nil {
		return ""
	}
	linha, _, _ := strings.Cut(strings.TrimSpace(string(raw)), "\n")
	return strings.TrimSpace(linha)
}

func (a *app) carregarEstado() {
	raw, err := os.ReadFile(filepath.Join(a.dataDir, "state.json"))
	if err == nil {
		err = json.Unmarshal(raw, &a.cartoes)
	}
	if err != nil && !os.IsNotExist(err) {
		log.Printf("state: %v", err)
	}
}

func (a *app) carregarOcultos() {
	a.ocultos = map[string]bool{}
	var chaves []string
	raw, err := os.ReadFile(filepath.Join(a.dataDir, "ocultos.json"))
	if err == nil {
		err = json.Unmarshal(raw, &chaves)
	}
	if err != nil && !os.IsNotExist(err) {
		log.Printf("ocultos: %v", err)
	}
	for _, k := range chaves {
		a.ocultos[k] = true
	}
}

// ocultar hides or shows again a demand of the active flow in the sidebar.
func (a *app) ocultar(id string, oculto bool) {
	e := a.esteira()
	if e == nil {
		return
	}
	a.marcarOculto(e.Projeto+"|"+id, oculto)
}

// demandaOculta says whether the demand is hidden: on its own, or because its
// epic is, which takes the epic's children along.
func (a *app) demandaOculta(projeto string, it item) bool {
	return a.ocultos[projeto+"|"+it.ID] || (it.Pai != nil && a.ocultos[projeto+"|"+it.Pai.ID])
}

// chaveGrupo is how a hidden group is kept beside the hidden demands.
func chaveGrupo(projeto, nome string) string { return "grupo:" + projeto + "|" + nome }

// marcarTirado keeps a demand the person took off the board from starting
// on its own again; starting it by hand still works.
func (a *app) marcarTirado(key string) { a.marcarOculto("tirado:"+key, true) }

func (a *app) grupoOculto(nome string) bool {
	e := a.esteira()
	return e != nil && a.ocultos[chaveGrupo(e.Projeto, nome)]
}

func (a *app) marcarOculto(chave string, oculto bool) {
	if oculto {
		a.ocultos[chave] = true
	} else {
		delete(a.ocultos, chave)
	}
	chaves := make([]string, 0, len(a.ocultos))
	for k := range a.ocultos {
		chaves = append(chaves, k)
	}
	sort.Strings(chaves)
	raw, _ := json.MarshalIndent(chaves, "", "  ")
	if err := os.WriteFile(filepath.Join(a.dataDir, "ocultos.json"), raw, 0o600); err != nil {
		log.Printf("ocultos: %v", err)
	}
}

func (a *app) salvarEstado() {
	raw, _ := json.MarshalIndent(a.cartoes, "", "  ")
	if err := os.WriteFile(filepath.Join(a.dataDir, "state.json"), raw, 0o600); err != nil {
		log.Printf("state: %v", err)
	}
}

// semWorktreeApagada drops the cards whose worktree was deleted: the person
// took the demand off the flow, and it goes back to the sidebar if the source
// still lists it.
func semWorktreeApagada(cartoes []*cartao) []*cartao {
	vivos := cartoes[:0]
	for _, c := range cartoes {
		if c.Path != "" {
			if _, err := os.Stat(c.Path); errors.Is(err, fs.ErrNotExist) {
				continue
			}
		}
		vivos = append(vivos, c)
	}
	return vivos
}

// grupoAtivo is the group the sidebar shows: the one picked from the menu or
// while it still has demands, else the newest with demands (sprints sort by
// their names), else all of them.
func grupoAtivo(escolhido string, menu []grupo, grupos []string) string {
	if escolhido == todosGrupos {
		return todosGrupos
	}
	for _, g := range menu {
		if g.Nome == escolhido {
			return escolhido
		}
	}
	for _, g := range grupos {
		if g == escolhido {
			return g
		}
	}
	if len(grupos) > 0 {
		return grupos[0]
	}
	return todosGrupos
}

// opcoesDeGrupo is the menu the sidebar offers: the Grupos command's, else
// the demands' groups.
func opcoesDeGrupo(menu []grupo, grupos []string) []grupo {
	if len(menu) > 0 {
		return menu
	}
	opcoes := make([]grupo, len(grupos))
	for i, g := range grupos {
		opcoes[i] = grupo{Nome: g}
	}
	return opcoes
}

// gruposDe lists the groups of the demands, newest first.
func gruposDe(itens []item) []string {
	vistos := map[string]bool{}
	var grupos []string
	for _, it := range itens {
		if it.Grupo != "" && !vistos[it.Grupo] {
			vistos[it.Grupo] = true
			grupos = append(grupos, it.Grupo)
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(grupos)))
	return grupos
}

// remover takes the card off the board, once its worktree is gone, and lets
// the next card waiting in its stage in.
func (a *app) remover(ctx context.Context, c *cartao) {
	for i, x := range a.cartoes {
		if x == c {
			a.cartoes = append(a.cartoes[:i], a.cartoes[i+1:]...)
			break
		}
	}
	a.liberar(ctx, c.Projeto, c.Etapa)
}

// subagenteOcupado is a session busy in the card's worktree other than the one
// running its stage: a subagent the stage opened, which lich roots in the same
// checkout. While one works, the stage waits on it, not on the person.
func subagenteOcupado(sessoes []extension.Session, c *cartao) *extension.Session {
	if c.Path == "" {
		return nil
	}
	for i := range sessoes {
		s := &sessoes[i]
		if s.ID != c.ExecutorID && s.Project == c.Projeto && s.Path == c.Path && s.State == "busy" {
			return s
		}
	}
	return nil
}

// daColuna is a stage's cards as the column shows them, which is the order
// they run in: those running first, then the queue, oldest first.
func daColuna(cartoes []*cartao, projeto string, etapa int) []*cartao {
	var coluna []*cartao
	for _, c := range cartoes {
		if c.Projeto == projeto && c.Etapa == etapa {
			coluna = append(coluna, c)
		}
	}
	sort.SliceStable(coluna, func(i, j int) bool {
		if coluna[i].Pendente != coluna[j].Pendente {
			return !coluna[i].Pendente
		}
		return naFrente(coluna[i], coluna[j])
	})
	return coluna
}

// naFrente is the queue's order: bugs first, then by arrival.
func naFrente(x, y *cartao) bool {
	if x.Destaque != y.Destaque {
		return x.Destaque
	}
	return x.Entrada.Before(y.Entrada)
}

// reordenar puts the waiting cards of a column in the order the person
// dragged them to, by giving them their times of arrival in that order: the
// queue runs by arrival. Running cards keep theirs.
func reordenar(cartoes []*cartao, ordem []string) {
	var fila []*cartao
	var horarios []time.Time
	porChave := map[string]*cartao{}
	for _, c := range cartoes {
		porChave[c.key()] = c
	}
	for _, k := range ordem {
		if c := porChave[k]; c != nil && c.Pendente {
			fila = append(fila, c)
			horarios = append(horarios, c.Entrada)
		}
	}
	sort.Slice(horarios, func(i, j int) bool { return horarios[i].Before(horarios[j]) })
	for i, c := range fila {
		c.Entrada = horarios[i]
		// Two cards that came in at once would tie; a nanosecond apart keeps
		// the order dragged.
		if i > 0 && !c.Entrada.After(fila[i-1].Entrada) {
			c.Entrada = fila[i-1].Entrada.Add(time.Nanosecond)
		}
	}
}

// devolver opens a status line that sends the card back a stage to fix what
// is written after it.
const devolver = "devolver"

// perguntar opens a status line that says the stage published a question at
// the source and can only go on with its answer: the card waits archived.
const perguntar = "perguntado"

// proxima is the stage a card goes to when it finishes the one it is in: the
// one that sent it back for a fix, else the next.
func proxima(c *cartao) int {
	if c.Volta > 0 {
		return c.Volta - 1
	}
	return c.Etapa + 1
}

func sessaoViva(sessoes []extension.Session, id string) bool {
	for _, s := range sessoes {
		if s.ID == id {
			return true
		}
	}
	return false
}

// sessaoPorNome is the live session named name in the card's worktree.
func sessaoPorNome(sessoes []extension.Session, c *cartao, nome string) string {
	for _, s := range sessoes {
		if s.Project == c.Projeto && s.Path == c.Path && s.Label == nome {
			return s.ID
		}
	}
	return ""
}

// podeConcluir says whether the card may leave its stage on a "concluido": a
// stage with review needs the person's approval on the board first.
func podeConcluir(e *esteira, c *cartao) bool {
	return e == nil || c.Etapa >= len(e.Etapas) || !e.Etapas[c.Etapa].Revisao || c.Aprovado
}

// liberado says whether the card's stage may start: a stage with release
// waits for the person's click on the board.
func liberado(e *esteira, c *cartao) bool {
	return c.Etapa >= len(e.Etapas) || !e.Etapas[c.Etapa].Liberar || c.Liberado
}

// buscarLento fetches, off the message loop, what takes seconds: the source's
// demands and groups, and the open pull request and review requests of the
// cards at the end of the flow, those in parallel. The board is drawn from
// what it had meanwhile, and again when these arrive.
func (a *app) buscarLento(ctx context.Context) {
	e := a.esteira()
	if e == nil {
		return
	}
	esteira := *e
	type alvo struct{ key, path string }
	var alvos []alvo
	for _, c := range a.cartoes {
		if c.Projeto == esteira.Projeto && c.Path != "" && c.Etapa >= len(esteira.Etapas)-1 {
			alvos = append(alvos, alvo{c.key(), c.Path})
		}
	}
	var concluidos []string
	for _, c := range a.cartoes {
		if c.Projeto == esteira.Projeto && c.Etapa >= len(esteira.Etapas) {
			concluidos = append(concluidos, shellQuote(c.ID))
		}
	}
	env := a.ambiente(&esteira)
	var perguntas []string
	for _, c := range a.arquivados {
		if c.Projeto == esteira.Projeto && !c.Perguntado.IsZero() && !c.Respondido {
			perguntas = append(perguntas, shellQuote(fmt.Sprintf("%s@%d", c.ID, c.Perguntado.UnixMilli())))
		}
	}
	go func() {
		var respondidos map[string]bool
		if esteira.Respostas != "" && len(perguntas) > 0 {
			out, err := comando(ctx, env, esteira.Respostas+" "+strings.Join(perguntas, " ")).Output()
			if err != nil {
				log.Printf("respostas: %v", err)
			}
			respondidos = map[string]bool{}
			for _, id := range strings.Fields(string(out)) {
				respondidos[id] = true
			}
		}
		var bloqueados map[string]bool
		if esteira.Bloqueados != "" && len(concluidos) > 0 {
			out, err := comando(ctx, env, esteira.Bloqueados+" "+strings.Join(concluidos, " ")).Output()
			if err != nil {
				log.Printf("bloqueados: %v", err)
			}
			bloqueados = map[string]bool{}
			for _, id := range strings.Fields(string(out)) {
				bloqueados[id] = true
			}
		}
		fila, errFila := rodarJSON[item](comando(ctx, env, esteira.Fonte))
		var grupos []grupo
		var errGrupos error
		if esteira.Grupos != "" {
			grupos, errGrupos = rodarJSON[grupo](comando(ctx, env, esteira.Grupos))
		}
		type revisao struct {
			pr      *extension.PullRequest
			threads []threadPR
		}
		revisoes := make([]revisao, len(alvos))
		var wg sync.WaitGroup
		for i, al := range alvos {
			wg.Add(1)
			go func() {
				defer wg.Done()
				pr, err := prDaWorktree(ctx, al.path, esteira.GhUsuario)
				if err != nil {
					log.Printf("pr %s: %v", al.key, err)
					return
				}
				revisoes[i].pr = pr
				if pr != nil {
					if revisoes[i].threads, err = threadsAbertas(ctx, al.path, esteira.GhUsuario, pr.Number); err != nil {
						log.Printf("threads %s: %v", al.key, err)
					}
				}
			}()
		}
		wg.Wait()
		a.prontos <- func() {
			switch {
			case errFila != nil:
				a.erro = fmt.Sprintf("%s: %v", esteira.Projeto, errFila)
			case errGrupos != nil:
				a.erro = fmt.Sprintf("%s: %v", esteira.Projeto, errGrupos)
			default:
				a.receberFila(esteira.Projeto, fila, grupos)
				a.naEsteira(esteira.Projeto, func() {
					for _, id := range a.destaquesLivres() {
						a.iniciar(ctx, id)
					}
				})
				for _, c := range a.semSessao() {
					a.despachar(ctx, c, a.esteiraDe(c.Projeto))
				}
			}
			for i, al := range alvos {
				if c := a.cartao(al.key); c != nil {
					c.pr = revisoes[i].pr
					if c.Etapa >= len(esteira.Etapas) {
						c.threads = revisoes[i].threads
					}
				}
			}
			if bloqueados != nil {
				for _, c := range a.cartoes {
					if c.Projeto == esteira.Projeto && c.Etapa >= len(esteira.Etapas) {
						c.bloqueado = bloqueados[c.ID]
					}
				}
			}
			if len(respondidos) > 0 {
				for _, c := range a.arquivados {
					if c.Projeto == esteira.Projeto && respondidos[c.ID] {
						c.Respondido = true
					}
				}
				a.salvarArquivados()
			}
		}
	}()
}

type filaDaFonte struct {
	Fila   []item
	Grupos []grupo
}

func (a *app) receberFila(projeto string, fila []item, grupos []grupo) {
	if a.filas == nil {
		a.filas = map[string]filaDaFonte{}
	}
	a.filas[projeto] = filaDaFonte{fila, grupos}
	a.salvarFila()
}

// filaAtual and gruposAtuais are the open flow's: none while its own fetch
// has not come back, unless a queue saved before filas existed stands in.
func (a *app) filaAtual() []item {
	return a.filaDaAba().Fila
}

func (a *app) gruposAtuais() []grupo {
	return a.filaDaAba().Grupos
}

func (a *app) filaDaAba() filaDaFonte {
	e := a.esteira()
	if e == nil {
		return filaDaFonte{}
	}
	if f, ok := a.filas[e.Projeto]; ok {
		return f
	}
	return filaDaFonte{a.fila, a.grupos}
}

// The last sidebar each source gave, so a board just opened shows it at once.
func (a *app) salvarFila() {
	raw, _ := json.Marshal(struct{ Filas map[string]filaDaFonte }{a.filas})
	if err := os.WriteFile(filepath.Join(a.dataDir, "fila.json"), raw, 0o600); err != nil {
		log.Printf("fila: %v", err)
	}
}

func (a *app) carregarFila() {
	var salvo struct {
		Filas  map[string]filaDaFonte
		Fila   []item
		Grupos []grupo
	}
	if raw, err := os.ReadFile(filepath.Join(a.dataDir, "fila.json")); err == nil && json.Unmarshal(raw, &salvo) == nil {
		a.filas, a.fila, a.grupos = salvo.Filas, salvo.Fila, salvo.Grupos
	}
}
