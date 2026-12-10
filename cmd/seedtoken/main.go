package main

import (
	"fmt"
	"os"
	"path/filepath"

	"anqiong/internal/store"
)

func main() {
	dataDir := os.Getenv("ANQIONG_DATA_DIR")
	userID := os.Getenv("ANQIONG_USER_ID")
	plainToken := os.Getenv("ANQIONG_TOKEN")
	if dataDir == "" || userID == "" || plainToken == "" {
		fmt.Fprintln(os.Stderr, "set ANQIONG_DATA_DIR, ANQIONG_USER_ID and ANQIONG_TOKEN")
		os.Exit(2)
	}
	st, err := store.Open(dataDir, filepath.Join(dataDir, "anqiong.db"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer st.Close()
	t, err := st.CreateAPIToken("TSecBench 自动化", plainToken, "admin", userID, "")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("token", t.ID, t.Scope, t.Prefix)
}
