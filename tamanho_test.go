package main

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/lichdotdev/lich/extension/i18n"
)

// Measures the card screen's render for a real card saved by the Detalhe
// command; skipped unless ESTEIRA_CARD names that JSON.
func TestTelaDoCardCabeNoTetoDoLich(t *testing.T) {
	arq := os.Getenv("ESTEIRA_CARD")
	if arq == "" {
		t.Skip("ESTEIRA_CARD não definido")
	}
	card, figuras, err := carregarCard(comando(t.Context(), nil, "cat "+arq))
	if err != nil {
		t.Fatal(err)
	}
	cat, _ := i18n.OpenDir(".")
	a := &app{cat: cat, lang: i18n.FromEnv(), aberto: &visao{id: "X", card: card, figuras: figuras}}
	raw, _ := json.Marshal(a.tela())
	t.Logf("%d imagens, %d bytes", len(figuras), len(raw))
	if len(raw) > 3<<20 {
		t.Fatalf("render de %d bytes passa do teto de 3 MiB", len(raw))
	}
}
