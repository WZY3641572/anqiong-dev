package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"anqiong/internal/config"
	"anqiong/internal/events"
	"anqiong/internal/store"
)

func TestCompetitionAPIListAndCreate(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir, dir+"/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	s := NewServer(&config.Config{DataDir: dir, DBPath: dir + "/test.db", ReportsDir: dir + "/reports"}, st, events.NewHub(), nil, nil, nil)
	plain := "anq_fulltoken_competition_test"
	if _, err := st.CreateAPIToken("赛事测试", plain, "full", "user-1", ""); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(s.Handler())
	defer srv.Close()

	body := map[string]any{
		"name": "TSecBench 测试赛", "platform": "TSecBench",
		"api_base": "http://127.0.0.1:1", "api_token": "secret",
		"submit_path": "/api/submit", "flag_format": "flag{*}",
	}
	raw, _ := json.Marshal(body)
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/api/competitions", bytes.NewReader(raw))
	req.Header.Set("Authorization", "Bearer "+plain)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create status=%d", resp.StatusCode)
	}

	getReq, _ := http.NewRequest(http.MethodGet, srv.URL+"/api/competitions", nil)
	getReq.Header.Set("Authorization", "Bearer "+plain)
	getResp, err := http.DefaultClient.Do(getReq)
	if err != nil {
		t.Fatal(err)
	}
	defer getResp.Body.Close()
	if getResp.StatusCode != http.StatusOK {
		t.Fatalf("list status=%d", getResp.StatusCode)
	}
	var list []map[string]any
	if err := json.NewDecoder(getResp.Body).Decode(&list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0]["name"] != "TSecBench 测试赛" {
		t.Fatalf("list=%+v", list)
	}
}
