package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lichdotdev/lich/extension"
)

func TestDeParaCriaEsteiraComEtapasDoModelo(t *testing.T) {
	a := appComConfig(t)
	log := youtrack{URL: "https://yt", Projeto: "LOG", ProjetoID: "0-6", Campo: "Fila", AFazer: "TO DO", Atribuido: "Atribuído"}
	a.cfg.Esteiras = []esteira{{Projeto: "loja", Base: "main", YouTrack: &log, Etapas: []etapa{{Papel: "Planejador"}, {Papel: "QA"}}}}
	agro := youtrack{URL: "https://yt", Projeto: "AGRO", ProjetoID: "0-9", Campo: "State", AFazer: "Open", Atribuido: "Assignee"}
	a.depara = &dePara{linhas: []*linhaPar{
		{projeto: "loja", indice: 0, yt: log},
		{projeto: "app-agro", indice: -1, yt: agro, copiarDe: "loja"},
		{projeto: "outro", indice: -1},
	}}
	if err := a.salvarDePara(); err != nil {
		t.Fatal(err)
	}
	if len(a.cfg.Esteiras) != 2 {
		t.Fatalf("esteiras: %+v", a.cfg.Esteiras)
	}
	e := a.cfg.Esteiras[1]
	if e.Projeto != "app-agro" || len(e.Etapas) != 2 || e.Base != "main" || e.YouTrack.Projeto != "AGRO" || !strings.Contains(e.Fonte, "project: AGRO") {
		t.Fatalf("nova esteira: %+v", e)
	}
	if a.cfg.Esteiras[0].YouTrack.Projeto != "LOG" {
		t.Fatal("a esteira do LOG mudou")
	}
}

func TestDeParaDesligarSoSemCards(t *testing.T) {
	a := appComConfig(t)
	yt := youtrack{Projeto: "AGRO", ProjetoID: "0-9"}
	a.cfg.Esteiras = []esteira{{Projeto: "agro", YouTrack: &yt}}
	a.cartoes = []*cartao{{Projeto: "agro", ID: "AGRO-1"}}
	a.depara = &dePara{linhas: []*linhaPar{{projeto: "agro", indice: 0}}}
	if err := a.salvarDePara(); err == nil {
		t.Fatal("desligou projeto com card")
	}
	a.cfg.Esteiras = []esteira{{Projeto: "agro", YouTrack: &yt}}
	a.cartoes = nil
	if err := a.salvarDePara(); err != nil || len(a.cfg.Esteiras) != 0 {
		t.Fatalf("desligar: %v %+v", err, a.cfg.Esteiras)
	}
}

func TestSugeridosPoeOProjetoDoNomePrimeiro(t *testing.T) {
	got := sugeridos("app-agro", []projetoYT{{ShortName: "LOG"}, {ShortName: "AGRO"}})
	if got[0] != "AGRO" {
		t.Fatalf("sugeridos: %v", got)
	}
}

// A flow copied from another starts with that project's roles, its own copy.
func TestDeParaCopiaOsPapeisDoModelo(t *testing.T) {
	a := appComConfig(t)
	log := youtrack{URL: "https://yt", Projeto: "LOG", ProjetoID: "0-6"}
	a.cfg.Esteiras = []esteira{{Projeto: "loja", YouTrack: &log, Etapas: []etapa{{Papel: "Planejador"}}}}
	if err := os.MkdirAll(a.casaDoPapelDe("loja", "Planejador"), 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(a.casaDoPapelDe("loja", "Planejador"), arquivoInstrucoes), []byte("planeje a loja"), 0o644)
	agro := youtrack{URL: "https://yt", Projeto: "AGRO", ProjetoID: "0-9"}
	a.depara = &dePara{linhas: []*linhaPar{{projeto: "loja", indice: 0, yt: log}, {projeto: "app-agro", indice: -1, yt: agro, copiarDe: "loja"}}}
	if err := a.salvarDePara(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(a.casaDoPapelDe("app-agro", "Planejador"), arquivoInstrucoes))
	if err != nil || string(raw) != "planeje a loja" {
		t.Fatalf("papel do agro: %q %v", raw, err)
	}
	if a.casaDoPapelDe("app-agro", "Planejador") == a.casaDoPapelDe("loja", "Planejador") {
		t.Fatal("os dois projetos dividem a pasta do papel")
	}
}

func TestDeParaGravaUmaTela(t *testing.T) {
	a := appComConfig(t)
	a.cfg.Esteiras = []esteira{{Projeto: "loja"}}
	a.depara = &dePara{linhas: []*linhaPar{{projeto: "loja", indice: 0}}}
	a.onDePara(context.Background(), extension.EventData{Handler: onDeParaUmaTela, Checked: true})
	if err := a.salvarDePara(); err != nil {
		t.Fatal(err)
	}
	if !a.cfg.UmaTela {
		t.Fatal("a opção de uma tela não foi gravada")
	}
}

func TestDeParaGravaOcultarVazios(t *testing.T) {
	a := appComConfig(t)
	a.cfg.Esteiras = []esteira{{Projeto: "loja"}}
	a.depara = &dePara{linhas: []*linhaPar{{projeto: "loja", indice: 0}}}
	a.onDePara(context.Background(), extension.EventData{Handler: onDeParaVazios, Checked: true})
	if err := a.salvarDePara(); err != nil {
		t.Fatal(err)
	}
	if !a.cfg.OcultarVazios {
		t.Fatal("a opção de esconder projetos vazios não foi gravada")
	}
}
