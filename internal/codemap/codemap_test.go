package codemap

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func write(t *testing.T, root, rel, text string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestBuild_SymbolsLinesAndInternalImports(t *testing.T) {
	root := t.TempDir()
	write(t, root, "go.mod", "module example.com/app\n")
	write(t, root, "cmd/app/main.go", "package main\n\nimport (\n\t\"fmt\"\n\t\"example.com/app/internal/store\"\n)\n\nfunc main() {}\n")
	write(t, root, "internal/store/store.go", "package store\n\ntype Store struct{}\n\nfunc (s *Store) Get(id string) {}\n")
	write(t, root, "app/services/billing.py", "from app.models import invoice\nfrom . import helpers\n\nclass Billing:\n    def charge(self):\n        pass\n")
	write(t, root, "app/services/helpers.py", "def fmt_money(x):\n    return x\n")
	write(t, root, "app/models/invoice.py", "class Invoice:\n    pass\n")
	write(t, root, "web/src/api.ts", "import { x } from './util'\nimport React from 'react'\nexport async function fetchUser() {}\nexport const BASE = 1\n")
	write(t, root, "web/src/util.ts", "export function x() {}\n")
	write(t, root, "force-app/classes/AccountService.cls", "public with sharing class AccountService {\n    public static void updateAccounts(List<Account> accounts) {\n    }\n}\n")
	write(t, root, "node_modules/lib/index.js", "export function hidden() {}\n")
	write(t, root, ".venv/lib/x.py", "def hidden(): pass\n")

	text, err := Build(root, 4000)
	if err != nil {
		t.Fatal(err)
	}
	wants := []string{
		Header,
		"## cmd/app/",
		"main.go: main:8 -> internal/store",
		"store.go: Store:3 Get:5",
		"billing.py: Billing:4 charge:5 -> app/models",
		"api.ts: fetchUser:3 BASE:4 -> web/src/util.ts",
		"AccountService.cls: AccountService:1 updateAccounts:2",
	}
	for _, want := range wants {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in:\n%s", want, text)
		}
	}
	if strings.Contains(text, "hidden") {
		t.Error("vendored/venv code was indexed")
	}
}

func TestBuild_RespectsBudget(t *testing.T) {
	root := t.TempDir()
	for index := 0; index < 300; index++ {
		write(t, root, filepath.ToSlash(filepath.Join("pkg", "file"+strings.Repeat("x", index%9)+string(rune('a'+index%26))+itoa(index)+".py")),
			"def alpha(): pass\ndef beta(): pass\ndef gamma(): pass\ndef delta(): pass\n")
	}
	text, err := Build(root, 1000)
	if err != nil {
		t.Fatal(err)
	}
	if tokens := (len(text) + 3) / 4; tokens > 1050 {
		t.Fatalf("map is %d tokens, budget 1000", tokens)
	}
}

func itoa(value int) string {
	digits := ""
	for {
		digits = string(rune('0'+value%10)) + digits
		value /= 10
		if value == 0 {
			return digits
		}
	}
}
