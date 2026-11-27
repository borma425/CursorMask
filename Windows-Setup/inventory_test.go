package main

import (
	"os"
	"path/filepath"
	"testing"
)

func fixture(t *testing.T, folder string, files map[string]string) string {
	t.Helper()
	base := filepath.Join(t.TempDir(), folder)
	root := filepath.Join(base, "resources", "app")
	files["../../Cursor.exe"] = ""
	files["package.json"] = "{\"version\":\"3.24.12\"}"
	files["product.json"] = "{}"
	if _, ok := files["out/vs/workbench/workbench.desktop.main.js"]; !ok {
		files["out/vs/workbench/workbench.desktop.main.js"] = "// Cursor renderer"
	}
	for name, data := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return base
}

func TestInstalledCopyDoesNotTriggerDownload(t *testing.T) {
	base := fixture(t, "existing", map[string]string{
		"out/vs/workbench/workbench.desktop.main.js": "/*CURSOR-BYOK-HOOK-START*/",
		"extensions/cursor2plus/package.json":        "{\"Name\":\"cursor2plus\",\"Publisher\":\"cometix-space\",\"Version\":\"0.0.15\",\"Main\":\"./dist/extension.js\"}",
		"extensions/cursor2plus/dist/extension.js":   "",
	})
	found := collectCursors([]string{base, filepath.Join(base, "Cursor.exe"), cursorAppRoot(base)})
	if len(found) != 1 || found[0].state != patched || found[0].extension != "0.0.15" {
		t.Fatalf("existing copy not identified: %+v", found)
	}
	if canInstall(inventory{cursors: found}) {
		t.Fatal("existing patch must be reused even without Node.js")
	}
}

func TestPartialAndAmbiguousInstallationRequireReview(t *testing.T) {
	partialRoot := fixture(t, "partial", map[string]string{"product.json.backup-byok-inject-test": "{}"})
	cleanRoot := fixture(t, "clean", map[string]string{})
	for _, paths := range [][]string{{partialRoot}, {partialRoot, cleanRoot}} {
		found := collectCursors(paths)
		if len(found) != len(paths) || found[0].state != partial || canInstall(inventory{cursors: found}) {
			t.Fatalf("setup should require review: %+v", found)
		}
	}
	found := collectCursors([]string{cleanRoot})
	if len(found) != 1 || !canInstall(inventory{cursors: found}) {
		t.Fatalf("unpatched copy should allow a compatibility check: %+v", found)
	}
}

func TestInstallerOutputRequiresPositiveVerification(t *testing.T) {
	if compatible("Some targets not matchable — install may fail") || compatible("") ||
		!compatible("\x1b[32m✓ All patch targets matchable\x1b[0m") {
		t.Fatal("compatibility validation failed")
	}
	if verifiedStatus("✓ Extension installed\n✗ Renderer hook outdated (desktop)") ||
		!verifiedStatus("✓ Extension installed\n✓ Renderer hook injected (desktop)") {
		t.Fatal("status validation failed")
	}
}

func TestRejectsArchivePathsOutsideTheTarget(t *testing.T) {
	for _, path := range []string{"../node.exe", "foo/../node.exe", "..\\node.exe", "C:/node.exe", "/node.exe", "\\\\share\\node.exe"} {
		if _, err := extractedPath(t.TempDir(), path); err == nil {
			t.Errorf("unsafe archive entry accepted: %q", path)
		}
	}
}
