package store

import "testing"

func TestSearchAttemptsSkipsPendingAndBookkeeping(t *testing.T) {
	st := newTestStore(t)
	okID, err := st.BeginAttempt("p1", "t1", "http_request", `{"url":"http://10.0.0.9/login"}`)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.FinishAttempt(okID, "HTTP 200 login page", "ok", 10); err != nil {
		t.Fatal(err)
	}
	// 正在执行的 search_attempts / list_goals 与历史空查询不应回显给模型。
	for _, tool := range []string{"search_attempts", "list_goals"} {
		if _, err := st.BeginAttempt("p1", "t1", tool, `{"query":"login"}`); err != nil {
			t.Fatal(err)
		}
	}
	hits, err := st.SearchAttempts("t1", "login", 8)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 1 || hits[0].ID != okID {
		t.Fatalf("期望仅返回已完成动作尝试，got %d: %+v", len(hits), hits)
	}
}
