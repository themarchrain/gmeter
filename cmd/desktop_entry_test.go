package cmd

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func TestDesktopEntrypointsUseNewApp(t *testing.T) {
	name := runtime.FuncForPC(reflect.ValueOf(runDesktop).Pointer()).Name()
	if !strings.Contains(name, "workbenchdesktop.Run") {
		t.Fatalf("desktop runner = %s, want gmeter/workbenchdesktop.Run", name)
	}

	original := runDesktop
	defer func() { runDesktop = original }()
	calls := 0
	runDesktop = func() error {
		calls++
		return nil
	}
	if err := rootCmd.RunE(rootCmd, nil); err != nil {
		t.Fatalf("root entrypoint: %v", err)
	}
	if err := desktopCmd.RunE(desktopCmd, nil); err != nil {
		t.Fatalf("desktop entrypoint: %v", err)
	}
	if calls != 2 {
		t.Fatalf("desktop starts = %d, want both entrypoints to use the same app", calls)
	}
}

func TestRunDoesNotStartDesktop(t *testing.T) {
	original := runDesktop
	defer func() { runDesktop = original }()
	desktopStarts := 0
	runDesktop = func() error {
		desktopStarts++
		return nil
	}

	dir := t.TempDir()
	configPath := filepath.Join(dir, "req.json")
	content := `{
  "request": {"url": "http://127.0.0.1:1/api", "method": "GET"},
  "users": []
}`
	if err := os.WriteFile(configPath, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	previousConfig, previousDryRun := configFile, dryRun
	defer func() {
		configFile = previousConfig
		dryRun = previousDryRun
	}()
	configFile = configPath
	dryRun = true
	if err := runPressureTest(nil, nil); err != nil {
		t.Fatalf("dry run: %v", err)
	}
	if desktopStarts != 0 {
		t.Fatalf("CLI run started the desktop %d times", desktopStarts)
	}
}
