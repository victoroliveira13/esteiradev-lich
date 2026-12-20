package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// clienteYT reads what the settings screen offers to pick from a YouTrack:
// its projects, a project's fields with their values, and the boards.
type clienteYT struct {
	base, token string
	http        *http.Client
}

func novoClienteYT(base, token string) *clienteYT {
	return &clienteYT{base: strings.TrimRight(base, "/"), token: token, http: &http.Client{Timeout: 20 * time.Second}}
}

func (c *clienteYT) get(ctx context.Context, caminho string, q url.Values, saida any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+"/api"+caminho+"?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		var e struct {
			Descricao string `json:"error_description"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&e)
		if e.Descricao != "" {
			return fmt.Errorf("YouTrack %d: %s", resp.StatusCode, e.Descricao)
		}
		return fmt.Errorf("YouTrack respondeu %s", resp.Status)
	}
	return json.NewDecoder(resp.Body).Decode(saida)
}

// eu is the token's user, which is how a connection is checked.
func (c *clienteYT) eu(ctx context.Context) (string, error) {
	var u struct{ Login, FullName string }
	if err := c.get(ctx, "/users/me", url.Values{"fields": {"login,fullName"}}, &u); err != nil {
		return "", err
	}
	if u.FullName != "" {
		return u.FullName, nil
	}
	return u.Login, nil
}

type projetoYT struct {
	ID        string `json:"id"`
	Nome      string `json:"name"`
	ShortName string `json:"shortName"`
	Arquivado bool   `json:"archived"`
}

func (c *clienteYT) projetos(ctx context.Context) ([]projetoYT, error) {
	var todos []projetoYT
	if err := c.get(ctx, "/admin/projects", url.Values{"fields": {"id,name,shortName,archived"}, "$top": {"1000"}}, &todos); err != nil {
		return nil, err
	}
	var vivos []projetoYT
	for _, p := range todos {
		if !p.Arquivado {
			vivos = append(vivos, p)
		}
	}
	return vivos, nil
}

// campoYT is a project's custom field: Tipo is YouTrack's field type without
// its cardinality ("state", "enum", "user", "version"...).
type campoYT struct {
	Nome       string
	Tipo       string
	Valores    []string
	Resolvidos map[string]bool
}

// campoBruto is a project's field as YouTrack sends it, on the project's own
// list or on one of its issues.
type campoBruto struct {
	Field struct {
		Name      string `json:"name"`
		FieldType struct {
			ID string `json:"id"`
		} `json:"fieldType"`
	} `json:"field"`
	Bundle *struct {
		Values []struct {
			Name       string `json:"name"`
			IsResolved bool   `json:"isResolved"`
			Archived   bool   `json:"archived"`
		} `json:"values"`
	} `json:"bundle"`
}

const camposBrutos = "field(name,fieldType(id)),bundle(values(name,isResolved,archived))"

// campos are the project's fields. The project's own list needs admin read
// on it; without that YouTrack answers an empty list, and the fields come
// from one of the project's issues instead.
func (c *clienteYT) campos(ctx context.Context, projetoID, shortName string) ([]campoYT, error) {
	var brutos []campoBruto
	if err := c.get(ctx, "/admin/projects/"+url.PathEscape(projetoID)+"/customFields", url.Values{"fields": {camposBrutos}, "$top": {"500"}}, &brutos); err != nil {
		return nil, err
	}
	if len(brutos) == 0 {
		var issues []struct {
			CustomFields []struct {
				ProjectCustomField campoBruto `json:"projectCustomField"`
			} `json:"customFields"`
		}
		q := url.Values{"query": {"project: " + chaves(shortName)}, "fields": {"customFields(projectCustomField(" + camposBrutos + "))"}, "$top": {"1"}}
		if err := c.get(ctx, "/issues", q, &issues); err != nil {
			return nil, err
		}
		for _, i := range issues {
			for _, f := range i.CustomFields {
				brutos = append(brutos, f.ProjectCustomField)
			}
		}
	}
	campos := make([]campoYT, 0, len(brutos))
	for _, b := range brutos {
		tipo, _, _ := strings.Cut(b.Field.FieldType.ID, "[")
		f := campoYT{Nome: b.Field.Name, Tipo: tipo, Resolvidos: map[string]bool{}}
		if b.Bundle != nil {
			for _, v := range b.Bundle.Values {
				if v.Archived {
					continue
				}
				f.Valores = append(f.Valores, v.Name)
				if v.IsResolved {
					f.Resolvidos[v.Name] = true
				}
			}
		}
		campos = append(campos, f)
	}
	return campos, nil
}

type boardYT struct {
	ID   string `json:"id"`
	Nome string `json:"name"`
}

func (c *clienteYT) boards(ctx context.Context) ([]boardYT, error) {
	var bs []boardYT
	return bs, c.get(ctx, "/agiles", url.Values{"fields": {"id,name"}, "$top": {"1000"}}, &bs)
}
