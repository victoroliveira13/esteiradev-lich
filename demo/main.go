// Command demo serves the reads the Esteira makes of a YouTrack, for an
// invented store team, so screenshots.sh can picture the board without a
// real instance.
//
//	go run ./demo 127.0.0.1:47930
package main

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
)

type issue struct {
	id, titulo, tipo, sprint, pai, estado, descricao string
}

var issues = []issue{
	{id: "ACME-131", titulo: "Checkout fails when the coupon expires mid-session", tipo: "Bug", sprint: "Sprint 14", estado: "Open"},
	{id: "ACME-128", titulo: "Export the orders of a period to CSV", tipo: "Feature", sprint: "Sprint 14", estado: "Open"},
	{id: "ACME-127", titulo: "Show the stock of each warehouse on the product page", tipo: "Feature", sprint: "Sprint 14", estado: "Open"},
	{id: "ACME-126", titulo: "Remember the customer's last shipping address", tipo: "Feature", sprint: "Sprint 14", estado: "Open"},
	{id: "ACME-122", titulo: "[EPIC] Loyalty program", tipo: "Epic", sprint: "Sprint 14", estado: "Open"},
	{id: "ACME-123", titulo: "Earn points on every paid order", tipo: "Feature", sprint: "Sprint 14", pai: "ACME-122", estado: "Open"},
	{id: "ACME-124", titulo: "Redeem points at checkout", tipo: "Feature", sprint: "Sprint 14", pai: "ACME-122", estado: "Open"},
	{id: "ACME-125", titulo: "Points history in the customer's account", tipo: "Feature", sprint: "Sprint 14", pai: "ACME-122", estado: "Open"},
	{id: "ACME-120", titulo: "Bulk edit the prices of a category", tipo: "Feature", sprint: "Sprint 14", estado: "Open"},
	{id: "ACME-121", titulo: "Abandoned cart reminder by email", tipo: "Feature", sprint: "Sprint 14", estado: "Open"},
	{id: "ACME-115", titulo: "Free shipping over a configurable order total", tipo: "Feature", sprint: "Sprint 14", estado: "In Progress",
		descricao: "Orders whose total reaches the threshold ship for free.\n\n" +
			"**Rules**\n\n" +
			"- The threshold is set per store, in the shipping settings.\n" +
			"- Discounts count before the threshold is checked; shipping itself does not.\n" +
			"- The cart shows how much is missing to reach it.\n\n" +
			"**Out of scope**: free shipping by region, which is ACME-129."},
	{id: "ACME-119", titulo: "Wishlist shared by link", tipo: "Feature", sprint: "Sprint 14", estado: "In Progress"},
	{id: "ACME-118", titulo: "Gift cards with a balance", tipo: "Feature", sprint: "Sprint 14", estado: "In Progress"},
	{id: "ACME-112", titulo: "Order tracking emails at each carrier update", tipo: "Feature", sprint: "Sprint 14", estado: "In Progress"},
	{id: "ACME-110", titulo: "Invoice PDF with the store's logo", tipo: "Feature", sprint: "Sprint 14", estado: "In Progress"},
	{id: "ACME-107", titulo: "Search returns products out of stock last", tipo: "Bug", sprint: "Sprint 14", estado: "Done"},
	{id: "ACME-104", titulo: "Product reviews with photos", tipo: "Feature", sprint: "Sprint 14", estado: "Done"},
	{id: "ACME-101", titulo: "Pay by instant bank transfer", tipo: "Feature", sprint: "Sprint 14", estado: "Done"},
}

type obj = map[string]any

func campos(i issue) []obj {
	return []obj{
		{"name": "State", "value": obj{"name": i.estado}},
		{"name": "Type", "value": obj{"name": i.tipo}},
		{"name": "Sprint", "value": obj{"name": i.sprint}},
		{"name": "Priority", "value": obj{"name": "Normal"}},
		{"name": "Assignee", "value": nil},
	}
}

func porID(id string) (issue, bool) {
	for _, i := range issues {
		if i.id == id {
			return i, true
		}
	}
	return issue{}, false
}

var camposDoProjeto = []obj{
	{"field": obj{"name": "State", "fieldType": obj{"id": "state[1]"}}, "bundle": obj{"values": []obj{
		{"name": "Open"}, {"name": "In Progress"}, {"name": "Blocked"}, {"name": "Done", "isResolved": true}}}},
	{"field": obj{"name": "Type", "fieldType": obj{"id": "enum[1]"}}, "bundle": obj{"values": []obj{
		{"name": "Feature"}, {"name": "Bug"}, {"name": "Epic"}}}},
	{"field": obj{"name": "Sprint", "fieldType": obj{"id": "version[1]"}}, "bundle": obj{"values": []obj{
		{"name": "Sprint 14"}, {"name": "Sprint 15"}}}},
	{"field": obj{"name": "Priority", "fieldType": obj{"id": "enum[1]"}}, "bundle": obj{"values": []obj{
		{"name": "Critical"}, {"name": "Normal"}, {"name": "Minor"}}}},
	{"field": obj{"name": "Assignee", "fieldType": obj{"id": "user[1]"}}},
}

func main() {
	addr := "127.0.0.1:47930"
	if len(os.Args) > 1 {
		addr = os.Args[1]
	}
	dia := time.Now().Truncate(24 * time.Hour)
	ms := func(t time.Time) int64 { return t.UnixMilli() }
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		log.Printf("%s %s", r.Method, r.URL.RequestURI())
		p := strings.TrimPrefix(r.URL.Path, "/api")
		var resp any
		switch {
		case p == "/users/me":
			resp = obj{"login": "ana", "fullName": "Ana Lima"}
		case p == "/admin/projects":
			resp = []obj{{"id": "0-1", "name": "Acme Store", "shortName": "ACME"}, {"id": "0-2", "name": "Acme Admin", "shortName": "ADM"}}
		case strings.HasPrefix(p, "/admin/projects/") && strings.HasSuffix(p, "/customFields"):
			resp = camposDoProjeto
		case p == "/agiles":
			resp = []obj{{"id": "1-1", "name": "Acme Store"}}
		case strings.HasPrefix(p, "/agiles/") && strings.HasSuffix(p, "/sprints"):
			resp = []obj{
				{"name": "Sprint 14", "start": ms(dia.AddDate(0, 0, -6)), "finish": ms(dia.AddDate(0, 0, 7))},
				{"name": "Sprint 15", "start": ms(dia.AddDate(0, 0, 8)), "finish": ms(dia.AddDate(0, 0, 21))},
			}
		case p == "/issues":
			var lista []obj
			for _, i := range issues {
				// The queue asks for the free demands; the rest are on the board.
				if i.estado != "Open" || i.tipo == "Epic" {
					continue
				}
				it := obj{"idReadable": i.id, "summary": i.titulo, "customFields": campos(i), "links": []obj{}}
				if pai, ok := porID(i.pai); ok {
					it["links"] = []obj{{"direction": "INWARD", "linkType": obj{"name": "Subtask"}, "issues": []obj{{"idReadable": pai.id, "summary": pai.titulo}}}}
				}
				lista = append(lista, it)
			}
			resp = lista
		case strings.HasSuffix(p, "/comments"):
			resp = []obj{}
		case strings.HasPrefix(p, "/issues/"):
			i, ok := porID(strings.TrimPrefix(p, "/issues/"))
			if !ok {
				http.NotFound(w, r)
				return
			}
			resp = obj{
				"idReadable": i.id, "summary": i.titulo, "description": i.descricao, "customFields": campos(i),
				"comments": []obj{
					{"text": "Should the threshold count the gift wrap fee? I'd say no, it is a service.", "created": ms(dia.Add(-50 * time.Hour)), "author": obj{"fullName": "Bruno Costa"}},
					{"text": "Agreed: only products count.", "created": ms(dia.Add(-26 * time.Hour)), "author": obj{"fullName": "Carla Mendes"}},
				},
				"attachments": []obj{},
			}
		default:
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(resp)
	})
	log.Fatal(http.ListenAndServe(addr, nil))
}
