package main

import (
	"fmt"
	"os"
	"path/filepath"

	"anqiong/internal/model"
	"anqiong/internal/store"
)

func main() {
	dataDir := os.Getenv("ANQIONG_DATA_DIR")
	apiKey := os.Getenv("ANQIONG_PROVIDER_KEY")
	if dataDir == "" || apiKey == "" {
		fmt.Fprintln(os.Stderr, "set ANQIONG_DATA_DIR and ANQIONG_PROVIDER_KEY")
		os.Exit(2)
	}
	st, err := store.Open(dataDir, filepath.Join(dataDir, "anqiong.db"))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer st.Close()
	providers, err := st.ListProviders()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	for _, p := range providers {
		if p.Enabled {
			p.Enabled = false
			if err := st.UpdateProvider(p, ""); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			fmt.Println("disabled", p.ID, p.Name)
		}
	}
	p := &model.Provider{
		Name:        "CommandCode · DeepSeek V4.1 Flash",
		Kind:        "openai",
		BaseURL:     "https://api.commandcode.ai/provider/v1",
		Model:       "deepseek/deepseek-v4.1-flash",
		Temperature: 0.2,
		Enabled:     true,
	}
	if err := st.CreateProvider(p, apiKey); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	for _, role := range []string{"planner", "executor", "summarizer"} {
		if err := st.SetSetting("ai.role."+role, p.Name); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	fmt.Println("created", p.ID, p.Model, "roles=planner/executor/summarizer")
}
