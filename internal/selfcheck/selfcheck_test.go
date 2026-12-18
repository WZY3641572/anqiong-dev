package selfcheck

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestRunWritableAndRequiredTools(t *testing.T) {
	dir := t.TempDir()
	all := func(name string) (string, error) { return "/bin/" + name, nil }
	rep := run("test", filepath.Join(dir, "data"), all, func(string) string { return "" })
	if !rep.OK || !rep.DataDirWritable || len(rep.MissingRequired) != 0 {
		t.Fatalf("expected ok report, got %+v", rep)
	}
	if len(rep.EnvWarnings) == 0 {
		t.Fatal("expected env warnings when arena env is unset")
	}

	onlyBash := func(name string) (string, error) {
		if name == "bash" {
			return "/bin/bash", nil
		}
		return "", errors.New("not found")
	}
	rep = run("test", filepath.Join(dir, "data2"), onlyBash, func(string) string { return "" })
	if rep.OK {
		t.Fatal("missing required tools should fail selfcheck")
	}
	if len(rep.MissingRequired) < 2 {
		t.Fatalf("missing list too short: %v", rep.MissingRequired)
	}
	if _, err := os.Stat(filepath.Join(dir, "data2")); err != nil {
		t.Fatalf("data dir not created: %v", err)
	}
}