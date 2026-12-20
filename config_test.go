package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/lichdotdev/lich/extension/i18n"
)

func TestBuscaDoYouTrackComChavesEMeus(t *testing.T) {
	y := youtrack{Projeto: "LOG", Campo: "Fila", AFazer: "TO DO", Atribuido: "Atribuído"}
	if got, want := y.busca(), "project: LOG and Fila: {TO DO} and has: -Atribuído"; got != want {
		t.Fatalf("busca = %q, quero %q", got, want)
	}
	y.Meus = true
	if got, want := y.busca(), "project: LOG and Fila: {TO DO} and (Atribuído: me or has: -Atribuído)"; got != want {
		t.Fatalf("com meus = %q, quero %q", got, want)
	}
}

func TestYouTrackEscreveOsComandosDaEsteira(t *testing.T) {
	y := youtrack{URL: "https://yt.exemplo.com", Projeto: "ABC", Campo: "State", AFazer: "Open", Concluido: "Done", Bloqueado: "Blocked", Atribuido: "Assignee", Grupo: "Sprint", Board: "1-2", CampoDestaque: "Type", ValorDestaque: "Bug"}
	var e esteira
	y.aplicar(&e, "/x")
	for nome, got := range map[string]string{"fonte": e.Fonte, "grupos": e.Grupos, "detalhe": e.Detalhe, "encerrados": e.Encerrados, "bloqueados": e.Bloqueados, "respostas": e.Respostas} {
		if !strings.HasPrefix(got, "sh '/x/youtrack") || !strings.Contains(got, "'https://yt.exemplo.com'") {
			t.Fatalf("%s = %q", nome, got)
		}
	}
	if !strings.Contains(e.Fonte, "'Sprint' 'Type' 'Bug'") || !strings.Contains(e.Bloqueados, "'State' 'Blocked'") {
		t.Fatalf("fonte %q, bloqueados %q", e.Fonte, e.Bloqueados)
	}
	y.Board, y.Bloqueado = "", ""
	y.aplicar(&e, "/x")
	if e.Grupos != "" || e.Bloqueados != "" {
		t.Fatalf("sem board nem bloqueado, sem comando: %q %q", e.Grupos, e.Bloqueados)
	}
}

func appComConfig(t *testing.T) *app {
	cat, _ := i18n.OpenDir(".")
	return &app{dataDir: t.TempDir(), cat: cat, lang: i18n.FromEnv(), prontos: make(chan func(), 1)}
}

func TestSalvarEsteiraGuardaOTokenForaDoConfig(t *testing.T) {
	a := appComConfig(t)
	a.fluxo = &rascunhoFluxo{indice: -1, tipo: fonteYouTrack, token: "segredo", e: esteira{Projeto: "p"},
		yt: youtrack{URL: "https://yt.exemplo.com/", Projeto: "ABC", Campo: "State", AFazer: "Open", Atribuido: "Assignee"}}
	if err := a.salvarFluxo(); err != nil {
		t.Fatal(err)
	}
	cfg, _ := os.ReadFile(filepath.Join(a.dataDir, "config.json"))
	if strings.Contains(string(cfg), "segredo") || !strings.Contains(string(cfg), "youtrack.sh") {
		t.Fatalf("config.json: %s", cfg)
	}
	if info, err := os.Stat(filepath.Join(a.dataDir, arquivoSegredos)); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("segredos.json: %v %v", info, err)
	}
	if !slices.Contains(a.ambiente(&a.cfg.Esteiras[0]), "YOUTRACK_TOKEN=segredo") {
		t.Fatal("o comando da esteira não recebe o token")
	}
}

func TestEditarEsteiraMantemEtapasECards(t *testing.T) {
	a := appComConfig(t)
	a.cfg.Esteiras = []esteira{{Projeto: "velho", Fonte: "x", Etapas: []etapa{{Papel: "Dev"}}}}
	a.cartoes = []*cartao{{Projeto: "velho", ID: "A"}}
	a.fluxo = &rascunhoFluxo{indice: 0, tipo: fonteComandos, e: esteira{Projeto: "novo", Fonte: "y"}}
	if err := a.salvarFluxo(); err != nil {
		t.Fatal(err)
	}
	if e := a.cfg.Esteiras[0]; e.Projeto != "novo" || len(e.Etapas) != 1 || e.Fonte != "y" {
		t.Fatalf("esteira: %+v", e)
	}
	if a.cartoes[0].Projeto != "novo" {
		t.Fatal("o card ficou no projeto antigo")
	}
	if err := a.excluirFluxo(); err == nil {
		t.Fatal("excluiu esteira com card")
	}
}

func TestCompletarEscolheOsCamposProvaveisDoProjeto(t *testing.T) {
	campos := []campoYT{
		{Nome: "Prioridade", Tipo: "enum", Valores: []string{"Alta", "Baixa"}},
		{Nome: "Fila", Tipo: "state", Valores: []string{"TO DO", "DOING", "DONE"}, Resolvidos: map[string]bool{"DONE": true}},
		{Nome: "Atribuído", Tipo: "user"},
		{Nome: "Type", Tipo: "enum", Valores: []string{"Task", "Bug"}},
	}
	var y youtrack
	y.completar(campos)
	if y.Campo != "Fila" || y.AFazer != "TO DO" || y.Concluido != "DONE" || y.Atribuido != "Atribuído" || y.CampoDestaque != "Type" || y.ValorDestaque != "Bug" {
		t.Fatalf("padrões: %+v", y)
	}
	// What the person chose and the project has stays.
	y = youtrack{Campo: "Fila", AFazer: "DOING", Bloqueado: "SUMIU", Grupo: "Sprint"}
	y.completar(campos)
	if y.AFazer != "DOING" || y.Bloqueado != "" || y.Grupo != "" {
		t.Fatalf("escolhas: %+v", y)
	}
}

func TestClienteYouTrackLeProjetosCamposEBoards(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"error_description":"Token inválido"}`))
			return
		}
		switch r.URL.Path {
		case "/api/users/me":
			w.Write([]byte(`{"login":"ana","fullName":"Ana Lima"}`))
		case "/api/admin/projects":
			w.Write([]byte(`[{"id":"0-1","name":"Logística","shortName":"LOG"},{"id":"0-2","name":"Velho","shortName":"OLD","archived":true}]`))
		case "/api/admin/projects/0-1/customFields":
			w.Write([]byte(`[{"field":{"name":"Fila","fieldType":{"id":"state[1]"}},"bundle":{"values":[{"name":"TO DO"},{"name":"DONE","isResolved":true},{"name":"X","archived":true}]}},
				{"field":{"name":"Atribuído","fieldType":{"id":"user[1]"}},"bundle":{}}]`))
		case "/api/admin/projects/0-2/customFields":
			w.Write([]byte(`[]`))
		case "/api/issues":
			if r.URL.Query().Get("query") != "project: OLD" {
				t.Errorf("busca da issue: %q", r.URL.Query().Get("query"))
			}
			w.Write([]byte(`[{"customFields":[{"projectCustomField":{"field":{"name":"State","fieldType":{"id":"state[1]"}},"bundle":{"values":[{"name":"Open"}]}}}]}]`))
		case "/api/agiles":
			w.Write([]byte(`[{"id":"145-36","name":"Logística"}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	ctx := context.Background()
	if _, err := novoClienteYT(srv.URL, "errado").eu(ctx); err == nil || !strings.Contains(err.Error(), "Token inválido") {
		t.Fatalf("token errado: %v", err)
	}
	c := novoClienteYT(srv.URL+"/", "tok")
	if nome, err := c.eu(ctx); err != nil || nome != "Ana Lima" {
		t.Fatalf("eu: %q %v", nome, err)
	}
	if ps, err := c.projetos(ctx); err != nil || len(ps) != 1 || ps[0].ShortName != "LOG" {
		t.Fatalf("projetos: %+v %v", ps, err)
	}
	cs, err := c.campos(ctx, "0-1", "LOG")
	if err != nil || len(cs) != 2 || cs[0].Tipo != "state" || len(cs[0].Valores) != 2 || !cs[0].Resolvidos["DONE"] || cs[1].Tipo != "user" {
		t.Fatalf("campos: %+v %v", cs, err)
	}
	// Without admin read on the project, its fields come from an issue.
	if cs, err := c.campos(ctx, "0-2", "OLD"); err != nil || len(cs) != 1 || cs[0].Nome != "State" || cs[0].Valores[0] != "Open" {
		t.Fatalf("campos pela issue: %+v %v", cs, err)
	}
	if bs, err := c.boards(ctx); err != nil || len(bs) != 1 || bs[0].ID != "145-36" {
		t.Fatalf("boards: %+v %v", bs, err)
	}
}
