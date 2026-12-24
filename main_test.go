package main

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	pngenc "image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lichdotdev/lich/extension"
	"github.com/lichdotdev/lich/extension/i18n"
)

func TestTemVagaContaSoOsQueRodamNaEtapaDoProjeto(t *testing.T) {
	e := &esteira{Projeto: "p", Etapas: []etapa{{Limite: 1}, {}}}
	cartoes := []*cartao{
		{Projeto: "p", Etapa: 0, Pendente: true},
		{Projeto: "outro", Etapa: 0},
	}
	if !temVaga(cartoes, e, 0) {
		t.Fatal("etapa com só um pendente e um de outro projeto devia ter vaga")
	}
	cartoes = append(cartoes, &cartao{Projeto: "p", Etapa: 0})
	if temVaga(cartoes, e, 0) {
		t.Fatal("etapa de limite 1 com um rodando não devia ter vaga")
	}
	if !temVaga(cartoes, e, 1) {
		t.Fatal("etapa sem limite sempre tem vaga")
	}
}

func TestLerStatusDevolveAPrimeiraLinha(t *testing.T) {
	dir := t.TempDir()
	if got := lerStatus(dir); got != "" {
		t.Fatalf("sem arquivo: %q", got)
	}
	os.WriteFile(filepath.Join(dir, statusFile), []byte("  concluido \nresto\n"), 0o644)
	if got := lerStatus(dir); got != concluido {
		t.Fatalf("got %q", got)
	}
}

func TestSlugSegueOsNomesDasPastasDosBots(t *testing.T) {
	for nome, quer := range map[string]string{"QA": "qa", "Planejador": "planejador", "Criação de relatórios ABC-12": "cria-o-de-relat-rios-abc-12"} {
		if got := slug(nome); got != quer {
			t.Errorf("slug(%q) = %q, queria %q", nome, got, quer)
		}
	}
}

func TestSalvarEtapaCriaOPapelEApontaAEtapaParaEle(t *testing.T) {
	a := &app{dataDir: t.TempDir(), cfg: config{Esteiras: []esteira{{Projeto: "p", Etapas: []etapa{{Papel: "Antigo"}}}}}}
	a.edicao = &edicao{etapa: 0, limite: "0", papel: " Novo Papel ", instrucoes: "planeje"}
	if err := a.salvarEtapa(); err != nil {
		t.Fatal(err)
	}
	if got := a.cfg.Esteiras[0].Etapas[0].Papel; got != "Novo Papel" {
		t.Fatalf("papel da etapa = %q", got)
	}
	if instr, _ := a.lerPapel("Novo Papel"); instr != "planeje" {
		t.Fatalf("instruções = %q", instr)
	}
	casa, err := a.prepararPapel("Novo Papel")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(casa, arquivoMemoria)); err != nil {
		t.Fatal("prepararPapel devia criar a memória:", err)
	}
	raw, _ := os.ReadFile(filepath.Join(a.dataDir, "config.json"))
	if !strings.Contains(string(raw), `"papel": "Novo Papel"`) {
		t.Fatalf("config.json não gravou o papel: %s", raw)
	}
}

func TestEtapasLevamOsCardsJunto(t *testing.T) {
	e := &esteira{Projeto: "p", Etapas: []etapa{{Papel: "A"}, {Papel: "B"}}}
	emA, emB, feito := &cartao{Projeto: "p", Etapa: 0}, &cartao{Projeto: "p", Etapa: 1}, &cartao{Projeto: "p", Etapa: 2}
	cartoes := []*cartao{emA, emB, feito}

	trocarEtapas(e, cartoes, 0, 1)
	if e.Etapas[0].Papel != "B" || emA.Etapa != 1 || emB.Etapa != 0 {
		t.Fatalf("troca: etapas %v, cards %d %d", e.Etapas, emA.Etapa, emB.Etapa)
	}
	incluirEtapa(e, cartoes, etapa{Papel: "C"})
	if feito.Etapa != 3 {
		t.Fatalf("card concluído devia continuar concluído, está na etapa %d", feito.Etapa)
	}
	if excluirEtapa(e, cartoes, 0) == nil {
		t.Fatal("etapa com card não devia ser excluída")
	}
	if err := excluirEtapa(e, cartoes, 2); err != nil || feito.Etapa != 2 || len(e.Etapas) != 2 {
		t.Fatalf("exclusão: err %v, concluído na etapa %d, %d etapas", err, feito.Etapa, len(e.Etapas))
	}
}

func TestCardSaiQuandoAWorktreeEApagada(t *testing.T) {
	existe := t.TempDir()
	cartoes := []*cartao{
		{ID: "viva", Path: existe},
		{ID: "apagada", Path: filepath.Join(existe, "nao-existe")},
		{ID: "pendente"},
	}
	restam := semWorktreeApagada(cartoes)
	if len(restam) != 2 || restam[0].ID != "viva" || restam[1].ID != "pendente" {
		t.Fatalf("restaram %v", restam)
	}
}

func TestApagarWorktreeRecusaTrabalhoQueSoExisteAli(t *testing.T) {
	cat, err := i18n.OpenDir(".")
	if err != nil {
		t.Fatal(err)
	}
	a := &app{cat: cat, lang: i18n.FromEnv()}
	repo := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", repo, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	git("init", "-q")
	git("commit", "-q", "--allow-empty", "-m", "local")
	c := &cartao{Projeto: "p", ID: "ABC-1", Path: repo}

	if got := a.apagarWorktree(context.Background(), c, nil); got != a.t("closeDone.unpushed") {
		t.Fatalf("commit sem remoto: %q", got)
	}
	os.WriteFile(filepath.Join(repo, "x"), []byte("x"), 0o644)
	if got := a.apagarWorktree(context.Background(), c, nil); got != a.t("closeDone.dirty") {
		t.Fatalf("alteração sem commit: %q", got)
	}
	if _, err := os.Stat(repo); err != nil {
		t.Fatal("a worktree não devia ter sido apagada:", err)
	}
}

func TestLateralMostraASprintMaisNovaAteEscolherOutra(t *testing.T) {
	grupos := gruposDe([]item{{Grupo: "2026 - 12/1"}, {Grupo: "2027 - 01/1"}, {}, {Grupo: "2026 - 12/1"}})
	if len(grupos) != 2 || grupos[0] != "2027 - 01/1" {
		t.Fatalf("grupos %v", grupos)
	}
	if got := grupoAtivo("", nil, grupos); got != "2027 - 01/1" {
		t.Fatalf("sem escolha: %q", got)
	}
	if got := grupoAtivo("2026 - 12/1", nil, grupos); got != "2026 - 12/1" {
		t.Fatalf("escolhida: %q", got)
	}
	if got := grupoAtivo("2025 - 01/1", nil, grupos); got != "2027 - 01/1" {
		t.Fatalf("escolhida que sumiu: %q", got)
	}
	if got := grupoAtivo(todosGrupos, nil, grupos); got != todosGrupos {
		t.Fatalf("todas: %q", got)
	}
}

func TestLateralMantemASprintDoMenuMesmoSemDemandas(t *testing.T) {
	menu := []grupo{{Nome: "2026 - 12/2", Periodo: "16 — 31 dez"}, {Nome: "2026 - 12/1"}}
	if got := grupoAtivo("2026 - 12/2", menu, []string{"2026 - 12/1"}); got != "2026 - 12/2" {
		t.Fatalf("escolhida do menu: %q", got)
	}
	if got := grupoAtivo("", menu, []string{"2026 - 12/1"}); got != "2026 - 12/1" {
		t.Fatalf("sem escolha: %q", got)
	}
	if got := opcoesDeGrupo(nil, []string{"a"}); len(got) != 1 || got[0].Nome != "a" {
		t.Fatalf("sem comando de grupos: %v", got)
	}
}

func TestOcultarDemandaPersisteEVolta(t *testing.T) {
	a := &app{dataDir: t.TempDir(), cfg: config{Esteiras: []esteira{{Projeto: "p"}}}}
	a.carregarOcultos()
	a.ocultar("ABC-1", true)
	a.ocultar("ABC-2", true)
	a.ocultar("ABC-2", false)

	b := &app{dataDir: a.dataDir}
	b.carregarOcultos()
	if !b.ocultos["p|ABC-1"] || b.ocultos["p|ABC-2"] || len(b.ocultos) != 1 {
		t.Fatalf("ocultos %v", b.ocultos)
	}
}

func TestConteudoPoeAImagemOndeOTextoAReferencia(t *testing.T) {
	v := &visao{figuras: map[string]figura{"tela 1.png": {dados: []byte("png"), largura: 10, alto: 5}}}
	usadas := map[string]bool{}
	nos := v.conteudo("antes\n\n![](tela%201.png){width=70%}\n\ndepois ![](sumiu.png)", usadas)
	if len(nos) != 3 || nos[0].Type != "markdown" || nos[1].Type != "image" || nos[2].Type != "markdown" {
		t.Fatalf("nós: %+v", nos)
	}
	if !usadas["tela 1.png"] {
		t.Fatal("a imagem usada devia ficar marcada")
	}
}

func TestSubagenteOcupadoNaWorktreeDoCard(t *testing.T) {
	c := &cartao{Projeto: "p", Path: "/wt/ABC-1", ExecutorID: "etapa"}
	sessoes := []extension.Session{
		{ID: "etapa", Project: "p", Path: "/wt/ABC-1", State: "done"},
		{ID: "outra-wt", Project: "p", Path: "/wt/ABC-2", State: "busy"},
		{ID: "parado", Project: "p", Path: "/wt/ABC-1", State: "done"},
	}
	if s := subagenteOcupado(sessoes, c); s != nil {
		t.Fatalf("nenhum subagente ocupado, achou %s", s.ID)
	}
	sessoes = append(sessoes, extension.Session{ID: "revisor", Project: "p", Path: "/wt/ABC-1", State: "busy"})
	if s := subagenteOcupado(sessoes, c); s == nil || s.ID != "revisor" {
		t.Fatalf("devia achar o revisor, achou %v", s)
	}
}

func TestColunaMostraARodarEDepoisAFilaNaOrdemArrastada(t *testing.T) {
	t0 := time.Now()
	rodando := &cartao{Projeto: "p", ID: "R", Etapa: 0, Entrada: t0.Add(3 * time.Second)}
	a := &cartao{Projeto: "p", ID: "A", Etapa: 0, Pendente: true, Entrada: t0}
	b := &cartao{Projeto: "p", ID: "B", Etapa: 0, Pendente: true, Entrada: t0.Add(time.Second)}
	cartoes := []*cartao{b, a, rodando}
	ids := func() string {
		s := ""
		for _, c := range daColuna(cartoes, "p", 0) {
			s += c.ID
		}
		return s
	}
	if got := ids(); got != "RAB" {
		t.Fatalf("antes: %s", got)
	}
	reordenar(cartoes, []string{"p|R", "p|B", "p|A"})
	if got := ids(); got != "RBA" {
		t.Fatalf("depois de arrastar B para cima: %s", got)
	}
}

func TestArquivoRevisaoLeOStatus(t *testing.T) {
	for linha, quer := range map[string]string{
		"revisar":                   rascunhoPadrao,
		"revisar  docs/rascunho.md": "docs/rascunho.md",
		"revisado":                  "",
		"concluido":                 "",
	} {
		arq, ok := arquivoRevisao(linha)
		if arq != quer || ok != (quer != "") {
			t.Errorf("%q: %q %v", linha, arq, ok)
		}
	}
}

func TestAbrirRevisaoAchaAsImagensDoRascunho(t *testing.T) {
	cat, _ := i18n.OpenDir(".")
	wt := t.TempDir()
	os.MkdirAll(filepath.Join(wt, pastaImagens), 0o755)
	var png bytes.Buffer
	if err := pngenc.Encode(&png, image.NewRGBA(image.Rect(0, 0, 2, 1))); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(wt, pastaImagens, "ABC-1-01.png"), png.Bytes(), 0o644)
	os.WriteFile(filepath.Join(wt, rascunhoPadrao), []byte("## Evidência\n\n![](ABC-1-01.png)\n\nfim"), 0o644)
	a := &app{cat: cat, lang: i18n.FromEnv()}
	a.abrirRevisao(&cartao{ID: "ABC-1", Path: wt, Revisao: rascunhoPadrao})
	v := a.aberto
	if v.erro != "" || v.figuras["ABC-1-01.png"].largura != 2 {
		t.Fatalf("erro %q, figuras %v", v.erro, v.figuras)
	}
	nos := v.conteudo(v.card.Descricao, map[string]bool{})
	if len(nos) != 3 || nos[1].Type != "image" {
		t.Fatalf("nós %v", nos)
	}
}

func TestCardDevolvidoSeguraAVagaDaEtapaQueODevolveu(t *testing.T) {
	e := &esteira{Projeto: "p", Etapas: []etapa{{Papel: "Dev"}, {Papel: "QA", Limite: 1}}}
	devolvido := &cartao{Projeto: "p", ID: "A", Etapa: 0, Volta: 2}
	esperando := &cartao{Projeto: "p", ID: "B", Etapa: 1, Pendente: true}
	cartoes := []*cartao{devolvido, esperando}
	if temVaga(cartoes, e, 1) {
		t.Fatal("o QA devia estar reservado para o card devolvido")
	}
	if got := proxima(devolvido); got != 1 {
		t.Fatalf("o devolvido devia voltar para o QA, vai para %d", got)
	}
	devolvido.Volta = 0
	if !temVaga(cartoes, e, 1) {
		t.Fatal("sem devolução, o QA tem vaga")
	}
}

func TestTravasDeRevisaoEDeLiberacao(t *testing.T) {
	e := &esteira{Projeto: "p", Etapas: []etapa{{Papel: "QA", Revisao: true}, {Papel: "Entregador", Liberar: true}}}
	qa := &cartao{Projeto: "p", Etapa: 0}
	if podeConcluir(e, qa) {
		t.Fatal("QA sem revisão aprovada não pode concluir")
	}
	qa.Aprovado = true
	if !podeConcluir(e, qa) {
		t.Fatal("QA com revisão aprovada conclui")
	}
	entrega := &cartao{Projeto: "p", Etapa: 1}
	if liberado(e, entrega) {
		t.Fatal("Entregador não começa sem o dev liberar")
	}
	entrega.Liberado = true
	if !liberado(e, entrega) {
		t.Fatal("Entregador liberado começa")
	}
}

func TestEditarEtapaMantemAsTravas(t *testing.T) {
	a := &app{dataDir: t.TempDir(), cfg: config{Esteiras: []esteira{{Projeto: "p", Etapas: []etapa{{Papel: "QA", Revisao: true, Liberar: true}}}}}}
	a.edicao = &edicao{etapa: 0, limite: "1", papel: "QA", instrucoes: "teste"}
	if err := a.salvarEtapa(); err != nil {
		t.Fatal(err)
	}
	if et := a.cfg.Esteiras[0].Etapas[0]; !et.Revisao || !et.Liberar {
		t.Fatalf("o lápis apagou as travas: %+v", et)
	}
}

func TestPedidoRevisaoIgualAoDoLich(t *testing.T) {
	threads := []threadPR{{
		ID: "PRRT_x", Path: "db/V12.sql", Linha: 5, URL: "https://github.com/o/r/pull/561#discussion_r1",
		Comentarios: []comentarioPR{{Autor: "revisor", Texto: "**[HIGH] V12 colide**\n\nA main já tem V12."}},
	}}
	quer := `<lich-notification version="1" kind="request" topic="review-thread" pr="561" branch="feat/ABC-7">
  <summary>Tratar 1 thread de revisão</summary>
  <item path="db/V12.sql" lines="5" id="PRRT_x">**[HIGH] V12 colide**

  A main já tem V12.</item>
  <prompt>Thread de revisão no pull request #561 (feat/ABC-7), db/V12.sql:5:
  Id da thread: PRRT_x
  https://github.com/o/r/pull/561#discussion_r1

  - @revisor: **[HIGH] V12 colide**

    A main já tem V12.

  Passe por cada thread. A que pede uma mudança: faça, faça commit e chame mark_thread_fixed com o id dessa thread e o commit, e o lich resolve a thread e responde no GitHub quando esse commit chegar por push. A que faz uma pergunta ou levanta um ponto para discutir com o time: não mude nada por ela e traga para mim com a sua opinião. Nunca responda nem resolva uma thread no GitHub você mesmo.</prompt>
  </lich-notification>`
	if got := pedidoRevisao(561, "feat/ABC-7", threads); got != quer {
		t.Fatalf("pedido diferente do lich:\n%s", got)
	}
}

func TestPedidoRevisaoIncluiRevisaoSemThread(t *testing.T) {
	got := pedidoRevisao(568, "feat/ABC-8", []threadPR{{Geral: true, ID: "PRR_1", URL: "u",
		Comentarios: []comentarioPR{{Autor: "rev", Texto: "Falta a opção T"}}}})
	for _, quer := range []string{`<item review="PRR_1">Falta a opção T</item>`, "sem mark_thread_fixed", "@rev: Falta a opção T"} {
		if !strings.Contains(got, quer) {
			t.Fatalf("falta %q em:\n%s", quer, got)
		}
	}
}

func TestArquivarGuardaOCardEDesarquivarVoltaParaAEtapa(t *testing.T) {
	wt := t.TempDir()
	// Limite 1 with another card running keeps the one coming back queued,
	// so the test needs no session.
	a := &app{dataDir: t.TempDir(), cfg: config{Esteiras: []esteira{{Projeto: "p", Etapas: []etapa{{}, {Limite: 1}}}}}}
	c := &cartao{Projeto: "p", ID: "ABC-1", Etapa: 1, Path: wt, Sessoes: map[int]string{1: "s1"}}
	a.cartoes = []*cartao{c, {Projeto: "p", ID: "ABC-2", Etapa: 1}}

	a.arquivar(context.Background(), c, nil)

	b := &app{dataDir: a.dataDir, cfg: a.cfg, cartoes: a.cartoes}
	b.carregarArquivados()
	if len(b.cartoes) != 1 || !b.arquivado("p|ABC-1") {
		t.Fatalf("cartoes %v arquivados %v", b.cartoes, b.arquivados)
	}
	if _, err := os.Stat(wt); err != nil {
		t.Fatalf("worktree: %v", err)
	}

	b.desarquivar(context.Background(), "p|ABC-1")

	volta := b.cartao("p|ABC-1")
	if volta == nil || volta.Etapa != 1 || !volta.Pendente || volta.Sessoes[1] != "s1" || b.arquivado("p|ABC-1") {
		t.Fatalf("volta %+v arquivados %v", volta, b.arquivados)
	}
}

func TestVoltarArquivadoSoVoltaSeAFonteAindaLista(t *testing.T) {
	for _, tc := range []struct {
		fonte  string
		volta  bool
		tomado bool
	}{
		{`echo '[{"id":"ABC-1"}]'`, true, false},
		{`echo '[{"id":"ABC-9"}]'`, false, true},
	} {
		a := &app{dataDir: t.TempDir(), prontos: make(chan func()),
			cfg: config{Esteiras: []esteira{{Projeto: "p", Fonte: tc.fonte, Etapas: []etapa{{Limite: 1}}}}}}
		c := &cartao{Projeto: "p", ID: "ABC-1"}
		a.arquivados = []*cartao{c}
		a.cartoes = []*cartao{{Projeto: "p", ID: "ABC-2"}}

		a.voltarArquivado(context.Background(), "p|ABC-1")
		(<-a.prontos)()

		if (a.cartao("p|ABC-1") != nil) != tc.volta || (a.tomado == c) != tc.tomado || a.arquivado("p|ABC-1") == tc.volta {
			t.Fatalf("%s: cartoes %v tomado %v arquivados %v", tc.fonte, a.cartoes, a.tomado, a.arquivados)
		}
	}
}

func TestAgruparPorEpicoJuntaOsFilhosSobOEpico(t *testing.T) {
	e := &pai{ID: "E-1", Titulo: "Épico"}
	f := &pai{ID: "E-2", Titulo: "Fora da fila"}
	blocos := agruparPorEpico([]item{
		{ID: "A-1"},
		{ID: "A-2", Pai: e},
		{ID: "E-1", Titulo: "Épico"},
		{ID: "A-3", Pai: f},
		{ID: "A-4", Pai: e},
	})
	var got []string
	for _, b := range blocos {
		s := ""
		if b.Epico != nil {
			s = b.Epico.ID + "["
			if b.Item != nil {
				s += "*"
			}
			for _, x := range b.Filhos {
				s += " " + x.ID
			}
			s += "]"
		} else {
			s = b.Item.ID
		}
		got = append(got, s)
	}
	if want := "A-1,E-1[* A-2 A-4],E-2[ A-3]"; strings.Join(got, ",") != want {
		t.Fatalf("got %s, want %s", strings.Join(got, ","), want)
	}
}

func TestOcultarEpicoLevaOsFilhos(t *testing.T) {
	a := &app{dataDir: t.TempDir(), cfg: config{Esteiras: []esteira{{Projeto: "p"}}}}
	a.carregarOcultos()
	a.ocultar("E-1", true)
	filho := item{ID: "A-1", Pai: &pai{ID: "E-1"}}
	outro := item{ID: "A-2", Pai: &pai{ID: "E-2"}}
	if !a.demandaOculta("p", item{ID: "E-1"}) || !a.demandaOculta("p", filho) || a.demandaOculta("p", outro) {
		t.Fatal("ocultar o épico deve ocultar só ele e os filhos dele")
	}
}

func TestRetomarSessaoApagaOMotivoAntigoDoStatus(t *testing.T) {
	wt := t.TempDir()
	os.WriteFile(filepath.Join(wt, statusFile), []byte("build bloqueado\n"), 0o644)
	c := &cartao{Projeto: "p", ID: "ABC-1", ExecutorID: "s1", Path: wt, Aguardando: true, Motivo: "build bloqueado"}
	a := &app{cartoes: []*cartao{c}}

	a.onStatus(context.Background(), extension.SessionStatusData{ID: "s1", State: "busy"})

	if c.Aguardando || lerStatus(wt) != "" {
		t.Fatalf("aguardando %v status %q", c.Aguardando, lerStatus(wt))
	}
}

func TestBugPassaNaFrenteNaFilaDaEtapa(t *testing.T) {
	agora := time.Now()
	cartoes := []*cartao{
		{Projeto: "p", ID: "A-1", Etapa: 2, Pendente: true, Entrada: agora},
		{Projeto: "p", ID: "BUG-1", Etapa: 2, Pendente: true, Entrada: agora.Add(time.Minute), Destaque: true},
		{Projeto: "p", ID: "A-2", Etapa: 2, Entrada: agora.Add(time.Hour)},
	}
	var ids []string
	for _, c := range daColuna(cartoes, "p", 2) {
		ids = append(ids, c.ID)
	}
	if got := strings.Join(ids, ","); got != "A-2,BUG-1,A-1" {
		t.Fatalf("ordem %s", got)
	}
}

func TestRevisaoDoPRNoCardConcluidoEsperaVoce(t *testing.T) {
	cat, _ := i18n.OpenDir(".")
	a := &app{cat: cat, lang: i18n.FromEnv(), cfg: config{Esteiras: []esteira{{Projeto: "p", Etapas: []etapa{{Papel: "Dev"}}}}}}
	feito := &cartao{Projeto: "p", ID: "A-1", Etapa: 1}
	revisar := &cartao{Projeto: "p", ID: "A-2", Etapa: 1, threads: []threadPR{{Geral: true}}}
	a.cartoes = []*cartao{feito, revisar}

	if es := a.esperas(); len(es) != 1 || es[0] != revisar {
		t.Fatalf("esperas %v", es)
	}
	if a.corDoCard(revisar, true) != corBug {
		t.Fatal("card concluído com revisão aberta deve ficar vermelho")
	}
}

func TestPerguntaRespondidaMarcaOArquivadoEVoltaComOAviso(t *testing.T) {
	cat, _ := i18n.OpenDir(".")
	a := &app{dataDir: t.TempDir(), cat: cat, lang: i18n.FromEnv(), prontos: make(chan func()),
		cfg: config{Esteiras: []esteira{{Projeto: "p", Fonte: "echo '[]'", Respostas: "echo A-1 #", Etapas: []etapa{{Limite: 1}}}}}}
	respondido := &cartao{Projeto: "p", ID: "A-1", Perguntado: time.Now()}
	esperando := &cartao{Projeto: "p", ID: "A-2", Perguntado: time.Now()}
	a.arquivados = []*cartao{respondido, esperando}
	a.cartoes = []*cartao{{Projeto: "p", ID: "A-3"}}

	a.buscarLento(context.Background())
	(<-a.prontos)()

	if !respondido.Respondido || esperando.Respondido {
		t.Fatalf("respondido %v esperando %v", respondido.Respondido, esperando.Respondido)
	}
	a.desarquivar(context.Background(), "p|A-1")
	if respondido.Pedido == "" || !respondido.Perguntado.IsZero() || respondido.Respondido {
		t.Fatalf("voltou %+v", respondido)
	}
}

func TestIniciarCardArquivadoNaoDuplica(t *testing.T) {
	a := &app{dataDir: t.TempDir(), prontos: make(chan func()),
		cfg: config{Esteiras: []esteira{{Projeto: "p", Fonte: "echo '[]'", Etapas: []etapa{{}}}}}}
	c := &cartao{Projeto: "p", ID: "A-1"}
	a.arquivados = []*cartao{c}

	a.iniciar(context.Background(), "A-1")
	(<-a.prontos)()

	if a.cartao("p|A-1") != nil || !a.arquivado("p|A-1") {
		t.Fatalf("cartoes %v arquivados %v", a.cartoes, a.arquivados)
	}
}

func TestArquivadosSeguemASprintEscolhida(t *testing.T) {
	a := &app{cfg: config{Esteiras: []esteira{{Projeto: "p"}}}}
	a.fila = []item{{ID: "A-2", Grupo: "S2"}}
	a.arquivados = []*cartao{
		{Projeto: "p", ID: "A-1", Grupo: "S1"},
		{Projeto: "p", ID: "A-2"},
		{Projeto: "p", ID: "A-3", Grupo: "S2"},
	}
	ids := func(ativo string) string {
		var s []string
		for _, c := range a.arquivadosVisiveis(ativo) {
			s = append(s, c.ID)
		}
		return strings.Join(s, ",")
	}
	if got := ids("S2"); got != "A-2,A-3" {
		t.Fatalf("S2: %s", got)
	}
	if got := ids(todosGrupos); got != "A-1,A-2,A-3" {
		t.Fatalf("todas: %s", got)
	}
}

func TestFilhoSemSprintHerdaASprintDoEpico(t *testing.T) {
	e := &pai{ID: "E-1"}
	fila := herdarGrupo([]item{
		{ID: "E-1", Grupo: "S2"},
		{ID: "A-1", Pai: e},
		{ID: "A-2", Pai: e, Grupo: "S1"},
		{ID: "A-3", Pai: &pai{ID: "E-9"}},
	})
	var got []string
	for _, it := range fila {
		got = append(got, it.ID+"="+it.Grupo)
	}
	if want := "E-1=S2,A-1=S2,A-2=S1,A-3="; strings.Join(got, ",") != want {
		t.Fatalf("got %s", strings.Join(got, ","))
	}
}

func TestArquivadoSemSprintSegueASprintDoEpico(t *testing.T) {
	a := &app{cfg: config{Esteiras: []esteira{{Projeto: "p"}}}}
	e := &pai{ID: "E-1"}
	a.fila = []item{{ID: "E-1", Grupo: "S2"}, {ID: "A-1", Pai: e}}
	a.arquivados = []*cartao{{Projeto: "p", ID: "A-1"}}
	if got := a.arquivadosVisiveis("S2"); len(got) != 1 {
		t.Fatalf("arquivados em S2: %v", got)
	}
}

func TestBugLivreIniciaSozinhoQuandoLigado(t *testing.T) {
	a := &app{cfg: config{Esteiras: []esteira{{Projeto: "p", IniciarDestaque: true}}},
		ocultos: map[string]bool{"p|B-3": true}}
	a.fila = []item{
		{ID: "B-1", Destaque: true}, {ID: "A-1"}, {ID: "B-2", Destaque: true},
		{ID: "B-3", Destaque: true}, {ID: "B-4", Destaque: true},
	}
	a.cartoes = []*cartao{{Projeto: "p", ID: "B-2"}}
	a.arquivados = []*cartao{{Projeto: "p", ID: "B-4"}}
	if got := strings.Join(a.destaquesLivres(), ","); got != "B-1" {
		t.Fatalf("ligado: %s", got)
	}
	a.cfg.Esteiras[0].IniciarDestaque = false
	if got := a.destaquesLivres(); len(got) != 0 {
		t.Fatalf("desligado: %v", got)
	}
}

func TestBranchNovaNasceDaBaseAtualizadaDoRemoto(t *testing.T) {
	git := func(dir string, args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	raiz := t.TempDir()
	remoto, local := filepath.Join(raiz, "remoto"), filepath.Join(raiz, "local")
	git(raiz, "init", "-q", "-b", "main", remoto)
	git(remoto, "commit", "-q", "--allow-empty", "-m", "um")
	git(raiz, "clone", "-q", remoto, local)
	git(local, "checkout", "-q", "-b", "feat/outra")
	git(local, "commit", "-q", "--allow-empty", "-m", "da outra")
	git(remoto, "commit", "-q", "--allow-empty", "-m", "dois")

	if err := criarBranch(context.Background(), local, "feat/X-1", "origin", "main"); err != nil {
		t.Fatal(err)
	}
	if got, want := git(local, "rev-parse", "feat/X-1"), git(remoto, "rev-parse", "main"); got != want {
		t.Fatalf("feat/X-1 em %s, main do remoto em %s", got, want)
	}
	// A branch that exists keeps its work.
	git(local, "commit", "-q", "--allow-empty", "-m", "mais")
	antes := git(local, "rev-parse", "feat/outra")
	if err := criarBranch(context.Background(), local, "feat/outra", "origin", "main"); err != nil {
		t.Fatal(err)
	}
	if git(local, "rev-parse", "feat/outra") != antes {
		t.Fatal("branch existente mudou")
	}
}

func TestCardQueNuncaAbriuSessaoTentaDeNovo(t *testing.T) {
	a := &app{cfg: config{Esteiras: []esteira{{Projeto: "p", Etapas: []etapa{{}, {Liberar: true}}}}}}
	a.cartoes = []*cartao{
		{Projeto: "p", ID: "FALHOU", Aguardando: true, Motivo: "erro"},
		{Projeto: "p", ID: "RODANDO", ExecutorID: "s1"},
		{Projeto: "p", ID: "NA-FILA", Pendente: true},
		{Projeto: "p", ID: "ABRINDO", abrindo: true},
		{Projeto: "p", ID: "SEGURA", Etapa: 1},
		{Projeto: "p", ID: "CONCLUIDO", Etapa: 2},
	}
	var got []string
	for _, c := range a.semSessao() {
		got = append(got, c.ID)
	}
	if strings.Join(got, ",") != "FALHOU" {
		t.Fatalf("got %v", got)
	}
}

func TestBugTiradoDaEsteiraNaoVoltaSozinho(t *testing.T) {
	a := &app{dataDir: t.TempDir(), cfg: config{Esteiras: []esteira{{Projeto: "p", IniciarDestaque: true}}}}
	a.carregarOcultos()
	a.fila = []item{{ID: "B-1", Destaque: true}}
	a.marcarTirado("p|B-1")

	a.carregarOcultos()
	if got := a.destaquesLivres(); len(got) != 0 {
		t.Fatalf("voltou: %v", got)
	}
	if a.demandaOculta("p", a.fila[0]) {
		t.Fatal("tirado não deve sumir da lateral")
	}
}

func TestCardConcluidoBloqueadoNaFonteEsperaVoce(t *testing.T) {
	cat, _ := i18n.OpenDir(".")
	a := &app{dataDir: t.TempDir(), cat: cat, lang: i18n.FromEnv(), prontos: make(chan func()),
		cfg: config{Esteiras: []esteira{{Projeto: "p", Fonte: "echo '[]'", Bloqueados: "echo A-2 #", Etapas: []etapa{{Papel: "Dev"}}}}}}
	feito := &cartao{Projeto: "p", ID: "A-1", Etapa: 1}
	bloqueado := &cartao{Projeto: "p", ID: "A-2", Etapa: 1}
	a.cartoes = []*cartao{feito, bloqueado}

	a.buscarLento(context.Background())
	(<-a.prontos)()

	if es := a.esperas(); len(es) != 1 || es[0] != bloqueado {
		t.Fatalf("esperas %v", es)
	}
	if a.corDoCard(bloqueado, true) != corBug || a.corDoCard(feito, true) == corBug {
		t.Fatal("só o card bloqueado fica vermelho")
	}
}

func TestTratarBloqueioLevaOCardAoDevComOPedido(t *testing.T) {
	cat, _ := i18n.OpenDir(".")
	a := &app{dataDir: t.TempDir(), cat: cat, lang: i18n.FromEnv(),
		cfg: config{Esteiras: []esteira{{Projeto: "p", Origem: "YouTrack", TratarRevisao: "Dev",
			Etapas: []etapa{{Papel: "Plano"}, {Papel: "Dev", Limite: 1}, {Papel: "QA"}}}}}}
	ocupado := &cartao{Projeto: "p", ID: "A-9", Etapa: 1}
	c := &cartao{Projeto: "p", ID: "A-1", Etapa: 3, bloqueado: true}
	a.cartoes = []*cartao{ocupado, c}

	a.tratarBloqueio(context.Background(), c)

	if c.Etapa != 1 || c.bloqueado || !strings.Contains(c.Pedido, "YouTrack") || c.Volta != 0 {
		t.Fatalf("%+v", c)
	}
}

func TestCardSendoTratadoNaoPedeAtencao(t *testing.T) {
	cat, _ := i18n.OpenDir(".")
	a := &app{dataDir: t.TempDir(), cat: cat, lang: i18n.FromEnv(),
		cfg: config{Esteiras: []esteira{{Projeto: "p", Origem: "YouTrack", TratarRevisao: "Dev",
			Etapas: []etapa{{Papel: "Dev", Limite: 1}, {Papel: "QA"}}}}}}
	ocupado := &cartao{Projeto: "p", ID: "A-9"}
	revisao := &cartao{Projeto: "p", ID: "A-1", Etapa: 2, threads: []threadPR{{Geral: true, Comentarios: []comentarioPR{{"r", "ajustar"}}}}, pr: &extension.PullRequest{Number: 1}}
	a.cartoes = []*cartao{ocupado, revisao}

	a.tratarRevisao(context.Background(), revisao)

	if revisao.Etapa != 0 || a.espera(revisao) != nil || a.corDoCard(revisao, false) == corBug {
		t.Fatalf("card em tratamento ainda pede atenção: %+v", revisao)
	}
}

func TestBranchNovaNasceDoRemotoConfigurado(t *testing.T) {
	git := func(dir string, args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	raiz := t.TempDir()
	fork, upstream, local := filepath.Join(raiz, "fork"), filepath.Join(raiz, "upstream"), filepath.Join(raiz, "local")
	git(raiz, "init", "-q", "-b", "main", upstream)
	git(upstream, "commit", "-q", "--allow-empty", "-m", "um")
	git(raiz, "clone", "-q", upstream, fork)
	git(raiz, "clone", "-q", fork, local)
	git(local, "remote", "add", "upstream", upstream)
	git(upstream, "commit", "-q", "--allow-empty", "-m", "só no upstream")

	e := esteira{Remoto: "upstream"}
	if err := criarBranch(context.Background(), local, "feat/X-1", e.remoto(), "main"); err != nil {
		t.Fatal(err)
	}
	if got, want := git(local, "rev-parse", "feat/X-1"), git(upstream, "rev-parse", "main"); got != want {
		t.Fatalf("feat/X-1 em %s, main do upstream em %s", got, want)
	}
	if (&esteira{}).remoto() != "origin" {
		t.Fatal("sem remoto configurado, origin")
	}
}

func TestLateralUsaOsNomesDoConfig(t *testing.T) {
	cat, _ := i18n.OpenDir(".")
	a := &app{cat: cat, lang: i18n.FromEnv(), cfg: config{Esteiras: []esteira{{Projeto: "p"}}}}
	neutro := a.nomeDestaque()
	if neutro == "" || neutro == "Bugs" || strings.Contains(a.t("sidebar.hideGroup", i18n.Args{"group": a.nomeGrupo()}), "sprint") {
		t.Fatalf("sem config, nomes neutros: %q, %q", neutro, a.nomeGrupo())
	}
	a.cfg.Esteiras[0].NomeGrupo, a.cfg.Esteiras[0].NomeDestaque = "sprint", "Bugs"
	if a.nomeDestaque() != "Bugs" || !strings.Contains(a.t("sidebar.hideGroup", i18n.Args{"group": a.nomeGrupo()}), "sprint") {
		t.Fatalf("com config: %q, %q", a.nomeDestaque(), a.nomeGrupo())
	}
}

// A queue fetched for one flow lands after the person opened another tab: its
// demands are not that tab's, and none of them starts there.
func TestFilaDeOutraEsteiraNaoIniciaDestaque(t *testing.T) {
	a := &app{dataDir: t.TempDir(), ocultos: map[string]bool{}, cfg: config{Esteiras: []esteira{
		{Projeto: "log", IniciarDestaque: true},
		{Projeto: "cdoc", IniciarDestaque: true},
	}}}
	a.receberFila("log", []item{{ID: "LOG-1", Titulo: "bug", Destaque: true}}, nil)
	a.ativa = 1
	if ids := a.destaquesLivres(); len(ids) != 0 {
		t.Fatalf("a aba cdoc iniciaria %v, da fila do log", ids)
	}
	if fila := a.filaAtual(); len(fila) != 0 {
		t.Fatalf("a aba cdoc mostra a fila do log: %v", fila)
	}
	a.ativa = 0
	if ids := a.destaquesLivres(); len(ids) != 1 || ids[0] != "LOG-1" {
		t.Fatalf("a aba log deveria iniciar LOG-1, iniciaria %v", ids)
	}
}

// A bug's branch is a fix; any other demand's, a feat.
func TestWorktreeDoBugEhFix(t *testing.T) {
	if got := expandir("{tipo}/{id}", &cartao{ID: "LOG-1", Destaque: true}); got != "fix/LOG-1" {
		t.Fatalf("bug: %q", got)
	}
	if got := expandir("{tipo}/{id}", &cartao{ID: "LOG-2"}); got != "feat/LOG-2" {
		t.Fatalf("evolução: %q", got)
	}
}

// Each project keeps its own instructions for a role of the same name.
func TestPapelEhDoProjeto(t *testing.T) {
	a := &app{dataDir: t.TempDir(), cfg: config{Esteiras: []esteira{
		{Projeto: "log", Etapas: []etapa{{Papel: "Dev"}}},
		{Projeto: "agro", Etapas: []etapa{{Papel: "Dev"}}},
	}}}
	a.edicao = &edicao{etapa: 0, limite: "0", papel: "Dev", instrucoes: "do log"}
	if err := a.salvarEtapa(); err != nil {
		t.Fatal(err)
	}
	a.ativa = 1
	if instr, _ := a.lerPapel("Dev"); instr != "" {
		t.Fatalf("o agro leu o Dev do log: %q", instr)
	}
	a.edicao = &edicao{etapa: 0, limite: "0", papel: "Dev", instrucoes: "do agro"}
	if err := a.salvarEtapa(); err != nil {
		t.Fatal(err)
	}
	a.ativa = 0
	if instr, _ := a.lerPapel("Dev"); instr != "do log" {
		t.Fatalf("o Dev do log virou %q", instr)
	}
	if casa, _ := a.prepararPapelDe("agro", "Dev"); !strings.Contains(casa, "agro") {
		t.Fatalf("a etapa do agro abriria em %q", casa)
	}
}

// Roles saved before they were per project go to every project once.
func TestPapeisAntigosVaoParaCadaProjeto(t *testing.T) {
	a := &app{dataDir: t.TempDir(), cfg: config{Esteiras: []esteira{{Projeto: "log"}, {Projeto: "agro"}}}}
	antigo := filepath.Join(a.dataDir, "papeis", "dev")
	os.MkdirAll(antigo, 0o755)
	os.WriteFile(filepath.Join(antigo, arquivoInstrucoes), []byte("dev"), 0o644)
	os.WriteFile(filepath.Join(antigo, arquivoMemoria), []byte("lembra"), 0o644)
	a.migrarPapeis()
	for _, p := range []string{"log", "agro"} {
		i, err := os.ReadFile(filepath.Join(a.casaDoPapelDe(p, "dev"), arquivoInstrucoes))
		m, _ := os.ReadFile(filepath.Join(a.casaDoPapelDe(p, "dev"), arquivoMemoria))
		if err != nil || string(i) != "dev" || string(m) != "lembra" {
			t.Fatalf("%s: %q %q %v", p, i, m, err)
		}
	}
	os.WriteFile(filepath.Join(a.casaDoPapelDe("log", "dev"), arquivoInstrucoes), []byte("editado"), 0o644)
	a.migrarPapeis()
	if i, _ := os.ReadFile(filepath.Join(a.casaDoPapelDe("log", "dev"), arquivoInstrucoes)); string(i) != "editado" {
		t.Fatalf("a migração sobrescreveu o papel do projeto: %q", i)
	}
}

// In the one-screen view each project's lane answers for its own project: its
// handlers and keys carry the lane, and an event from it opens that flow.
func TestFaixaLevaOEventoParaOProjetoDela(t *testing.T) {
	a := &app{cfg: config{Esteiras: []esteira{{Projeto: "log"}, {Projeto: "agro"}, {Projeto: "cdoc"}}}}
	no := extension.Box.New(extension.BoxProps{},
		extension.Button.New(extension.ButtonProps{Text: "ir", OnPress: "start:AGRO-1"}),
		extension.SortableList.New(extension.SortableListProps{Group: "board", OnMove: "move:0"}).WithKey("etapa-0"))
	raw, _ := json.Marshal(escopo(no, 1))
	for _, quer := range []string{`"onPress":"@1/start:AGRO-1"`, `"onMove":"@1/move:0"`, `"group":"@1/board"`, `"key":"@1/etapa-0"`, `"text":"ir"`} {
		if !strings.Contains(string(raw), quer) {
			t.Fatalf("sem %s em %s", quer, raw)
		}
	}
	ev := a.daFaixa(extension.EventData{Handler: "@1/start:AGRO-1"})
	if ev.Handler != "start:AGRO-1" || a.ativa != 1 {
		t.Fatalf("evento %q na esteira %d", ev.Handler, a.ativa)
	}
	if ev := a.daFaixa(extension.EventData{Handler: "refresh"}); ev.Handler != "refresh" || a.ativa != 1 {
		t.Fatalf("evento sem faixa mudou: %q %d", ev.Handler, a.ativa)
	}
}

// A fetch answers in its own flow, whatever tab is open when it lands.
func TestNaEsteiraVoltaParaAAbaAberta(t *testing.T) {
	a := &app{cfg: config{Esteiras: []esteira{{Projeto: "log"}, {Projeto: "cdoc"}}}, ativa: 1}
	visto := ""
	a.naEsteira("log", func() { visto = a.esteira().Projeto })
	if visto != "log" || a.ativa != 1 {
		t.Fatalf("rodou em %q e deixou a aba %d", visto, a.ativa)
	}
}

// A card that has a worktree goes on in its branch in every stage, even when
// the flow would name a new one differently now: a bug started as feat/ before
// {tipo} stays feat/.
func TestCardComWorktreeSegueNaBranchDele(t *testing.T) {
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"commit", "-q", "--allow-empty", "-m", "um"}, {"switch", "-q", "-c", "feat/CDOC-1"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	e := &esteira{Worktree: "{tipo}/{id}"}
	c := &cartao{ID: "CDOC-1", Destaque: true, Path: dir}
	if got := worktreeDoCartao(context.Background(), e, c); got != "feat/CDOC-1" {
		t.Fatalf("worktree = %q", got)
	}
	c.Path = ""
	if got := worktreeDoCartao(context.Background(), e, c); got != "fix/CDOC-1" {
		t.Fatalf("card novo: %q", got)
	}
}

// On the one board a column is every flow's stage of that position: a drop
// past a shorter flow's last stage is its done.
func TestQuadroUnicoMoveParaAEtapaDoProjetoDoCard(t *testing.T) {
	a := &app{cfg: config{UmaTela: true, Esteiras: []esteira{
		{Projeto: "log", Etapas: []etapa{{Papel: "P"}, {Papel: "D"}, {Papel: "Q"}, {Papel: "E"}}},
		{Projeto: "agro", Etapas: []etapa{{Papel: "P"}, {Papel: "D"}}},
	}}}
	curto, longo := &cartao{Projeto: "agro"}, &cartao{Projeto: "log"}
	for _, caso := range []struct {
		c          *cartao
		j, destino int
	}{{curto, 1, 1}, {curto, 2, 2}, {curto, 4, 2}, {longo, 2, 2}, {longo, 4, 4}} {
		if got := a.destinoUnico(caso.c, caso.j); got != caso.destino {
			t.Errorf("%s na coluna %d: etapa %d, queria %d", caso.c.Projeto, caso.j, got, caso.destino)
		}
	}
	ev := semMarca(extension.EventData{Key: "@1/agro|AGRO-1", Order: []string{"@0/log|LOG-1", "@1/agro|AGRO-1"}})
	if ev.Key != "agro|AGRO-1" || ev.Order[0] != "log|LOG-1" {
		t.Fatalf("chaves com marca: %q %v", ev.Key, ev.Order)
	}
}

// With ocultarVazios, the sidebar leaves out a project with nothing to start
// and nothing archived.
func TestLateralEscondeProjetoVazio(t *testing.T) {
	a := &app{}
	vazio, comDemanda, comArquivado := conteudoLateral{}, conteudoLateral{itens: 1}, conteudoLateral{arquivados: 1}
	if !a.mostrarSecao(vazio) {
		t.Fatal("sem a opção, o projeto vazio some")
	}
	a.cfg.OcultarVazios = true
	if a.mostrarSecao(vazio) || !a.mostrarSecao(comDemanda) || !a.mostrarSecao(comArquivado) {
		t.Fatal("com a opção, só o projeto vazio some")
	}
}

// On the one screen each project keeps its own sprint: picking one in a
// project's section leaves the others as they were.
func TestUmaTelaGuardaASprintDeCadaProjeto(t *testing.T) {
	a := &app{cfg: config{UmaTela: true, Esteiras: []esteira{{Projeto: "log"}, {Projeto: "cdoc"}}}}
	a.onEvent(context.Background(), extension.EventData{Handler: extension.Handler(marcaFaixa(1) + onGroup + "2026 - 12/2")})
	if a.ativa = 1; a.grupoEscolhido() != "2026 - 12/2" {
		t.Fatalf("cdoc: %q", a.grupoEscolhido())
	}
	if a.ativa = 0; a.grupoEscolhido() != "" {
		t.Fatalf("log mudou para %q", a.grupoEscolhido())
	}
}

// A stage whose session lich no longer lists may be asleep in lich's sidebar:
// opening the card does not start a second session of it, which would begin
// from nothing. The card offers a new one instead.
func TestSessaoForaDoArNaoAbreOutra(t *testing.T) {
	cat, err := i18n.OpenDir(".")
	if err != nil {
		t.Fatal(err)
	}
	a := &app{cat: cat, lang: i18n.FromEnv(), cfg: config{Esteiras: []esteira{{Projeto: "p", Etapas: []etapa{{Papel: "Planejador"}}}}}}
	c := &cartao{Projeto: "p", ID: "LOG-1", Sessoes: map[int]string{0: "dormindo"}}
	a.focar(context.Background(), c)
	if c.abrindo {
		t.Fatal("abriu outra sessão")
	}
	if p := a.espera(c); p == nil || p.acao != extension.Handler(onRedo+c.key()) {
		t.Fatalf("pedido: %+v", p)
	}
}

// A card waiting to enter a stage you release asks for it naming that stage,
// and only once the stage has room: before that it is just in line.
func TestLiberarSoComVagaENomeiaAEtapa(t *testing.T) {
	cat, err := i18n.OpenDir(".")
	if err != nil {
		t.Fatal(err)
	}
	etapas := []etapa{{Papel: "Dev"}, {Papel: "QA", Liberar: true, Limite: 1}, {Papel: "Entregador"}}
	a := &app{cat: cat, lang: i18n.FromEnv(), cfg: config{Esteiras: []esteira{{Projeto: "p", Etapas: etapas}}}}
	volta := &cartao{Projeto: "p", ID: "LOG-2", Etapa: 1, Pendente: true}
	rodando := &cartao{Projeto: "p", ID: "LOG-1", Etapa: 1}
	a.cartoes = []*cartao{rodando, volta}
	if p := a.espera(volta); p != nil {
		t.Fatalf("QA ocupado e pediu: %+v", p)
	}
	a.cartoes = []*cartao{volta}
	if p := a.espera(volta); p == nil || !strings.Contains(p.texto, "QA") {
		t.Fatalf("pedido: %+v", p)
	}
}
