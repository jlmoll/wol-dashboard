package main

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPairAndPower(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	defer db.Close()
	control, err := newController(db, "aa:bb:cc:dd:ee:ff")
	if err != nil {
		t.Fatal(err)
	}
	local := control.local()
	agent := http.NewServeMux()
	agent.HandleFunc("POST /api/agent/{action}", control.agent)
	send := func(handler http.Handler, method, path, body, token string, status int) map[string]any {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s: got %d want %d", method, path, w.Code, status)
		}
		var response map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
			t.Fatal(err)
		}
		return response
	}
	code := send(local, "POST", "/pair", "", "", 201)["code"].(string)
	body := `{"code":"` + code + `"}`
	token := send(agent, "POST", "/api/agent/pair", body, "", 201)["token"].(string)
	send(agent, "POST", "/api/agent/pair", body, "", 401)
	session := strings.Repeat("a", 32)
	heartbeat := `{"session":"` + session + `"}`
	send(agent, "POST", "/api/agent/heartbeat", heartbeat, "", 401)
	send(agent, "POST", "/api/agent/heartbeat", heartbeat, token, 200)
	if result := send(local, "GET", "/presence", "", "", 200); result["online"] != true {
		t.Fatal("el agente no figura en línea")
	}
	order := send(local, "POST", "/power", `{"mac":"AA-BB-CC-DD-EE-FF","mode":"idle","queue_idle":true}`, "", 202)
	claim := `{"session":"` + session + `","order_id":"` + order["id"].(string) + `","idle_ms":0}`
	send(agent, "POST", "/api/agent/claim", claim, token, 409)
	order = send(local, "POST", "/power", `{"mac":"AA-BB-CC-DD-EE-FF","mode":"immediate"}`, "", 202)
	claim = `{"session":"` + session + `","order_id":"` + order["id"].(string) + `"}`
	send(agent, "POST", "/api/agent/claim", claim, token, 200)
	send(agent, "POST", "/api/agent/claim", claim, token, 409)
	order = send(local, "POST", "/power", `{"mac":"AA-BB-CC-DD-EE-FF","mode":"immediate"}`, "", 202)
	restarted, err := newController(db, "aa:bb:cc:dd:ee:ff")
	if err != nil {
		t.Fatal(err)
	}
	agent = http.NewServeMux()
	agent.HandleFunc("POST /api/agent/{action}", restarted.agent)
	other := `{"session":"` + strings.Repeat("b", 32) + `"}`
	if result := send(agent, "POST", "/api/agent/heartbeat", other, token, 200); result["order"] != nil {
		t.Fatal("una orden anterior llegó a otra sesión")
	}
}
